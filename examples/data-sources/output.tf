output "edition" {
  value = data.pwpush_version.this.edition
}

output "active_pushes" {
  value = length(data.pwpush_pushes.active.pushes)
}

output "preview_url" {
  value = data.pwpush_push_preview.example.url
}

output "audit_kinds" {
  value = [for l in data.pwpush_push_audit.example.logs : l.kind]
}
