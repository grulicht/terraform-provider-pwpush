package internal

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestVersionDataSource(t *testing.T) {
	t.Parallel()
	for _, pro := range []bool{false, true} {
		t.Run(fmt.Sprintf("pro=%v", pro), func(t *testing.T) {
			t.Parallel()
			f := newFakePWPush(t)
			f.setPro(pro)
			edition := "oss"
			if pro {
				edition = "pro"
			}
			unitSteps(t, resource.TestStep{
				Config: fakeProviderConfigAnonymous(f) + `data "pwpush_version" "v" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.pwpush_version.v", "application_version", "2.20.1"),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "api_version", "2.0"),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "edition", edition),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "pro", fmt.Sprint(pro)),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "requests_enabled", fmt.Sprint(pro)),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "workspaces_enabled", fmt.Sprint(pro)),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "file_pushes_enabled", "true"),
					resource.TestCheckResourceAttr("data.pwpush_version.v", "anonymous_access", "true"),
					resource.TestMatchResourceAttr("data.pwpush_version.v", "features", regexp.MustCompile(`"password_generator"`)),
				),
			})
		})
	}
}

func TestPushDataSources(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	base := fakeProviderConfig(f) + `
resource "pwpush_push" "a" {
  payload = "a"
  name    = "first"
}
resource "pwpush_push" "b" { payload = "b" }
`
	reads := base + `
data "pwpush_pushes" "active" { depends_on = [pwpush_push.a, pwpush_push.b] }
data "pwpush_pushes" "expired" {
  status     = "expired"
  depends_on = [pwpush_push.a, pwpush_push.b]
}
data "pwpush_push_preview" "a" { url_token = pwpush_push.a.id }
data "pwpush_push_audit" "a" { url_token = pwpush_push.a.id }
`
	var b string
	unitSteps(t,
		resource.TestStep{Config: base, Check: func(s *terraform.State) error {
			b = pushToken(s, "pwpush_push.b")
			return nil
		}},
		resource.TestStep{
			PreConfig: func() { f.expire(b) },
			Config:    reads,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.pwpush_pushes.active", "status", "active"),
				resource.TestCheckResourceAttr("data.pwpush_pushes.active", "pushes.#", "1"),
				resource.TestCheckResourceAttr("data.pwpush_pushes.active", "pushes.0.name", "first"),
				resource.TestCheckResourceAttr("data.pwpush_pushes.expired", "pushes.#", "1"),
				resource.TestCheckResourceAttr("data.pwpush_pushes.expired", "pushes.0.expired", "true"),
				resource.TestCheckResourceAttrPair("data.pwpush_push_preview.a", "url", "pwpush_push.a", "html_url"),
				resource.TestCheckResourceAttr("data.pwpush_push_audit.a", "logs.#", "1"),
				resource.TestCheckResourceAttr("data.pwpush_push_audit.a", "logs.0.kind", "creation"),
			),
		},
	)
}

// TestPushesDataSource_Pages: every page of a long list is read.
func TestPushesDataSource_Pages(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.mu.Lock()
	for i := 0; i < 120; i++ {
		f.newPush(map[string]string{"payload": "x"}, nil, "owner")
	}
	f.mu.Unlock()
	unitSteps(t, resource.TestStep{
		Config: fakeProviderConfig(f) + `data "pwpush_pushes" "all" {}`,
		Check:  resource.TestCheckResourceAttr("data.pwpush_pushes.all", "pushes.#", "120"),
	})
}

func TestDataSources_NeedToken(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	unitSteps(t, resource.TestStep{
		Config:      fakeProviderConfigAnonymous(f) + `data "pwpush_pushes" "all" {}`,
		ExpectError: regexp.MustCompile(`pwpush_pushes needs an API token`),
	})
}

func TestRequestDataSources(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	base := fakeProviderConfig(f) + `
resource "pwpush_request" "r" {
  request = "Send the key"
  name    = "key"
}
`
	unitSteps(t,
		resource.TestStep{Config: base},
		resource.TestStep{
			Config: base + `
data "pwpush_requests" "active" {}
data "pwpush_requests" "ready" { status = "ready" }
data "pwpush_requests" "open" { status = "open" }
data "pwpush_requests" "closed" { status = "closed" }
data "pwpush_request_preview" "r" { url_token = pwpush_request.r.id }
data "pwpush_request_audit" "r" { url_token = pwpush_request.r.id }
data "pwpush_workspaces" "all" {}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.pwpush_requests.active", "requests.#", "1"),
				resource.TestCheckResourceAttr("data.pwpush_requests.active", "requests.0.state", "open"),
				resource.TestCheckResourceAttr("data.pwpush_requests.active", "requests.0.workspace_id", "acct_oxQdpMWVm"),
				resource.TestCheckResourceAttr("data.pwpush_requests.ready", "requests.#", "0"),
				resource.TestCheckResourceAttr("data.pwpush_requests.open", "requests.#", "1"),
				resource.TestCheckResourceAttr("data.pwpush_requests.closed", "requests.#", "0"),
				resource.TestCheckResourceAttrPair("data.pwpush_request_preview.r", "url", "pwpush_request.r", "html_url"),
				resource.TestCheckResourceAttr("data.pwpush_request_audit.r", "logs.0.kind", "creation"),
				resource.TestCheckResourceAttr("data.pwpush_workspaces.all", "workspaces.#", "2"),
				resource.TestCheckResourceAttr("data.pwpush_workspaces.all", "workspaces.1.id", "acct_k9Lm2nPqR"),
			),
		},
	)
}

func TestProDataSources_OSS(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	for _, ds := range []string{`data "pwpush_workspaces" "w" {}`, `data "pwpush_requests" "r" {}`} {
		unitSteps(t, resource.TestStep{
			Config:      fakeProviderConfig(f) + ds,
			ExpectError: regexp.MustCompile(`is not available on this instance`),
		})
	}
}

// --- ephemeral resources and actions ----------------------------------------------

// TestEphemeral_PushSecretAndRequestResponse: the ephemeral resources read
// secrets into write-only arguments, outside the state.
func TestEphemeral_PushSecretAndRequestResponse(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	f.mu.Lock()
	src := f.newPush(map[string]string{"payload": "from-a-colleague", "passphrase": "pp"}, nil, "")
	answer := "sk_live_from_customer"
	q := &fakeRequest{owner: "owner"}
	q.URLToken, q.State, q.Response = "req4242", "ready", &answer
	f.requests[q.URLToken] = q
	f.mu.Unlock()
	cfg := fakeProviderConfig(f) + fmt.Sprintf(`
ephemeral "pwpush_push_secret" "in" {
  url_token  = %q
  passphrase = "pp"
}
resource "pwpush_push" "copy" {
  payload_wo         = ephemeral.pwpush_push_secret.in.payload
  payload_wo_version = 1
}
ephemeral "pwpush_request_response" "answer" {
  url_token = "req4242"
}
resource "pwpush_push" "answer" {
  payload_wo         = ephemeral.pwpush_request_response.answer.response
  payload_wo_version = 1
}
`, src.URLToken)
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		ProtoV5ProviderFactories: testProtoV5Factories,
		Steps: []resource.TestStep{{
			Config: cfg,
			Check: func(s *terraform.State) error {
				p := f.push(pushToken(s, "pwpush_push.copy"))
				if p == nil || *p.Payload != "from-a-colleague" {
					return fmt.Errorf("push secret not read: %+v", p)
				}
				if a := f.push(pushToken(s, "pwpush_push.answer")); a == nil || *a.Payload != answer {
					return fmt.Errorf("request response not read: %+v", a)
				}
				return nil
			},
		}},
	})
}

type skipOnOpenTofu struct{ feature string }

func (s skipOnOpenTofu) CheckTerraformVersion(_ context.Context, _ tfversion.CheckTerraformVersionRequest, resp *tfversion.CheckTerraformVersionResponse) {
	if cliIsOpenTofu() {
		resp.Skip = "OpenTofu does not support " + s.feature
	}
}

// actionConfig invokes an action once, from the after_create trigger of a
// terraform_data resource.
func actionConfig(typ, body string) string {
	return fmt.Sprintf(`
action %[1]q "this" {
  config {
%[2]s
  }
}

resource "terraform_data" "trigger" {
  input = "go"
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.%[1]s.this]
    }
  }
}
`, typ, body)
}

func TestActions(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	f.mu.Lock()
	push := f.newPush(map[string]string{"payload": "leaked"}, nil, "owner")
	request := "req9001"
	open := "Send the key"
	q := &fakeRequest{owner: "owner"}
	q.URLToken, q.State, q.Request = request, "open", &open
	f.requests[request] = q
	f.mu.Unlock()
	for _, c := range []struct{ typ, body, want string }{
		{"pwpush_push_expire", fmt.Sprintf("url_token = %q", push.URLToken), "DELETE /api/v2/pushes/" + push.URLToken},
		{"pwpush_request_respond", fmt.Sprintf("url_token = %q\nresponse = \"sk_live_1\"", request), "PATCH /api/v2/requests/" + request + "/respond"},
		{"pwpush_request_close", fmt.Sprintf("url_token = %q", request), "DELETE /api/v2/requests/" + request},
		{"pwpush_push_expire", `url_token = "missing"`, "DELETE /api/v2/pushes/missing"},
	} {
		resource.UnitTest(t, resource.TestCase{
			TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0), skipOnOpenTofu{"actions"}},
			ProtoV5ProviderFactories: testProtoV5Factories,
			Steps: []resource.TestStep{{
				Config: fakeProviderConfig(f) + actionConfig(c.typ, c.body),
				Check: func(*terraform.State) error {
					if !f.called(c.want) {
						return fmt.Errorf("%s not sent", c.want)
					}
					return nil
				},
			}},
		})
	}
	if !f.called("GET /api/v2/version") {
		t.Error("the request actions did not check the edition")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pushes[push.URLToken].Deleted {
		t.Error("pwpush_push_expire did not expire the push")
	}
	if q.State != "closed" {
		t.Errorf("pwpush_request_close did not close the request: %+v", q.apiRequest)
	}
}

// --- identity and list resources ---------------------------------------------------

var anyToken = knownvalue.StringRegexp(regexp.MustCompile(`^(tok|req)\d+$`))

func TestResourceIdentity(t *testing.T) {
	t.Parallel()
	for typ, body := range map[string]string{
		"pwpush_push":    `payload = "x"`,
		"pwpush_request": `request = "x"`,
	} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			f := newFakePWPush(t)
			f.setPro(true)
			addr := typ + ".r"
			config := fakeProviderConfig(f) + fmt.Sprintf("resource %q \"r\" {\n%s\n}\n", typ, body)
			resource.UnitTest(t, resource.TestCase{
				ProtoV5ProviderFactories: testProtoV5Factories,
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0), skipOnOpenTofu{"resource identity"}},
				Steps: []resource.TestStep{
					{
						Config: config,
						ConfigStateChecks: []statecheck.StateCheck{
							statecheck.ExpectIdentity(addr, map[string]knownvalue.Check{"id": anyToken}),
							statecheck.ExpectIdentityValueMatchesState(addr, tfjsonpath.New("id")),
						},
					},
					{
						Config: config, ResourceName: addr, ImportState: true,
						ImportStateKind:         resource.ImportBlockWithResourceIdentity,
						ImportStateVerifyIgnore: []string{"payload", "request"},
						ExpectNonEmptyPlan:      true,
					},
				},
			})
		})
	}
}

func TestListResources(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	f.setPro(true)
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testProtoV5Factories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0), skipOnOpenTofu{"list resources"}},
		Steps: []resource.TestStep{
			{Config: fakeProviderConfig(f) + `
resource "pwpush_push" "p" {
  payload = "x"
  name    = "db"
}
resource "pwpush_request" "r" {
  request = "x"
  name    = "key"
}
`},
			{
				Query: true,
				Config: `
list "pwpush_push" "all" {
  provider         = pwpush
  include_resource = true
}
list "pwpush_request" "all" {
  provider         = pwpush
  include_resource = true
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength("pwpush_push.all", 1),
					querycheck.ExpectLength("pwpush_request.all", 1),
					querycheck.ExpectResourceDisplayName("pwpush_push.all", queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^db `))), knownvalue.StringRegexp(regexp.MustCompile(`^db \(tok\d+\)$`))),
					querycheck.ExpectIdentity("pwpush_request.all", map[string]knownvalue.Check{"id": anyToken}),
				},
			},
		},
	})
}
