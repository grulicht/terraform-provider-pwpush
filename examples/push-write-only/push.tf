ephemeral "pwpush_password" "generated" {
  type   = var.password_type
  length = var.password_type == "password" ? var.password_length : null
}

resource "pwpush_push" "example" {
  payload_wo         = ephemeral.pwpush_password.generated.result
  payload_wo_version = var.payload_version
  name               = var.name
  expire_after_days  = 3
  expire_after_views = 2
}
