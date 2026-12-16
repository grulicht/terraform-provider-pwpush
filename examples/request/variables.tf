variable "request" {
  description = "What the recipient is asked for"
  type        = string
  default     = "Please send the API key of your monitoring account."
}

variable "name" {
  description = "Name of the request"
  type        = string
  default     = "Monitoring API key"
}
