# Password Pusher Terraform Provider

## Project Overview
Terraform/OpenTofu provider for Password Pusher (pwpush.com, Pro, self-hosted open source) over the API v2, on
terraform-plugin-framework served over protocol 5 (`internal/server.go`). Up to v0.1.2 it used Plugin SDK v2 and
API v1; v1.0.0 kept the `pwpush_push` schema, state and import ID compatible (`internal/schema_compat_test.go`
compares with `internal/testdata/schema_v0.1.2.json`, the `*_UpgradeFromV012` tests apply with v0.1.2 and plan
with the build).

## Build & Test

```bash
make build                 # compile the provider
make unit-test             # unit + upgrade tests (needs terraform; mirrors v0.1.2 via scripts/tf-test-mirror.sh)
make lint                  # golangci-lint
make schema-lint sensitive-lint import-doc-lint docs-drift-check
make docs-generate         # docs/ from templates/ (never edit docs/ by hand)
make api-coverage          # every API v2 operation is called by the unit tests or listed in ignore.txt
make sec                   # trivy + govulncheck
make validate-local        # validate examples/ and e2e-tests/ against the local build
make acc-up && make testacc && make acc-down   # acceptance tests against Password Pusher OSS in Docker
```

Stop the acceptance instance (`make acc-down`) after testing.

## Project Structure

- `internal/client.go` - `APIClient` (Bearer token, custom headers, TLS), `Version` (edition and features, cached)
- `internal/retry_transport.go` - retries that cannot create a push twice (429, refused connections, GET 5xx)
- `internal/helpers.go` - `doRequest`, `doJSON`, `doMultipart` (files), `listPages`, `apiError`,
  `requireFeature` (commercial features), `requireToken`
- `internal/api.go` - API types, `ownedIndex` (cached active/expired lists used by Read), `retrieve`, `auditLogs`
- `internal/fw_provider.go`, `fw_registry.go` - provider schema/Configure and the type registries
- `internal/fw_schema.go` - schema building blocks (`compatDefault`, `compatEmptyList` keep v0.1.2 state planning
  no change)
- `internal/fw_resource_push.go`, `fw_resource_request.go` - resources; `fw_data_sources.go` - data sources
- `internal/fw_ephemeral.go` - `pwpush_password`, `pwpush_push_secret`, `pwpush_request_response`
- `internal/fw_actions.go` - `pwpush_push_expire`, `pwpush_request_close`, `pwpush_request_respond`
- `internal/fw_identity.go` - resource identity wrapper and list resources
- `internal/fake_pwpush_test.go` - stateful fake API (v2, plus the v1 endpoints v0.1.2 used; `setPro` for the
  commercial edition)
- `internal/fw_acc_test.go` - acceptance tests (`TF_ACC=1`, `PWPUSH_ENDPOINT`, `PWPUSH_TOKEN`); `docker/acc/` and
  `scripts/acc-token.sh` (creates the user and prints a fresh token)
- `internal/tools/` - lint tools; `internal/tools/apicoveragelint/api-v2.yaml` - hand-written list of the API v2
  operations (the API has no OpenAPI document)
- `templates/` - documentation templates; `docs/` - generated

## Key Conventions

- Every attribute has a Description (schemalint); secrets are Sensitive (sensitivelint). `url_token` is the ID and
  is allowlisted.
- Protocol 5 has no nested attributes: lists of objects are `ListAttribute` with an `ObjectType`.
- Pushes and requests cannot change: every argument requires replacement; `Update` only copies the plan.
- Arguments the instance defaults (`expire_after_*`, `deletable_by_viewer`, `retrieval_step`) are optional+computed:
  a configured value is kept, an unset one takes the API's answer.
- v0.1.2 arguments that are not computed use `optionalString` / `compatDefault` (state holds null or zero values).
- Commercial-only types gate with `requireFeature`; commercial-only push arguments only warn (`proOnlyWarnings`).
- Read without a token keeps the state (anonymous pushes cannot be read).
- A new operation needs: a fake endpoint, a unit test (which records the call for api-coverage), an entry in
  `api-v2.yaml` if the API added it, a template and an example.

## Password Pusher specifics

- Views with the token that created a push are not counted; the recipient's are (tests read as a recipient).
- Ephemeral resources are opened in plan and in apply: reading a push uses up two views per run.
- OSS uses `expire_after_days`, commercial instances `expire_after_duration` (0-17); OSS answers unknown paths
  (requests, workspaces) with an HTML 404.
- An invalid `expire_after_views` is silently replaced by the default on OSS, so the provider validates 1-100.
- The instance stores only a digest of the API token: `scripts/acc-token.sh` issues a new token on every run.
