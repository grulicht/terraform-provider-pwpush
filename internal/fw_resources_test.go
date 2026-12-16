package internal

import (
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

func pushToken(s *terraform.State, addr string) string {
	if r := s.RootModule().Resources[addr]; r != nil {
		return r.Primary.ID
	}
	return ""
}

func TestPushResource_Lifecycle(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	cfg := fakeProviderConfig(f) + `
resource "pwpush_push" "p" {
  payload            = "s3cr3t"
  name               = "db"
  note               = "for the DBA"
  passphrase         = "open sesame"
  expire_after_days  = 2
  expire_after_views = 3
  retrieval_step     = false
}
`
	var token string
	unitSteps(t,
		resource.TestStep{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttrSet("pwpush_push.p", "id"),
			resource.TestCheckResourceAttrPair("pwpush_push.p", "id", "pwpush_push.p", "url_token"),
			resource.TestCheckResourceAttr("pwpush_push.p", "kind", "text"),
			resource.TestCheckResourceAttr("pwpush_push.p", "expired", "false"),
			resource.TestCheckResourceAttr("pwpush_push.p", "views_remaining", "3"),
			resource.TestCheckResourceAttr("pwpush_push.p", "days_remaining", "2"),
			resource.TestCheckResourceAttr("pwpush_push.p", "deletable_by_viewer", "true"),
			resource.TestCheckResourceAttr("pwpush_push.p", "recreate_on_expiry", "false"),
			resource.TestCheckResourceAttr("pwpush_push.p", "account_id", "0"),
			resource.TestCheckNoResourceAttr("pwpush_push.p", "expire_after_duration"),
			resource.TestMatchResourceAttr("pwpush_push.p", "html_url", regexp.MustCompile(`/p/tok\d+$`)),
			resource.TestMatchResourceAttr("pwpush_push.p", "json_url", regexp.MustCompile(`/p/tok\d+\.json$`)),
			func(s *terraform.State) error {
				token = pushToken(s, "pwpush_push.p")
				p := f.push(token)
				if p == nil || *p.Payload != "s3cr3t" || *p.Passphrase != "open sesame" || p.owner != "owner" {
					return fmt.Errorf("push not created as configured: %+v", p)
				}
				return nil
			},
		)},
		resource.TestStep{Config: cfg, ConfigPlanChecks: emptyPlan()},
		resource.TestStep{
			Config: cfg, ResourceName: "pwpush_push.p", ImportState: true, ImportStateVerify: true,
			ImportStateVerifyIgnore: []string{"payload", "passphrase"},
		},
		resource.TestStep{Config: fakeProviderConfig(f), Check: func(*terraform.State) error {
			if p := f.push(token); p == nil || !p.Deleted {
				return fmt.Errorf("destroy did not expire the push")
			}
			return nil
		}},
	)
}

// TestPushResource_ExpiredStays: an expired push stays in the state with
// expired = true and plans nothing.
func TestPushResource_ExpiredStays(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	cfg := fakeProviderConfig(f) + `resource "pwpush_push" "p" { payload = "x" }`
	var token string
	unitSteps(t,
		resource.TestStep{Config: cfg, Check: func(s *terraform.State) error {
			token = pushToken(s, "pwpush_push.p")
			return nil
		}},
		resource.TestStep{
			PreConfig: func() { f.expire(token) },
			Config:    cfg, ConfigPlanChecks: emptyPlan(),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("pwpush_push.p", "expired", "true"),
				resource.TestCheckResourceAttr("pwpush_push.p", "views_remaining", "0"),
				resource.TestCheckResourceAttrSet("pwpush_push.p", "expired_on"),
			),
		},
	)
}

// TestPushResource_RecreateOnExpiry: with recreate_on_expiry an expired push
// is replaced by a new one.
func TestPushResource_RecreateOnExpiry(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	cfg := fakeProviderConfig(f) + `
resource "pwpush_push" "p" {
  payload            = "x"
  recreate_on_expiry = true
}
`
	var first string
	unitSteps(t,
		resource.TestStep{Config: cfg, Check: func(s *terraform.State) error {
			first = pushToken(s, "pwpush_push.p")
			return nil
		}},
		resource.TestStep{
			PreConfig: func() { f.expire(first) },
			Config:    cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("pwpush_push.p", plancheck.ResourceActionCreate),
			}},
			Check: func(s *terraform.State) error {
				if second := pushToken(s, "pwpush_push.p"); second == first || second == "" {
					return fmt.Errorf("expired push %s was not replaced (now %q)", first, second)
				}
				return nil
			},
		},
	)
}

// TestPushResource_WriteOnly: payload_wo reaches the API and stays out of
// the plan and the state; the ephemeral pwpush_password generates it.
func TestPushResource_WriteOnly(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	cfg := fakeProviderConfig(f) + `
ephemeral "pwpush_password" "pw" {
  type   = "passphrase"
  results_count = 2
}

resource "pwpush_push" "p" {
  payload_wo         = ephemeral.pwpush_password.pw.result
  payload_wo_version = 1
}
`
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		ProtoV5ProviderFactories: testProtoV5Factories,
		Steps: []resource.TestStep{
			{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr("pwpush_push.p", "payload"),
				resource.TestCheckNoResourceAttr("pwpush_push.p", "payload_wo"),
				func(s *terraform.State) error {
					p := f.push(pushToken(s, "pwpush_push.p"))
					if p == nil || *p.Payload != "generated-passphrase-1" {
						return fmt.Errorf("payload_wo not sent: %+v", p)
					}
					return nil
				},
			)},
			{Config: cfg, ConfigPlanChecks: emptyPlan()},
		},
	})
}

func TestPushResource_Files(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(file, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	unitSteps(t, resource.TestStep{
		Config: fakeProviderConfig(f) + fmt.Sprintf(`
resource "pwpush_push" "p" {
  files = [%q]
}
`, file),
		Check: func(s *terraform.State) error {
			p := f.push(pushToken(s, "pwpush_push.p"))
			if p == nil || p.kind != "file" || len(p.Files) != 1 || p.Files[0].Filename != "secret.txt" {
				return fmt.Errorf("file push not created: %+v", p)
			}
			return nil
		},
	})
}

// TestPushResource_Anonymous: without a token pushes are created anonymously
// and the state is kept as it is (nothing can be read).
func TestPushResource_Anonymous(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	cfg := fakeProviderConfigAnonymous(f) + `resource "pwpush_push" "p" { payload = "x" }`
	unitSteps(t,
		resource.TestStep{Config: cfg, Check: func(s *terraform.State) error {
			if p := f.push(pushToken(s, "pwpush_push.p")); p == nil || p.owner != "" {
				return fmt.Errorf("anonymous push not created: %+v", p)
			}
			if f.called("GET /api/v2/pushes/active") {
				return fmt.Errorf("listed pushes without a token")
			}
			return nil
		}},
		resource.TestStep{Config: cfg, ConfigPlanChecks: emptyPlan()},
	)
}

// TestPushResource_Pro: the commercial arguments are sent as the API expects.
func TestPushResource_Pro(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	unitSteps(t, resource.TestStep{
		Config: fakeProviderConfig(f) + `
resource "pwpush_push" "p" {
  payload                  = "x"
  kind                     = "url"
  expire_after_duration    = 3
  notify_emails_to         = "a@example.com,b@example.com"
  notify_emails_to_locale  = "de"
  notify_recipients        = false
  authenticated_recipients = true
  workspace_id             = "acct_k9Lm2nPqR"
}
`,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("pwpush_push.p", "expire_after_duration", "3"),
			resource.TestCheckResourceAttrSet("pwpush_push.p", "expires_at"),
			func(s *terraform.State) error {
				p := f.push(pushToken(s, "pwpush_push.p"))
				if p == nil || p.kind != "url" || *p.ExpireAfterDuration != 3 || string(p.AccountID) != "acct_k9Lm2nPqR" ||
					p.NotifyEmailsTo == nil || *p.NotifyEmailsTo != "a@example.com,b@example.com" {
					return fmt.Errorf("commercial arguments not sent: %+v", p)
				}
				return nil
			},
		),
	})
}

func TestPushResource_AccountID(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	unitSteps(t, resource.TestStep{
		Config: fakeProviderConfig(f) + `
resource "pwpush_push" "p" {
  payload    = "x"
  account_id = 42
}
`,
		Check: func(s *terraform.State) error {
			if p := f.push(pushToken(s, "pwpush_push.p")); p == nil || string(p.AccountID) != "42" {
				return fmt.Errorf("account_id not sent as workspace_id: %+v", p)
			}
			return nil
		},
	})
}

func TestPushResource_Validation(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	for name, c := range map[string]struct{ body, err string }{
		"no payload":   {`kind = "text"`, `At least one of these attributes must be configured`},
		"both":         {"payload = \"x\"\npayload_wo = \"y\"", `cannot be configured together`},
		"views":        {"payload = \"x\"\nexpire_after_views = 101", `must be between 1 and 100`},
		"duration":     {"payload = \"x\"\nexpire_after_duration = 18", `must be between 0 and 17`},
		"kind":         {"payload = \"x\"\nkind = \"password\"", `value must be one of`},
		"account both": {"payload = \"x\"\naccount_id = 1\nworkspace_id = \"acct_x\"", `cannot be configured together`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			unitSteps(t, resource.TestStep{
				Config:      fakeProviderConfig(f) + "resource \"pwpush_push\" \"p\" {\n" + c.body + "\n}\n",
				ExpectError: regexp.MustCompile(c.err),
			})
		})
	}
}

// TestPushResource_DeleteNotOwner: a push that cannot be expired (created
// by someone else, not deletable by viewers) leaves the state with a warning.
func TestPushResource_DeleteNotOwner(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	cfg := fakeProviderConfig(f) + `
resource "pwpush_push" "p" {
  payload             = "x"
  deletable_by_viewer = false
}
`
	var token string
	unitSteps(t,
		resource.TestStep{Config: cfg, Check: func(s *terraform.State) error {
			token = pushToken(s, "pwpush_push.p")
			f.mu.Lock()
			f.pushes[token].owner = "someone-else"
			f.mu.Unlock()
			return nil
		}},
		resource.TestStep{Config: fakeProviderConfig(f), Check: func(*terraform.State) error {
			if p := f.push(token); p.Deleted {
				return fmt.Errorf("push of another user was expired")
			}
			return nil
		}},
	)
}

func TestRequestResource_Lifecycle(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	cfg := fakeProviderConfig(f) + `
resource "pwpush_request" "r" {
  request              = "Please send the API key."
  name                 = "api key"
  close_after_duration = 8
  include_requestor    = true
}
`
	var token string
	unitSteps(t,
		resource.TestStep{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("pwpush_request.r", "state", "open"),
			resource.TestCheckResourceAttr("pwpush_request.r", "include_requestor", "true"),
			resource.TestCheckResourceAttr("pwpush_request.r", "retrieval_step", "true"),
			resource.TestMatchResourceAttr("pwpush_request.r", "html_url", regexp.MustCompile(`/r/req\d+$`)),
			func(s *terraform.State) error {
				token = pushToken(s, "pwpush_request.r")
				return nil
			},
		)},
		resource.TestStep{Config: cfg, ConfigPlanChecks: emptyPlan()},
		resource.TestStep{
			Config: cfg, ResourceName: "pwpush_request.r", ImportState: true, ImportStateVerify: true,
			ImportStateVerifyIgnore: []string{"request"},
		},
		resource.TestStep{Config: fakeProviderConfig(f), Check: func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.requests[token].State != "closed" {
				return fmt.Errorf("destroy did not close the request")
			}
			return nil
		}},
	)
}

// TestRequestResource_OSS: requests need a commercial instance.
func TestRequestResource_OSS(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	unitSteps(t, resource.TestStep{
		Config:      fakeProviderConfig(f) + `resource "pwpush_request" "r" { request = "x" }`,
		ExpectError: regexp.MustCompile(`pwpush_request is not available on this instance`),
	})
}
