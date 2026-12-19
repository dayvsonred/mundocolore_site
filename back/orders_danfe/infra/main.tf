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

resource "aws_iam_role" "lambda" {
  name               = "lb_mundocolore-orders-danfe-role"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "lambda.amazonaws.com" } }] })
}
resource "aws_iam_role_policy_attachment" "logs" {
  role       = aws_iam_role.lambda.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
}
locals {
  table_prefix = "arn:aws:dynamodb:sa-east-1:${data.aws_caller_identity.current.account_id}:table"
  tables       = ["mundocolore-danfe", "mundocolore-orders-manual", "mundocolore-customers-manual", "mundocolore-log"]
  routes       = toset(["danfe", "orders-manual", "customers-manual", "printing", "public-orders", "public-customer-registrations", "external-registrations"])
}
resource "aws_iam_role_policy" "data" {
  role = aws_iam_role.lambda.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:BatchWriteItem", "dynamodb:BatchGetItem", "dynamodb:Query"], Resource = flatten([for table in local.tables : ["${local.table_prefix}/${table}", "${local.table_prefix}/${table}/index/*"]]) },
      { Effect = "Allow", Action = ["dynamodb:GetItem"], Resource = ["${local.table_prefix}/mundocolore-products", "${local.table_prefix}/mundocolore-role"] },
      { Effect = "Allow", Action = ["dynamodb:Query"], Resource = ["${local.table_prefix}/mundocolore-products/index/product-id-index"] },
      { Effect = "Allow", Action = ["s3:PutObject", "s3:GetObject"], Resource = ["${aws_s3_bucket.documents.arn}/notes/*"] }
    ]
  })
}
variable "jwt_secret" {
  type      = string
  sensitive = true
}
resource "aws_lambda_function" "danfe" {
  function_name    = "lb_mundocolore-orders-danfe"
  runtime          = "provided.al2023"
  handler          = "bootstrap"
  memory_size      = 256
  timeout          = 29
  filename         = "../lambda.zip"
  source_code_hash = filebase64sha256("../lambda.zip")
  role             = aws_iam_role.lambda.arn
  environment {
    variables = {
      JWT_SECRET                  = var.jwt_secret
      DANFE_TABLE_NAME            = "mundocolore-danfe"
      MANUAL_ORDERS_TABLE_NAME    = "mundocolore-orders-manual"
      MANUAL_CUSTOMERS_TABLE_NAME = "mundocolore-customers-manual"
      PRODUCTS_TABLE_NAME         = "mundocolore-products"
      ROLE_TABLE_NAME             = "mundocolore-role"
      LOG_TABLE_NAME              = "mundocolore-log"
      SITE_URL                    = "https://mundocolorestore.com"
      DOCUMENTS_BUCKET            = aws_s3_bucket.documents.id
    }
  }
}
resource "aws_api_gateway_resource" "root" {
  for_each    = local.routes
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  parent_id   = data.aws_api_gateway_rest_api.gateway.root_resource_id
  path_part   = each.value
}
resource "aws_api_gateway_resource" "proxy" {
  for_each    = local.routes
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  parent_id   = aws_api_gateway_resource.root[each.key].id
  path_part   = "{proxy+}"
}
locals {
  resources = merge(
    { for k, r in aws_api_gateway_resource.root : k => r.id },
    { for k, r in aws_api_gateway_resource.proxy : "${k}-proxy" => r.id }
  )
}
resource "aws_api_gateway_method" "any" {
  for_each      = local.resources
  rest_api_id   = data.aws_api_gateway_rest_api.gateway.id
  resource_id   = each.value
  http_method   = "ANY"
  authorization = "NONE"
}
resource "aws_api_gateway_integration" "lambda" {
  for_each                = local.resources
  rest_api_id             = data.aws_api_gateway_rest_api.gateway.id
  resource_id             = each.value
  http_method             = aws_api_gateway_method.any[each.key].http_method
  integration_http_method = "POST"
  type                    = "AWS_PROXY"
  uri                     = aws_lambda_function.danfe.invoke_arn
}

# Stage method settings require a concrete HTTP verb. Keep a dedicated POST
# for public submissions so throttling does not affect the administrative API.
resource "aws_api_gateway_method" "external_submit" {
  rest_api_id   = data.aws_api_gateway_rest_api.gateway.id
  resource_id   = aws_api_gateway_resource.root["public-customer-registrations"].id
  http_method   = "POST"
  authorization = "NONE"
}
resource "aws_api_gateway_integration" "external_submit" {
  rest_api_id             = data.aws_api_gateway_rest_api.gateway.id
  resource_id             = aws_api_gateway_resource.root["public-customer-registrations"].id
  http_method             = aws_api_gateway_method.external_submit.http_method
  integration_http_method = "POST"
  type                    = "AWS_PROXY"
  uri                     = aws_lambda_function.danfe.invoke_arn
}
resource "aws_lambda_permission" "gateway" {
  statement_id  = "AllowAPIGatewayInvoke"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.danfe.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${data.aws_api_gateway_rest_api.gateway.execution_arn}/*/*/*"
}
output "api_gateway_id" { value = data.aws_api_gateway_rest_api.gateway.id }
output "lambda_name" { value = aws_lambda_function.danfe.function_name }

resource "aws_api_gateway_method_settings" "external_submit" {
  rest_api_id = data.aws_api_gateway_rest_api.gateway.id
  stage_name  = "prod"
  method_path = "${aws_api_gateway_resource.root["public-customer-registrations"].path_part}/${aws_api_gateway_method.external_submit.http_method}"
  settings {
    throttling_burst_limit = 10
    throttling_rate_limit  = 2
  }
  depends_on = [aws_api_gateway_integration.external_submit]
}

resource "aws_s3_bucket" "documents" {
  bucket = "mundocolore-danfe-documents-${data.aws_caller_identity.current.account_id}"
}
resource "aws_s3_bucket_public_access_block" "documents" {
  bucket                  = aws_s3_bucket.documents.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}
resource "aws_s3_bucket_server_side_encryption_configuration" "documents" {
  bucket = aws_s3_bucket.documents.id
  rule {
    apply_server_side_encryption_by_default { sse_algorithm = "AES256" }
  }
}
