package internal

import (
	"os"
	"os/exec"
	"strings"
	"sync"
)

// The tests run with Terraform or OpenTofu: TF_ACC_TERRAFORM_PATH selects the
// CLI. PWPUSH_ACC_OPENTOFU=1 forces OpenTofu.

var cliIsOpenTofu = sync.OnceValue(func() bool {
	if os.Getenv("PWPUSH_ACC_OPENTOFU") == "1" {
		return true
	}
	path := os.Getenv("TF_ACC_TERRAFORM_PATH")
	if path == "" {
		if os.Getenv("TF_ACC_TERRAFORM_VERSION") != "" {
			return false // terraform-plugin-testing installs Terraform
		}
		var err error
		if path, err = exec.LookPath("terraform"); err != nil {
			return false
		}
	}
	cmd := exec.Command(path, "version")
	cmd.Env = append(os.Environ(), "CHECKPOINT_DISABLE=1")
	out, err := cmd.Output()
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "OpenTofu")
})

// terraform-plugin-testing registers the provider as
// registry.terraform.io/{-,hashicorp}/pwpush. OpenTofu rejects the legacy "-"
// namespace on that host (every test would fail before it starts) and
// resolves the unqualified "pwpush" of steps that do not reattach the provider
// (import steps, destroy after them) on registry.opentofu.org.
func init() {
	if !cliIsOpenTofu() {
		return
	}
	if os.Getenv("TF_ACC_PROVIDER_NAMESPACE") == "" {
		_ = os.Setenv("TF_ACC_PROVIDER_NAMESPACE", "hashicorp")
	}
	if os.Getenv("TF_ACC_PROVIDER_HOST") == "" {
		_ = os.Setenv("TF_ACC_PROVIDER_HOST", "registry.opentofu.org")
	}
}
