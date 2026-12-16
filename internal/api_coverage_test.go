package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// The unit tests record every request the provider sends to MockServer. With
// PWPUSH_API_COVERAGE_OUT set, TestMain writes them ("METHOD /path", one per
// line) for internal/tools/apicoveragelint, which compares them with the
// Password Pusher API specification.

var apiCalls sync.Map

func recordAPICall(method, path string) {
	apiCalls.Store(method+" "+path, true)
}

func TestMain(m *testing.M) {
	code := m.Run()
	if out := os.Getenv("PWPUSH_API_COVERAGE_OUT"); out != "" {
		var lines []string
		apiCalls.Range(func(k, _ any) bool {
			lines = append(lines, k.(string))
			return true
		})
		sort.Strings(lines)
		if err := os.WriteFile(filepath.Clean(out), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil { //nolint:gosec // a path the developer sets for the test run
			fmt.Fprintln(os.Stderr, "writing the API calls:", err)
			code = 1
		}
	}
	os.Exit(code)
}
