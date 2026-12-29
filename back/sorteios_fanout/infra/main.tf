terraform {
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 5.0" }
  }
}
provider "aws" {
  region              = "sa-east-1"
  allowed_account_ids = ["261955339827"]
}
data "aws_caller_identity" "current" {}
data "aws_dynamodb_table" "sorteios" { name = var.table_name }
data "aws_sqs_queue" "jobs" { name = "mundocolore-sorteios-jobs" }
data "aws_sqs_queue" "dlq" { name = "mundocolore-sorteios-dlq" }
locals {
  function_name = "lb_mundocolore-sorteios-fanout"
  ws_arn        = "arn:aws:execute-api:sa-east-1:${data.aws_caller_identity.current.account_id}:${var.websocket_api_id}/${var.websocket_stage}"
}
resource "aws_iam_role" "worker" {
  name               = "${local.function_name}-role"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Principal = { Service = "lambda.amazonaws.com" }, Action = "sts:AssumeRole" }] })
}
resource "aws_cloudwatch_log_group" "worker" {
  name              = "/aws/lambda/${local.function_name}"
  retention_in_days = 14
}
resource "aws_iam_role_policy" "worker" {
  role = aws_iam_role.worker.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = ["dynamodb:GetItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"], Resource = [data.aws_dynamodb_table.sorteios.arn] },
    { Effect = "Allow", Action = ["dynamodb:GetItem"], Resource = ["arn:aws:dynamodb:sa-east-1:${data.aws_caller_identity.current.account_id}:table/mundocolore-role"] },
    { Effect = "Allow", Action = ["dynamodb:DescribeStream", "dynamodb:GetRecords", "dynamodb:GetShardIterator", "dynamodb:ListStreams"], Resource = [data.aws_dynamodb_table.sorteios.stream_arn] },
    { Effect = "Allow", Action = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes", "sqs:SendMessage"], Resource = [data.aws_sqs_queue.jobs.arn] },
    { Effect = "Allow", Action = ["sqs:SendMessage"], Resource = [data.aws_sqs_queue.dlq.arn] },
    { Effect = "Allow", Action = ["execute-api:ManageConnections"], Resource = ["${local.ws_arn}/POST/@connections/*", "${local.ws_arn}/DELETE/@connections/*"] },
    { Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = ["${aws_cloudwatch_log_group.worker.arn}:*"] }
  ] })
}
resource "aws_lambda_function" "worker" {
  function_name                  = local.function_name
  role                           = aws_iam_role.worker.arn
  runtime                        = "provided.al2023"
  handler                        = "bootstrap"
  memory_size                    = 256
  timeout                        = 30
  reserved_concurrent_executions = var.reserved_concurrency
  filename                       = "../lambda.zip"
  source_code_hash               = fileexists("../lambda.zip") ? filebase64sha256("../lambda.zip") : null
  environment {
    variables = {
      TABLE_NAME             = var.table_name
      JWT_SECRET             = var.jwt_secret
      WS_MANAGEMENT_ENDPOINT = var.websocket_management_endpoint
      JOBS_QUEUE_URL         = data.aws_sqs_queue.jobs.url
    }
  }
  depends_on = [aws_iam_role_policy.worker, aws_cloudwatch_log_group.worker]
}
resource "aws_lambda_event_source_mapping" "outbox" {
  event_source_arn               = data.aws_dynamodb_table.sorteios.stream_arn
  function_name                  = aws_lambda_function.worker.arn
  starting_position              = "TRIM_HORIZON"
  batch_size                     = 10
  maximum_retry_attempts         = 5
  maximum_record_age_in_seconds  = 3600
  bisect_batch_on_function_error = true
  function_response_types        = ["ReportBatchItemFailures"]
  filter_criteria {
    filter {
      pattern = jsonencode({ eventName = ["INSERT"], dynamodb = { NewImage = { entity_type = { S = ["outbox"] } } } })
    }
  }
  destination_config {
    on_failure {
      destination_arn = data.aws_sqs_queue.dlq.arn
    }
  }
  depends_on = [aws_iam_role_policy.worker]
}
resource "aws_lambda_event_source_mapping" "jobs" {
  event_source_arn        = data.aws_sqs_queue.jobs.arn
  function_name           = aws_lambda_function.worker.arn
  batch_size              = 1
  function_response_types = ["ReportBatchItemFailures"]
  scaling_config {
    maximum_concurrency = 2
  }
  depends_on = [aws_iam_role_policy.worker]
}
