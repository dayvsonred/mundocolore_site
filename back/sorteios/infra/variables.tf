variable "jwt_secret" {
  type      = string
  sensitive = true
  validation {
    condition     = length(var.jwt_secret) >= 32
    error_message = "JWT secret must have at least 32 characters."
  }
}
variable "table_name" {
  type    = string
  default = "mundocolore-sorteios"
}
variable "allowed_origins" {
  type    = list(string)
  default = ["https://mundocolorestore.com", "https://www.mundocolorestore.com", "https://dsea6qltqtd1y.cloudfront.net", "http://localhost:3487"]
}
variable "websocket_stage" {
  type    = string
  default = "prod"
}
variable "admin_parent_id" {
  description = "Existing REST /admin resource ID, if another module already owns it."
  type        = string
  default     = ""
}
variable "reserved_concurrency" {
  description = "Optional cap; -1 uses shared concurrency. Check account capacity before reserving."
  type        = number
  default     = -1
}
