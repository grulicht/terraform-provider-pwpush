variable "password_type" {
  description = "Type of the generated secret: password, passphrase or pin"
  type        = string
  default     = "password"
}

variable "password_length" {
  description = "Length of a generated password"
  type        = number
  default     = 24
}

variable "payload_version" {
  description = "Change to push a newly generated secret"
  type        = number
  default     = 1
}

variable "name" {
  description = "Name of the push"
  type        = string
  default     = "Generated credentials"
}
