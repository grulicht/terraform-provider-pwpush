resource "pwpush_push" "example" {
  payload = "listed by the data sources"
  name    = "data-sources example"
}

data "pwpush_version" "this" {}

data "pwpush_pushes" "active" {
  depends_on = [pwpush_push.example]
}

data "pwpush_push_preview" "example" {
  url_token = pwpush_push.example.id
}

data "pwpush_push_audit" "example" {
  url_token = pwpush_push.example.id
}
