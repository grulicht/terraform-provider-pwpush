resource "pwpush_request" "example" {
  request              = var.request
  name                 = var.name
  close_after_duration = 12
}
