# Isolated resources: existing checkout tables keep their keys and configuration.
locals {
  manual_tables = {
    log       = { name = "mundocolore-log", indexes = ["g1", "g2"] }
    danfe     = { name = "mundocolore-danfe", indexes = ["g1", "g2", "g3"] }
    orders    = { name = "mundocolore-orders-manual", indexes = ["g1", "g2", "g3"] }
    customers = { name = "mundocolore-customers-manual", indexes = ["g1", "g2"] }
  }
}

resource "aws_dynamodb_table" "manual" {
  for_each     = local.manual_tables
  name         = each.value.name
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"
  range_key    = "sk"

  dynamic "attribute" {
    for_each = concat(["pk", "sk"], flatten([for index in each.value.indexes : ["${index}pk", "${index}sk"]]))
    content {
      name = attribute.value
      type = "S"
    }
  }
  dynamic "global_secondary_index" {
    for_each = each.value.indexes
    content {
      name            = "${global_secondary_index.value}-index"
      hash_key        = "${global_secondary_index.value}pk"
      range_key       = "${global_secondary_index.value}sk"
      projection_type = "ALL"
    }
  }
  point_in_time_recovery { enabled = true }
  server_side_encryption { enabled = true }
  tags = { Project = var.project_name, Environment = var.environment }
}

resource "aws_dynamodb_table_item" "danfe_dictionary" {
  table_name = aws_dynamodb_table.manual["danfe"].name
  hash_key   = "pk"
  range_key  = "sk"
  item = jsonencode({
    pk          = { S = "DICTIONARY#NFE#4.00" }
    sk          = { S = "META" }
    entity_type = { S = "field_dictionary" }
    version     = { S = "NFE-4.00" }
    fields      = { S = file("${path.module}/../orders_danfe/internal/danfe/fields.json") }
  })
}
