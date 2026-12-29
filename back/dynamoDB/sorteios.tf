# Isolated domain: no change to checkout, customer or analytics tables.
resource "aws_dynamodb_table" "sorteios" {
  name         = "mundocolore-sorteios"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"
  range_key    = "sk"
  attribute {
    name = "pk"
    type = "S"
  }
  attribute {
    name = "sk"
    type = "S"
  }
  ttl {
    attribute_name = "expiresAt"
    enabled        = true
  }
  stream_enabled   = true
  stream_view_type = "NEW_IMAGE"
  server_side_encryption { enabled = true }
  point_in_time_recovery { enabled = true }
  lifecycle { prevent_destroy = true }
  tags = { Project = var.project_name, Environment = var.environment, Domain = "sorteios" }
}

output "sorteios_table_name" { value = aws_dynamodb_table.sorteios.name }
output "sorteios_stream_arn" { value = aws_dynamodb_table.sorteios.stream_arn }
