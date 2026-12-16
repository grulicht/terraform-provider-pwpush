.DEFAULT_GOAL := help

.PHONY: help
help:
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "Available targets:"
	@echo "  build                  Compile the Terraform provider binary"
	@echo "  install-plugin         Install compiled provider binary to local Terraform plugin directory"
	@echo "  init                   Initialize Terraform in each examples/* project"
	@echo "  validate               Validate Terraform configuration in each project"
	@echo "  fmt-check              Check formatting of Terraform files"
	@echo "  fmt                    Format Terraform files"
	@echo "  docs                   Generate terraform-docs in each project (if main.tf exists)"
	@echo "  o-init                 Initialize OpenTofu in each examples/* project"
	@echo "  o-validate             Validate OpenTofu configuration"
	@echo "  o-fmt-check            Check formatting of OpenTofu files"
	@echo "  o-fmt                  Format OpenTofu files"
	@echo "  up                     Start Docker Compose services"
	@echo "  launch                 Open http://localhost:5100 in default browser"
	@echo "  down                   Stop Docker Compose services"
	@echo "  go-fmt-check           Check formatting of Go source files"
	@echo "  go-fmt                 Format Go source files"
	@echo "  validate-local         Validate examples/ and e2e-tests/ against the local build"
	@echo "  lint                   Run golangci-lint"
	@echo "  unit-test              Run the unit tests (real Terraform against a fake Password Pusher API)"
	@echo "  test-coverage          Unit tests with a coverage profile"
	@echo "  acc-up / acc-down      Start / stop Password Pusher for the acceptance tests (PWPUSH_VERSION=2.20.1)"
	@echo "  testacc                Run the acceptance tests against the instance of acc-up"
	@echo "  schema-lint            Check every schema field has a description"
	@echo "  sensitive-lint         Check secret-like fields are marked sensitive"
	@echo "  import-doc-lint        Check importable resources document import"
	@echo "  docs-drift-check       Check the templates against the schema"
	@echo "  docs-generate          Generate docs/ from templates/ (tfplugindocs)"
	@echo "  docs-generate-check    Fail when docs/ is not what docs-generate produces"
	@echo "  govulncheck            Scan the provider binary for known vulnerabilities"
	@echo "  sec                    trivy (dependencies, Docker setups) and govulncheck"
	@echo "  api-coverage           Check the provider covers the Password Pusher API v2"
	@echo ""
	@echo "Environment:"
	@echo "  TDIR                   Directory to run Terraform/OpenTofu in (set internally)"
	@echo "  TCMD                   Terraform/OpenTofu command (init, validate, fmt, etc.)"
	@echo ""

### Terraform
.PHONY: build
build:
	go build -o terraform-provider-pwpush

.PHONY: install-plugin
install-plugin:
	mkdir -p ~/.terraform.d/plugins/localdomain/local/pwpush/0.1.0/$$(go env GOOS)_$$(go env GOARCH)/
	cp terraform-provider-pwpush ~/.terraform.d/plugins/localdomain/local/pwpush/0.1.0/$$(go env GOOS)_$$(go env GOARCH)/

# validate-local validates every configuration with the provider built from
# this checkout (dev_overrides), so types not released yet validate too.
DEV_DIR := $(CURDIR)/.dev
TF_BIN ?= terraform

.PHONY: validate-local
validate-local:
	@mkdir -p $(DEV_DIR)
	go build -o $(DEV_DIR)/terraform-provider-pwpush .
	@printf 'provider_installation {\n  dev_overrides {\n    "grulicht/pwpush" = "%s"\n  }\n  direct {}\n}\n' "$(DEV_DIR)" > $(DEV_DIR)/terraformrc
	@status=0; for dir in $$(find examples e2e-tests -mindepth 1 -maxdepth 1 -type d); do \
		[ -f $$dir/main.tf ] || continue; \
		if TF_CLI_CONFIG_FILE=$(DEV_DIR)/terraformrc $(TF_BIN) -chdir=$$dir validate -no-color >/dev/null 2>$(DEV_DIR)/err; then \
			echo "ok   $$dir"; \
		else \
			echo "FAIL $$dir"; cat $(DEV_DIR)/err; status=1; \
		fi; \
	done; exit $$status

.PHONY: init
init:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _terraform TDIR=$$project TCMD=init ; \
	done

.PHONY: validate
validate:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _terraform TDIR=$$project TCMD=validate ; \
	done

.PHONY: fmt-check
fmt-check:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _terraform TDIR=$$project TCMD="fmt -check" ; \
	done

.PHONY: fmt
fmt:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _terraform TDIR=$$project TCMD="fmt" ; \
	done
	@for project in $$(find e2e-tests -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _terraform TDIR=$$project TCMD="fmt" ; \
	done

_terraform:
	terraform -chdir=${TDIR} ${TCMD}

### DOCS
.PHONY: docs
docs:
	@for dir in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		if [ -f $$dir/main.tf ]; then \
			terraform-docs -c .terraform-docs.yml $$dir; \
		fi; \
	done
	@for dir in $$(find e2e-tests -type d -mindepth 1 -maxdepth 1); do \
		if [ -f $$dir/main.tf ]; then \
			terraform-docs -c .terraform-docs.yml $$dir; \
		fi; \
	done

### Opentofu
.PHONY: o-init
o-init:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _opentofu TDIR=$$project TCMD=init ; \
	done

.PHONY: o-validate
o-validate:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _opentofu TDIR=$$project TCMD=validate ; \
	done

.PHONY: o-fmt-check
o-fmt-check:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _opentofu TDIR=$$project TCMD="fmt -check" ; \
	done

.PHONY: o-fmt
o-fmt:
	@for project in $$(find examples -type d -mindepth 1 -maxdepth 1); do \
		$(MAKE) _opentofu TDIR=$$project TCMD="fmt" ; \
	done

_opentofu:
	tofu -chdir=${TDIR} ${TCMD}

### Docker
.PHONY: up
up:
	docker compose -f docker/docker-compose.yml up -d

.PHONY: launch
launch:
	@URL=$${URL:-http://localhost:5100} ; \
	echo "Opening $${URL} ..." ; \
	OS=$$(uname | tr '[:upper:]' '[:lower:]') ; \
	if [ "$$OS" = "linux" ]; then \
		xdg-open "$${URL}" >/dev/null 2>&1 || echo "Could not open browser (xdg-open not found?)" ; \
	elif [ "$$OS" = "darwin" ]; then \
		open "$${URL}" ; \
	else \
		echo "Cannot open browser automatically on this OS: $$OS" ; \
	fi

.PHONY: down
down:
	docker compose -f docker/docker-compose.yml down

### Go
.PHONY: go-fmt-check
go-fmt-check:
	@echo "Checking Go code formatting..."
	@unformatted=$$(find . -type f -name '*.go' 2>/dev/null | xargs gofmt -s -l); \
	if [ -n "$$unformatted" ]; then \
		echo "The following files are not properly formatted:"; \
		echo "$$unformatted"; \
		echo ""; \
		echo "Run 'make go-fmt' to format them."; \
		exit 1; \
	else \
		echo "All Go files are properly formatted."; \
	fi

.PHONY: go-fmt
go-fmt:
	@echo "Formatting Go code..."
	@find . -type f -name '*.go' 2>/dev/null | xargs gofmt -s -w
	@echo "Done."

### Tests and lints

GOBIN := $(shell go env GOPATH)/bin

.PHONY: lint
lint:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
	$(GOBIN)/golangci-lint run ./internal/ .

# The upgrade tests apply with v0.1.2 first: they install it from a local
# mirror (scripts/tf-test-mirror.sh) instead of the registry.
TF_TEST_MIRROR_DIR ?= $(CURDIR)/.tfmirror

.PHONY: unit-test
unit-test:
	TF_CLI_CONFIG_FILE="$$(scripts/tf-test-mirror.sh "$(TF_TEST_MIRROR_DIR)")" \
		go test ./... -count=1 -race -timeout 30m

.PHONY: test-coverage
test-coverage:
	TF_CLI_CONFIG_FILE="$$(scripts/tf-test-mirror.sh "$(TF_TEST_MIRROR_DIR)")" \
		go test ./internal/ -count=1 -timeout 30m -covermode=atomic -coverprofile=coverage.out
	@go tool cover -func=coverage.out | tail -1

# Acceptance tests against Password Pusher (open-source edition) in Docker:
# make acc-up PWPUSH_VERSION=2.20.1 && make testacc && make acc-down
PWPUSH_VERSION ?= 2.20.1
ACC_COMPOSE = docker compose -p pwpush-acc -f docker/acc/docker-compose.yml

.PHONY: acc-up
acc-up:
	PWPUSH_VERSION=$(PWPUSH_VERSION) $(ACC_COMPOSE) up -d
	@for i in $$(seq 1 60); do \
		if curl -sf http://localhost:5100/api/v2/version >/dev/null; then \
			echo "Password Pusher $(PWPUSH_VERSION) is up"; exit 0; fi; \
		sleep 5; \
	done; $(ACC_COMPOSE) logs --tail 50; echo "Password Pusher did not come up"; exit 1

.PHONY: acc-down
acc-down:
	$(ACC_COMPOSE) down -v

.PHONY: testacc
testacc:
	TF_ACC=1 PWPUSH_ENDPOINT=$${PWPUSH_ENDPOINT:-http://localhost:5100} \
	PWPUSH_TOKEN="$${PWPUSH_TOKEN:-$$(scripts/acc-token.sh)}" \
	TF_CLI_CONFIG_FILE="$$(scripts/tf-test-mirror.sh "$(TF_TEST_MIRROR_DIR)")" \
		go test ./internal/ -v -count=1 -timeout 30m -run '^TestAcc'

.PHONY: schema-lint
schema-lint:
	go run ./internal/tools/schemalint ./internal/

.PHONY: sensitive-lint
sensitive-lint:
	go run ./internal/tools/sensitivelint ./internal/

.PHONY: import-doc-lint
import-doc-lint:
	go run ./internal/tools/importdoclint .

.PHONY: docs-drift-check
docs-drift-check:
	go run ./internal/tools/docsdriftlint .

# docs/ is generated by terraform-plugin-docs from templates/ and the schema:
# edit templates/<kind>/<name>.md.tmpl, never docs/, then run docs-generate.
TFPLUGINDOCS = go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0

.PHONY: docs-generate
docs-generate:
	$(TFPLUGINDOCS) generate --provider-name pwpush --rendered-provider-name "Password Pusher"

.PHONY: docs-generate-check
docs-generate-check: docs-generate
	@if [ -n "$$(git status --porcelain -- docs/)" ]; then \
		git status --short -- docs/; \
		echo "docs/ is out of date: edit templates/ and run 'make docs-generate'."; exit 1; \
	fi
	@echo "docs/ is up to date."

.PHONY: sec
sec: trivy govulncheck

.PHONY: trivy
trivy:
	docker run --rm -v $(CURDIR):/workspace:ro aquasec/trivy:0.69.3 fs --scanners vuln,misconfig --severity CRITICAL,HIGH --exit-code 1 --ignorefile /workspace/.trivyignore /workspace

.PHONY: govulncheck
govulncheck: build
	go install golang.org/x/vuln/cmd/govulncheck@latest
	$(GOBIN)/govulncheck -mode binary terraform-provider-pwpush

# api-coverage checks every operation of the Password Pusher API v2 (the
# hand-written specification in internal/tools/apicoveragelint/api-v2.yaml,
# from https://docs.pwpush.com/docs/api-v2/) is called by the unit tests or
# listed in internal/tools/apicoveragelint/ignore.txt with a reason.
.PHONY: api-coverage
api-coverage:
	PWPUSH_API_COVERAGE_OUT=$(CURDIR)/api-calls.txt \
	TF_CLI_CONFIG_FILE="$$(scripts/tf-test-mirror.sh "$(TF_TEST_MIRROR_DIR)")" \
		go test ./internal/ -count=1 -timeout 30m >/dev/null
	go run ./internal/tools/apicoveragelint -calls api-calls.txt internal/tools/apicoveragelint/api-v2.yaml
