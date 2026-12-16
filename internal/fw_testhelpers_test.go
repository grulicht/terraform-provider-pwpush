package internal

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func init() {
	// Retries back off for milliseconds in unit tests; acceptance tests keep
	// the real delays.
	if os.Getenv("TF_ACC") != "" {
		return
	}
	retryBaseDelay = 10 * time.Millisecond
	rateLimitMinDelay = 20 * time.Millisecond
}

// testProtoV5Factories runs the provider as Terraform sees it.
var testProtoV5Factories = map[string]func() (tfprotov5.ProviderServer, error){
	"pwpush": func() (tfprotov5.ProviderServer, error) {
		return NewProviderServer(context.Background())
	},
}

// fakeProviderConfig is a provider block pointing at a fake with its token.
func fakeProviderConfig(f *fakePWPush) string {
	return fmt.Sprintf(`
provider "pwpush" {
  endpoint    = %q
  token       = %q
  max_retries = 0
}
`, f.URL, fakeToken)
}

// fakeProviderConfigAnonymous has no token.
func fakeProviderConfigAnonymous(f *fakePWPush) string {
	return fmt.Sprintf(`
provider "pwpush" {
  endpoint    = %q
  max_retries = 0
}
`, f.URL)
}

// fakeProviderConfigV012 is the provider block v0.1.2 accepts.
func fakeProviderConfigV012(f *fakePWPush) string {
	return fmt.Sprintf(`
provider "pwpush" {
  endpoint = %q
  email    = "owner@example.com"
  token    = %q
}
`, f.URL, fakeToken)
}

func unitSteps(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	for i := range steps {
		if steps[i].ProtoV5ProviderFactories == nil && steps[i].ExternalProviders == nil {
			steps[i].ProtoV5ProviderFactories = testProtoV5Factories
		}
	}
	resource.Test(t, resource.TestCase{IsUnitTest: true, Steps: steps})
}

func emptyPlan() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
}

// previousRelease is the last release served by SDKv2 (API v1).
var previousRelease = map[string]resource.ExternalProvider{
	"pwpush": {Source: "grulicht/pwpush", VersionConstraint: "0.1.2"},
}

// upgradeTest applies config with v0.1.2 and plans it with this build, which
// must plan nothing: the migration must neither change the state nor replace
// the pushes of existing users. Only the refreshed plan is checked: payload
// and passphrase became sensitive, which a plan with -refresh=false shows
// once as an in-place update that changes nothing.
func upgradeTest(t *testing.T, f *fakePWPush, config string) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		Steps: []resource.TestStep{
			{ExternalProviders: previousRelease, Config: fakeProviderConfigV012(f) + config},
			{
				ProtoV5ProviderFactories: testProtoV5Factories,
				Config:                   fakeProviderConfigV012(f) + config,
				ConfigPlanChecks:         emptyPlan(),
			},
		},
	})
}

// accPreCheck skips an acceptance test without an instance (PWPUSH_ENDPOINT
// and PWPUSH_TOKEN).
func accPreCheck(t *testing.T) {
	t.Helper()
	for _, v := range []string{"PWPUSH_ENDPOINT", "PWPUSH_TOKEN"} {
		if os.Getenv(v) == "" {
			t.Skip(v + " must be set for acceptance tests")
		}
	}
}

// accProvider is the provider block of the acceptance tests: everything
// comes from the PWPUSH_* variables.
const accProvider = `provider "pwpush" {}
`
