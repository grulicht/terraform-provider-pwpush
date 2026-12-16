package internal

import (
	"os"
	"path/filepath"
	"testing"
)

// The *_UpgradeFromV012 tests apply a configuration with v0.1.2 (SDKv2, API
// v1) from the registry and plan it with this build: the plan has to be
// empty, so upgrading replaces no push. They need network access to the
// registry (or the mirror of scripts/tf-test-mirror.sh).

func TestPushResource_UpgradeFromV012(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	upgradeTest(t, f, `resource "pwpush_push" "p" { payload = "s3cr3t" }`)
}

func TestPushResource_UpgradeFromV012_AllArguments(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	upgradeTest(t, f, `
resource "pwpush_push" "p" {
  payload             = "s3cr3t"
  kind                = "text"
  name                = "db"
  note                = "for the DBA"
  passphrase          = "open sesame"
  expire_after_days   = 3
  expire_after_views  = 4
  deletable_by_viewer = false
  retrieval_step      = true
}
`)
}

func TestPushResource_UpgradeFromV012_Files(t *testing.T) {
	t.Parallel()
	f := newFakePWPush(t)
	file := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(file, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	upgradeTest(t, f, `
resource "pwpush_push" "p" {
  payload = "see the file"
  files   = ["`+filepath.ToSlash(file)+`"]
}
`)
}
