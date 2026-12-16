package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/grulicht/terraform-provider-pwpush/internal"
)

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "good.md"), []byte("# good\n\n## Import\n\n```\nterraform import ...\n```\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.md"), []byte("# bad\n\nNo heading here about importing.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := check(dir, map[string]bool{"pwpush_good": true, "pwpush_bad": true, "pwpush_gone": true})
	want := []string{
		"pwpush_bad (" + filepath.Join(dir, "bad.md") + "): no Import section",
		"pwpush_gone (" + filepath.Join(dir, "gone.md") + "): docs file missing",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("check() =\n%q\nwant\n%q", got, want)
	}
}

// TestImportableResourceTypes checks resources implementing
// resource.ResourceWithImportState are seen, and others are not.
func TestImportableResourceTypes(t *testing.T) {
	importable := internal.ImportableResourceTypes(context.Background())
	if !importable["pwpush_push"] {
		t.Error("pwpush_push (ResourceWithImportState) is not importable")
	}
	if importable["pwpush_nonexistent"] {
		t.Error("an unknown type is reported importable")
	}
}
