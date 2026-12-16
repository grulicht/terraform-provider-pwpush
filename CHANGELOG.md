# Changelog

## 1.0.0 (unreleased)

The provider moved to the Password Pusher API v2 and to the Terraform Plugin Framework. Existing configurations
and states of v0.1.2 keep working: the upgrade plans no change (tested by applying with v0.1.2 and planning with
v1.0.0).

### Breaking changes

- The provider authenticates with the API token alone (`Authorization: Bearer`). `email` is deprecated and ignored.
- `payload` and `passphrase` of `pwpush_push` are sensitive. `terraform plan -refresh=false` shows that once as an
  in-place update that changes nothing.
- `payload` is optional: set `payload` or the new `payload_wo`, or attach `files`.
- `account_id` is deprecated: use `workspace_id` (workspace IDs are prefixed strings such as `acct_oxQdpMWVm`).

### Features

- `pwpush_push`:
  - write-only `payload_wo` / `payload_wo_version` (Terraform 1.11+);
  - commercial-instance arguments `expire_after_duration`, `notify_emails_to`, `notify_emails_to_locale`,
    `notify_recipients`, `authenticated_recipients` and `workspace_id`;
  - computed `url_token`, `json_url`, `expired`, `expired_on`, `expires_at`, `views_remaining`, `days_remaining`
    and `created_at`, refreshed from the token user's pushes;
  - `recreate_on_expiry`, to replace a push once it has expired;
  - import by URL token, resource identity and the `pwpush_push` list resource.
- New resource `pwpush_request` (commercial instances), with import, identity and list resource.
- New data sources:
  - `pwpush_version`;
  - `pwpush_pushes`, `pwpush_push_preview`, `pwpush_push_audit`;
  - `pwpush_requests`, `pwpush_request_preview`, `pwpush_request_audit`;
  - `pwpush_workspaces`.
- New ephemeral resources: `pwpush_password` (the instance's generator), `pwpush_push_secret` and
  `pwpush_request_response`.
- New actions (Terraform 1.14+): `pwpush_push_expire`, `pwpush_request_close` and `pwpush_request_respond`.
- Provider arguments `ca_cert_file`, `custom_headers`, `max_retries` and `request_timeout`.
- Transient failures are retried when a retry cannot create a push twice. A 429 waits at least 15 seconds.

### Fixes

- The provider refreshes pushes instead of keeping whatever it created. A push that expired shows `expired = true`.
- Destroying a push that cannot be expired (created by someone else, not deletable by viewers) removes it from the
  state with a warning instead of failing.
- Validation of `kind`, `expire_after_views` (1-100), `expire_after_days` and `expire_after_duration`.

### Development

- Tooling, all run in CI:
  - unit tests against a fake API, run with Terraform and with OpenTofu;
  - upgrade tests from v0.1.2;
  - acceptance tests against Password Pusher 2.20.1 in Docker;
  - an API v2 coverage check;
  - schema, sensitive, import and documentation lints;
  - golangci-lint, trivy and govulncheck.
- The documentation is generated from `templates/` with tfplugindocs.
- The e2e tests run against a local Password Pusher instead of pwpush.com.
- Go 1.27, terraform-plugin-framework 1.19 and GitHub Actions pinned to commit SHAs.
