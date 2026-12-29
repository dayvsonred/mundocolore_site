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
data "aws_api_gateway_rest_api" "gateway" { name = "mundocolore-gateway" }
data "aws_dynamodb_table" "sorteios" { name = var.table_name }
locals {
  function_name = "lb_mundocolore-sorteios"
  table_prefix  = "arn:aws:dynamodb:sa-east-1:${data.aws_caller_identity.current.account_id}:table"
  ws_management = "${replace(aws_apigatewayv2_api.sorteios.api_endpoint, "wss://", "https://")}/${var.websocket_stage}"
}
resource "aws_iam_role" "lambda" {
  name               = "${local.function_name}-role"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Principal = { Service = "lambda.amazonaws.com" }, Action = "sts:AssumeRole" }] })
}
resource "aws_cloudwatch_log_group" "lambda" {
  name              = "/aws/lambda/${local.function_name}"
  retention_in_days = 14
}
resource "aws_iam_role_policy" "lambda" {
  role = aws_iam_role.lambda.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = ["dynamodb:GetItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:DeleteItem", "dynamodb:UpdateItem"], Resource = [data.aws_dynamodb_table.sorteios.arn] },
    { Effect = "Allow", Action = ["dynamodb:GetItem"], Resource = ["${local.table_prefix}/mundocolore-role", "${local.table_prefix}/mundocolore-users", "${local.table_prefix}/mundocolore-customers-manual"] },
    { Effect = "Allow", Action = ["execute-api:ManageConnections"], Resource = ["${aws_apigatewayv2_api.sorteios.execution_arn}/${var.websocket_stage}/POST/@connections/*", "${aws_apigatewayv2_api.sorteios.execution_arn}/${var.websocket_stage}/DELETE/@connections/*"] },
    { Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = ["${aws_cloudwatch_log_group.lambda.arn}:*"] }
  ] })
}
resource "aws_lambda_function" "sorteios" {
  function_name                  = local.function_name
  role                           = aws_iam_role.lambda.arn
  runtime                        = "provided.al2023"
  handler                        = "bootstrap"
  memory_size                    = 256
  timeout                        = 10
  reserved_concurrent_executions = var.reserved_concurrency
  filename                       = "../lambda.zip"
  source_code_hash               = fileexists("../lambda.zip") ? filebase64sha256("../lambda.zip") : null
  environment {
    variables = {
      TABLE_NAME             = var.table_name
      JWT_SECRET             = var.jwt_secret
      ALLOWED_ORIGINS        = join(",", var.allowed_origins)
      WEBSOCKET_URL          = "${aws_apigatewayv2_api.sorteios.api_endpoint}/${var.websocket_stage}"
      WS_MANAGEMENT_ENDPOINT = local.ws_management
      JOBS_QUEUE_URL         = aws_sqs_queue.jobs.url
    }
  }
  depends_on = [aws_iam_role_policy.lambda, aws_cloudwatch_log_group.lambda]
}
resource "aws_api_gateway_resource" "public" {
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  parent_id   = data.aws_api_gateway_rest_api.gateway.root_resource_id
  path_part   = "raffles"
}
resource "aws_api_gateway_resource" "admin_parent" {
  count       = var.admin_parent_id == "" ? 1 : 0
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  parent_id   = data.aws_api_gateway_rest_api.gateway.root_resource_id
  path_part   = "admin"
}
resource "aws_api_gateway_resource" "admin" {
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  parent_id   = var.admin_parent_id != "" ? var.admin_parent_id : aws_api_gateway_resource.admin_parent[0].id
  path_part   = "raffles"
}
locals {
  roots = { public = aws_api_gateway_resource.public.id, admin = aws_api_gateway_resource.admin.id }
}
resource "aws_api_gateway_resource" "proxy" {
  for_each    = local.roots
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  parent_id   = each.value
  path_part   = "{proxy+}"
}
locals {
  rest_resources = merge(local.roots, { for k, r in aws_api_gateway_resource.proxy : "${k}-proxy" => r.id })
}
resource "aws_api_gateway_method" "any" {
  for_each      = local.rest_resources
  rest_api_id   = data.aws_api_gateway_rest_api.gateway.id
  resource_id   = each.value
  http_method   = "ANY"
  authorization = "NONE"
}
resource "aws_api_gateway_integration" "any" {
  for_each                = local.rest_resources
  rest_api_id             = data.aws_api_gateway_rest_api.gateway.id
  resource_id             = each.value
  http_method             = aws_api_gateway_method.any[each.key].http_method
  integration_http_method = "POST"
  type                    = "AWS_PROXY"
  uri                     = aws_lambda_function.sorteios.invoke_arn
}
resource "aws_api_gateway_method" "options" {
  for_each      = local.rest_resources
  rest_api_id   = data.aws_api_gateway_rest_api.gateway.id
  resource_id   = each.value
  http_method   = "OPTIONS"
  authorization = "NONE"
}
resource "aws_api_gateway_integration" "options" {
  for_each          = local.rest_resources
  rest_api_id       = data.aws_api_gateway_rest_api.gateway.id
  resource_id       = each.value
  http_method       = aws_api_gateway_method.options[each.key].http_method
  type              = "MOCK"
  request_templates = { "application/json" = "{\"statusCode\":200}" }
}
resource "aws_api_gateway_method_response" "options" {
  for_each    = local.rest_resources
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  resource_id = each.value
  http_method = aws_api_gateway_method.options[each.key].http_method
  status_code = "200"
  response_parameters = {
    "method.response.header.Access-Control-Allow-Origin"  = true
    "method.response.header.Access-Control-Allow-Headers" = true
    "method.response.header.Access-Control-Allow-Methods" = true
    "method.response.header.Access-Control-Max-Age"       = true
  }
}
resource "aws_api_gateway_integration_response" "options" {
  for_each    = local.rest_resources
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  resource_id = each.value
  http_method = aws_api_gateway_method.options[each.key].http_method
  status_code = aws_api_gateway_method_response.options[each.key].status_code
  # No cookies: preflight is public; actual Lambda responses enforce the origin allowlist.
  response_parameters = {
    "method.response.header.Access-Control-Allow-Origin"  = "'*'"
    "method.response.header.Access-Control-Allow-Headers" = "'Content-Type,Authorization'"
    "method.response.header.Access-Control-Allow-Methods" = "'GET,POST,PATCH,DELETE,OPTIONS'"
    "method.response.header.Access-Control-Max-Age"       = "'600'"
  }
  depends_on = [aws_api_gateway_integration.options]
}
resource "aws_lambda_permission" "rest" {
  for_each      = toset(["raffles", "admin/raffles"])
  statement_id  = "REST${replace(each.value, "/", "")}"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.sorteios.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${data.aws_api_gateway_rest_api.gateway.execution_arn}/*/*/${each.value}*"
}
# Explicit POST allows a module-only limit without changing the store's global settings.
resource "aws_api_gateway_method" "public_post" {
  rest_api_id   = data.aws_api_gateway_rest_api.gateway.id
  resource_id   = aws_api_gateway_resource.proxy["public"].id
  http_method   = "POST"
  authorization = "NONE"
}
resource "aws_api_gateway_integration" "public_post" {
  rest_api_id             = data.aws_api_gateway_rest_api.gateway.id
  resource_id             = aws_api_gateway_resource.proxy["public"].id
  http_method             = aws_api_gateway_method.public_post.http_method
  integration_http_method = "POST"
  type                    = "AWS_PROXY"
  uri                     = aws_lambda_function.sorteios.invoke_arn
}
resource "aws_api_gateway_method_settings" "public_post" {
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  stage_name  = "prod"
  method_path = "raffles/{proxy+}/POST"
  settings {
    throttling_rate_limit  = 150
    throttling_burst_limit = 400
  }
  depends_on = [aws_api_gateway_integration.public_post]
}
