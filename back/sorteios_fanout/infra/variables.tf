variable "jwt_secret" {
  type      = string
  sensitive = true
}
variable "table_name" {
  type    = string
  default = "mundocolore-sorteios"
}
variable "websocket_api_id" { type = string }
variable "websocket_management_endpoint" { type = string }
variable "websocket_stage" {
  type    = string
  default = "prod"
}
variable "reserved_concurrency" {
  type    = number
  default = -1
}
