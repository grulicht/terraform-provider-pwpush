package internal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// Acceptance tests against a real instance: make acc-up && make testacc
// (the open-source edition in Docker). They create, read and expire pushes
// of the token's user.

// accClient is a client for the acceptance tests' own checks.
func accClient(t *testing.T) *APIClient {
	t.Helper()
	c, err := newAPIClient(providerConfig{Endpoint: os.Getenv("PWPUSH_ENDPOINT"), Token: os.Getenv("PWPUSH_TOKEN"), MaxRetries: 5})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// accPush reads a push of the token's user from the lists.
func accPush(t *testing.T, token string) (apiPush, bool) {
	t.Helper()
	c := accClient(t)
	p, ended, found, err := c.pushes.lookup(context.Background(), c, token)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("push %s not found", token)
	}
	return p, ended || p.Expired
}

func accSteps(t *testing.T, checks []tfversion.TerraformVersionCheck, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV5ProviderFactories: testProtoV5Factories,
		TerraformVersionChecks:   checks,
		Steps:                    steps,
	})
}

func TestAccPush_Lifecycle(t *testing.T) {
	cfg := accProvider + `
resource "pwpush_push" "p" {
  payload            = "acc-secret"
  name               = "acceptance"
  note               = "terraform acceptance test"
  passphrase         = "acc-pass"
  expire_after_days  = 2
  expire_after_views = 3
  retrieval_step     = false
}
`
	var token string
	accSteps(t, nil,
		resource.TestStep{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("pwpush_push.p", "expired", "false"),
			resource.TestCheckResourceAttr("pwpush_push.p", "views_remaining", "3"),
			resource.TestCheckResourceAttr("pwpush_push.p", "deletable_by_viewer", "true"),
			resource.TestMatchResourceAttr("pwpush_push.p", "html_url", regexp.MustCompile(`/p/[^/]+$`)),
			func(s *terraform.State) error {
				token = pushToken(s, "pwpush_push.p")
				return nil
			},
		)},
		resource.TestStep{Config: cfg, ConfigPlanChecks: emptyPlan()},
		resource.TestStep{
			Config: cfg, ResourceName: "pwpush_push.p", ImportState: true, ImportStateVerify: true,
			ImportStateVerifyIgnore: []string{"payload", "passphrase"},
		},
		resource.TestStep{Config: accProvider, Check: func(*terraform.State) error {
			if _, expired := accPush(t, token); !expired {
				return fmt.Errorf("destroy did not expire push %s", token)
			}
			return nil
		}},
	)
}

// TestAccPush_SecretAndExpiry: the ephemeral pwpush_push_secret reads the
// payload as a recipient (without a token: the creator's views are not
// counted). Once the recipient used up the views, the push stays in the
// state with expired = true and plans nothing.
func TestAccPush_SecretAndExpiry(t *testing.T) {
	src := accProvider + `
resource "pwpush_push" "src" {
  payload            = "read-me"
  expire_after_views = 3
  retrieval_step     = false
}
`
	read := src + `
provider "pwpush" {
  alias = "recipient"
  token = ""
}
ephemeral "pwpush_push_secret" "in" {
  provider  = pwpush.recipient
  url_token = pwpush_push.src.id
}
resource "pwpush_push" "copy" {
  payload_wo         = ephemeral.pwpush_push_secret.in.payload
  payload_wo_version = 1
}
`
	var token string
	accSteps(t, []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		resource.TestStep{Config: src, Check: func(s *terraform.State) error {
			token = pushToken(s, "pwpush_push.src")
			return nil
		}},
		resource.TestStep{Config: read, Check: func(s *terraform.State) error {
			c := accClient(t)
			p, err := retrieve[apiPush](context.Background(), c, pushPath(pushToken(s, "pwpush_push.copy")), "")
			if err != nil {
				return err
			}
			if p.Payload == nil || *p.Payload != "read-me" {
				return fmt.Errorf("copy has payload %v", p.Payload)
			}
			return nil
		}},
		resource.TestStep{
			// Use up the views left, however many the ephemeral resource used
			// (Terraform versions open it in plan, in apply or in both).
			PreConfig: func() {
				anon, err := newAPIClient(providerConfig{Endpoint: os.Getenv("PWPUSH_ENDPOINT"), MaxRetries: 5})
				if err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 3; i++ {
					p, err := retrieve[apiPush](context.Background(), anon, pushPath(token), "")
					if err != nil {
						t.Fatal(err)
					}
					if p.Expired || (p.ViewsRemaining != nil && *p.ViewsRemaining <= 0) {
						return
					}
				}
			},
			Config: src,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("pwpush_push.src", plancheck.ResourceActionNoop),
			}},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("pwpush_push.src", "expired", "true"),
				resource.TestCheckResourceAttr("pwpush_push.src", "views_remaining", "0"),
			),
		},
	)
}

func TestAccPush_GeneratedAndFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "acc.txt")
	if err := os.WriteFile(file, []byte("acceptance file"), 0o600); err != nil {
		t.Fatal(err)
	}
	accSteps(t, []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		resource.TestStep{
			Config: accProvider + fmt.Sprintf(`
ephemeral "pwpush_password" "pw" {
  type   = "passphrase"
  word_count = 4
}
resource "pwpush_push" "pw" {
  payload_wo         = ephemeral.pwpush_password.pw.result
  payload_wo_version = 1
}
resource "pwpush_push" "file" {
  payload = "see the attachment"
  files   = [%q]
}
resource "pwpush_push" "url" {
  payload = "https://example.com/"
  kind    = "url"
}
resource "pwpush_push" "qr" {
  payload = "WIFI:S:acc;T:WPA;P:secret;;"
  kind    = "qr"
}
`, file),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr("pwpush_push.pw", "payload"),
				resource.TestCheckResourceAttr("pwpush_push.file", "kind", "text"),
				resource.TestCheckResourceAttr("pwpush_push.url", "expired", "false"),
				resource.TestCheckResourceAttr("pwpush_push.qr", "expired", "false"),
				func(s *terraform.State) error {
					c := accClient(t)
					p, err := retrieve[apiPush](context.Background(), c, pushPath(pushToken(s, "pwpush_push.file")), "")
					if err != nil {
						return err
					}
					if len(p.Files) != 1 || p.Files[0].Filename != "acc.txt" {
						return fmt.Errorf("file not attached: %+v", p.Files)
					}
					pw, err := retrieve[apiPush](context.Background(), c, pushPath(pushToken(s, "pwpush_push.pw")), "")
					if err != nil {
						return err
					}
					if pw.Payload == nil || len(*pw.Payload) < 8 {
						return fmt.Errorf("generated passphrase not pushed: %v", pw.Payload)
					}
					return nil
				},
			),
		},
	)
}

func TestAccDataSources(t *testing.T) {
	base := accProvider + `
resource "pwpush_push" "p" {
  payload = "listed"
  name    = "acc-data-sources"
}
`
	accSteps(t, nil,
		resource.TestStep{Config: base},
		resource.TestStep{
			Config: base + `
data "pwpush_version" "v" {}
data "pwpush_pushes" "active" {}
data "pwpush_pushes" "expired" { status = "expired" }
data "pwpush_push_preview" "p" { url_token = pwpush_push.p.id }
data "pwpush_push_audit" "p" { url_token = pwpush_push.p.id }
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.pwpush_version.v", "edition", "oss"),
				resource.TestCheckResourceAttr("data.pwpush_version.v", "pro", "false"),
				resource.TestCheckResourceAttrSet("data.pwpush_version.v", "application_version"),
				resource.TestCheckTypeSetElemNestedAttrs("data.pwpush_pushes.active", "pushes.*", map[string]string{"name": "acc-data-sources"}),
				resource.TestCheckResourceAttrSet("data.pwpush_pushes.expired", "pushes.#"),
				resource.TestCheckResourceAttrPair("data.pwpush_push_preview.p", "url", "pwpush_push.p", "html_url"),
				resource.TestCheckResourceAttr("data.pwpush_push_audit.p", "logs.0.kind", "creation"),
			),
		},
	)
}

// TestAccProFeatures_OSS: the commercial types fail with a clear error on
// the open-source edition.
func TestAccProFeatures_OSS(t *testing.T) {
	accSteps(t, nil, resource.TestStep{
		Config:      accProvider + `resource "pwpush_request" "r" { request = "x" }`,
		ExpectError: regexp.MustCompile(`pwpush_request is not available on this instance`),
	})
}
