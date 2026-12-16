<p align="center">
  <a href="https://registry.terraform.io/providers/grulicht/pwpush/latest/docs">
    <img src="https://www.datocms-assets.com/2885/1731373310-terraform_white.svg" alt="Terraform Logo" width="200">
  </a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://github.com/grulicht/terraform-provider-pwpush">
    <img src="https://docs.pwpush.com/assets/images/logo-transparent-sm-bare.png" alt="pwpush-provider-terraform" width="200">
  </a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://search.opentofu.org/provider/grulicht/pwpush/latest">
    <img src="https://raw.githubusercontent.com/opentofu/brand-artifacts/main/full/transparent/SVG/on-dark.svg#gh-dark-mode-only" alt="pwpush-provider-opentofu" width="200">
  </a>
  <h3 align="center" style="font-weight: bold">Terraform Provider for Password Pusher</h3>
  <p align="center">
    <a href="https://github.com/grulicht/terraform-provider-pwpush/graphs/contributors">
      <img alt="Contributors" src="https://img.shields.io/github/contributors/grulicht/terraform-provider-pwpush">
    </a>
    <a href="https://golang.org/doc/devel/release.html">
      <img alt="GitHub go.mod Go version" src="https://img.shields.io/github/go-mod/go-version/grulicht/terraform-provider-pwpush">
    </a>
    <a href="https://github.com/grulicht/terraform-provider-pwpush/actions?query=workflow%3Arelease">
      <img alt="GitHub Workflow Status" src="https://img.shields.io/github/actions/workflow/status/grulicht/terraform-provider-pwpush/release.yml?label=release">
    </a>
    <a href="https://github.com/grulicht/terraform-provider-pwpush/releases">
      <img alt="GitHub release (latest by date including pre-releases)" src="https://img.shields.io/github/v/release/grulicht/terraform-provider-pwpush?include_prereleases">
    </a>
  </p>
  <p align="center">
    <a href="https://github.com/grulicht/terraform-provider-pwpush/tree/main/docs"><strong>Explore the docs »</strong></a>
  </p>
</p>

# Password Pusher Terraform/OpenTofu Provider

A Terraform/OpenTofu provider for [Password Pusher](https://pwpush.com/) through its
[API v2](https://docs.pwpush.com/docs/api-v2/): share secrets, URLs, QR codes and files behind expiring secret
URLs, ask people for secrets with requests, generate passwords and keep all of it out of the Terraform state.
It works with pwpush.com and its regional instances (us., eu., au.pwpush.com), Password Pusher Pro and self-hosted
open-source instances.

---

## 💼 Use Cases

Here are practical scenarios where using the `pwpush` Terraform provider is ideal compared to manual usage:

- ✅ **GitOps & automation**: Push secrets in CI/CD pipelines as part of automated infrastructure provisioning.
- 🔐 **Temporary credential sharing**: Safely share credentials with newly created users, contractors, or services.
- 🛠️ **Immutable environments**: Recreate secrets on every Terraform run as part of a secure, reproducible workflow.
- 📤 **Credential delivery**: Deliver generated passwords (e.g., via Terraform random provider) to human recipients.
- 🚫 **Avoid storing secrets in state files**: Send secrets via expiring link instead of embedding in outputs or storage.
- 🧪 **Secret testing environments**: Create disposable, time-limited secrets for test or staging use.
- 🧾 **Auditable provisioning**: Keep track of when secrets are pushed and for what purpose via version control.
- 📦 **Multi-platform provisioning**: Coordinate secret delivery alongside cloud or on-prem resource provisioning.

This provider makes it easy to integrate secure secret sharing into infrastructure-as-code workflows, especially where automation and reproducibility are key.

---

## Requirements

- Terraform 1.0+ or OpenTofu 1.6+ (write-only arguments need Terraform 1.11+, ephemeral resources Terraform 1.10+ or
  OpenTofu 1.11+, actions and list resources Terraform 1.14+)
- A Password Pusher instance: pwpush.com, Password Pusher Pro or the open-source edition
- Go 1.27+ (to build from source)

---

## Provider Support

| Provider                                                                 | Status                                                              |
|--------------------------------------------------------------------------|----------------------------------------------------------------------|
| [Terraform](https://registry.terraform.io/providers/grulicht/pwpush/latest)  | ![Done](https://img.shields.io/badge/status-done-brightgreen)       |
| [OpenTofu](https://search.opentofu.org/provider/grulicht/pwpush/latest)      | ![Done](https://img.shields.io/badge/status-done-brightgreen)       |

---

## Example

```hcl
terraform {
  required_providers {
    pwpush = {
      source  = "grulicht/pwpush"
      version = "~> 1.0"
    }
  }
}

provider "pwpush" {
  endpoint = "https://eu.pwpush.com" # defaults to https://pwpush.com
  token    = var.pwpush_token        # API token of your account
}

# Generate a password and push it without storing it in the state.
ephemeral "pwpush_password" "db" {
  length = 24
}

resource "pwpush_push" "db" {
  payload_wo         = ephemeral.pwpush_password.db.result
  payload_wo_version = 1
  expire_after_views = 2
}

output "secret_url" {
  value = pwpush_push.db.html_url
}
```

---

## Authentication

The provider sends the API token of your account as `Authorization: Bearer` (API v2). Without a token it creates
anonymous pushes where the instance allows them, but cannot attach files, refresh, list, import or audit pushes.

### Environment Variables

```bash
export PWPUSH_ENDPOINT="https://pwpush.example.com"
export PWPUSH_TOKEN="your-api-token"
```

| Name              | Type        | Description                                                                         |
|-------------------|-------------|-------------------------------------------------------------------------------------|
| `endpoint`        | string      | URL of the instance (`PWPUSH_ENDPOINT`). Default: `https://pwpush.com`              |
| `token`           | string      | API token (`PWPUSH_TOKEN`), sensitive                                               |
| `email`           | string      | Deprecated and ignored: API v2 authenticates with the token alone                   |
| `skip_ssl_verify` | bool        | Skip TLS certificate verification (`PWPUSH_SKIP_SSL_VERIFY`). Default: `false`      |
| `ca_cert_file`    | string      | PEM file with the CA of the instance's certificate (`PWPUSH_CA_CERT_FILE`)          |
| `custom_headers`  | map(string) | Headers added to every request (e.g. for an authenticating proxy)                   |
| `max_retries`     | number      | Retries of transient failures (`PWPUSH_MAX_RETRIES`). Default: `5`                  |
| `request_timeout` | string      | Time limit of one request, e.g. `"2m"` (`PWPUSH_REQUEST_TIMEOUT`)                   |

---

## 🧩 Supported Types

| Type | Kind | Docs | Edition |
|------|------|------|---------|
| `pwpush_push` | resource, list resource | [push](docs/resources/push.md) | all |
| `pwpush_request` | resource, list resource | [request](docs/resources/request.md) | commercial |
| `pwpush_version` | data source | [version](docs/data-sources/version.md) | all |
| `pwpush_pushes` | data source | [pushes](docs/data-sources/pushes.md) | all (token) |
| `pwpush_push_preview` | data source | [push_preview](docs/data-sources/push_preview.md) | all |
| `pwpush_push_audit` | data source | [push_audit](docs/data-sources/push_audit.md) | all (token) |
| `pwpush_requests` | data source | [requests](docs/data-sources/requests.md) | commercial |
| `pwpush_request_preview` | data source | [request_preview](docs/data-sources/request_preview.md) | commercial |
| `pwpush_request_audit` | data source | [request_audit](docs/data-sources/request_audit.md) | commercial |
| `pwpush_workspaces` | data source | [workspaces](docs/data-sources/workspaces.md) | commercial |
| `pwpush_password` | ephemeral resource | [password](docs/ephemeral-resources/password.md) | all |
| `pwpush_push_secret` | ephemeral resource | [push_secret](docs/ephemeral-resources/push_secret.md) | all |
| `pwpush_request_response` | ephemeral resource | [request_response](docs/ephemeral-resources/request_response.md) | commercial |
| `pwpush_push_expire` | action | [push_expire](docs/actions/push_expire.md) | all |
| `pwpush_request_close` | action | [request_close](docs/actions/request_close.md) | commercial |
| `pwpush_request_respond` | action | [request_respond](docs/actions/request_respond.md) | commercial |

"Commercial" is pwpush.com (and its regional instances) and Password Pusher Pro; the provider reads the edition
from `GET /api/v2/version` and fails with a clear error where a feature is missing. Examples are in
[examples/](examples/).

### Upgrading from v0.x

v1.0.0 moved from the API v1 to the API v2 and from the Plugin SDK to the Plugin Framework. Existing
configurations and states keep working and the upgrade plans no change; `email` is ignored, `payload` and
`passphrase` are sensitive and `account_id` is deprecated in favour of `workspace_id`. See
[CHANGELOG.md](CHANGELOG.md).

---

### 💡 Missing a feature?

Open a [feature request](https://github.com/grulicht/terraform-provider-pwpush/issues) or [contribute](https://github.com/grulicht/terraform-provider-pwpush/pulls) directly.

---

## ✅ Testing

- **Unit tests** run real Terraform (and OpenTofu) against a fake Password Pusher API, including upgrade tests
  that apply with v0.1.2 and plan with the new build.
- **Acceptance tests** run against Password Pusher (open-source edition) in Docker:
  `make acc-up && make testacc && make acc-down`.
- **API coverage**: every operation of the API v2 is called by the unit tests or listed with a reason
  (`make api-coverage`).
- **E2E tests** apply and destroy [e2e-tests/](e2e-tests/) daily and on every pull request.

### 🧪 Local Testing

Start Password Pusher with Docker Compose and open it in your browser:

```sh
make up
make launch
```

To try a change of the provider, `make validate-local` validates the examples against the local build, or:

```sh
make build
make install-plugin
```

and use `source = "localdomain/local/pwpush"` in `required_providers`.

---

## 📍 Roadmap

See [Issues](https://github.com/grulicht/terraform-provider-pwpush/issues) and [CONTRIBUTING.md](./.github/CONTRIBUTING.md) for development plans.

---

## 👤 Author

Maintained by [Tomáš Grulich](https://github.com/grulicht).

---

## 📜 License

MIT License. See [LICENSE](./LICENSE).

---

## 🙌 Acknowledgements

- [Password Pusher](https://pwpush.com)
- HashiCorp Terraform
- [OpenTofu](https://opentofu.org)
