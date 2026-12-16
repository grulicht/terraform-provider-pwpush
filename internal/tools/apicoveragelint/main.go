// Command apicoveragelint reports the operations of the Password Pusher server API that
// the provider does not cover.
//
// An operation (METHOD /path of the OpenAPI specification) is covered when
// the unit tests sent it (the calls file TestMain writes with
// PWPUSH_API_COVERAGE_OUT), or when ignore.txt lists it with the reason the
// provider leaves it out. Several specifications can be given (one per
// supported Password Pusher version); an operation of any of them counts.
//
// It also reports ignore.txt entries that no specification has any more (a
// stale reason) and calls that match no operation (a path the provider gets
// wrong).
//
// Exit codes: 0 everything covered, 1 uncovered operations or stale entries,
// 2 invalid input.
//
// Usage:
//
//	apicoveragelint -calls calls.txt [-ignore ignore.txt] spec.yaml...
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var methods = map[string]bool{"get": true, "post": true, "put": true, "delete": true, "patch": true}

type operation struct {
	method, path string
	re           *regexp.Regexp
	versions     []string
}

func (o *operation) key() string { return o.method + " " + o.path }

func main() {
	callsFile := flag.String("calls", "", "file of the calls the unit tests sent (PWPUSH_API_COVERAGE_OUT)")
	ignoreFile := flag.String("ignore", filepath.Join("internal", "tools", "apicoveragelint", "ignore.txt"), "operations left out on purpose")
	flag.Parse()
	if *callsFile == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: apicoveragelint -calls calls.txt [-ignore ignore.txt] spec.yaml...")
		os.Exit(2)
	}

	ops, err := loadSpecs(flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "apicoveragelint:", err)
		os.Exit(2)
	}
	calls, err := readLines(*callsFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "apicoveragelint:", err)
		os.Exit(2)
	}
	ignore, err := readIgnore(*ignoreFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "apicoveragelint:", err)
		os.Exit(2)
	}

	uncovered, stale, unknown := check(ops, calls, ignore)
	covered := len(ops) - len(uncovered)
	fmt.Printf("apicoveragelint: %d of %d operations covered (%d by the provider, %d left out on purpose)\n",
		covered, len(ops), covered-countIgnored(ops, ignore, calls), countIgnored(ops, ignore, calls))
	for _, u := range uncovered {
		fmt.Println("uncovered:", u)
	}
	for _, s := range stale {
		fmt.Println("stale ignore entry (in no specification):", s)
	}
	for _, u := range unknown {
		fmt.Println("call matching no operation:", u)
	}
	if len(uncovered) > 0 || len(stale) > 0 || len(unknown) > 0 {
		os.Exit(1)
	}
}

// loadSpecs reads the operations of the specifications, merged by key; the
// file name (e.g. spec-v5.0.0.yaml) names the version.
func loadSpecs(files []string) ([]*operation, error) {
	byKey := map[string]*operation{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var spec struct {
			Paths map[string]map[string]any `yaml:"paths"`
		}
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		version := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		for p, item := range spec.Paths {
			for m := range item {
				if !methods[m] {
					continue
				}
				op := &operation{method: strings.ToUpper(m), path: p}
				if have, ok := byKey[op.key()]; ok {
					have.versions = append(have.versions, version)
					continue
				}
				op.re = regexp.MustCompile("^" + regexp.MustCompile(`\\\{[^}]+\\\}`).ReplaceAllString(regexp.QuoteMeta(p), `[^/]+`) + "$")
				op.versions = []string{version}
				byKey[op.key()] = op
			}
		}
	}
	ops := make([]*operation, 0, len(byKey))
	for _, op := range byKey {
		ops = append(ops, op)
	}
	// Literal paths before templated ones, so /agents/group does not count as
	// /agents/{agent_id}/....
	sort.Slice(ops, func(i, j int) bool {
		ti, tj := strings.Count(ops[i].path, "{"), strings.Count(ops[j].path, "{")
		if ti != tj {
			return ti < tj
		}
		return ops[i].key() < ops[j].key()
	})
	return ops, nil
}

func check(ops []*operation, calls []string, ignore map[string]string) (uncovered, stale, unknown []string) {
	hit := map[string]bool{}
	for _, c := range calls {
		method, path, ok := strings.Cut(c, " ")
		if !ok {
			continue
		}
		matched := false
		for _, op := range ops {
			if op.method == method && op.re.MatchString(path) {
				hit[op.key()] = true
				matched = true
				break
			}
		}
		if !matched {
			unknown = append(unknown, c)
		}
	}
	inSpec := map[string]bool{}
	for _, op := range ops {
		inSpec[op.key()] = true
		if !hit[op.key()] && ignore[op.key()] == "" {
			uncovered = append(uncovered, fmt.Sprintf("%s (%s)", op.key(), strings.Join(op.versions, ", ")))
		}
	}
	for k := range ignore {
		if !inSpec[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(uncovered)
	sort.Strings(stale)
	sort.Strings(unknown)
	return uncovered, stale, unknown
}

func countIgnored(ops []*operation, ignore map[string]string, calls []string) int {
	n := 0
	for _, op := range ops {
		if ignore[op.key()] != "" {
			n++
		}
	}
	_ = calls
	return n
}

func readLines(file string) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			out = append(out, line)
		}
	}
	return out, sc.Err()
}

// readIgnore reads "METHOD /path  # reason" lines; the reason is required.
func readIgnore(file string) (map[string]string, error) {
	lines, err := readLines(file)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	out := map[string]string{}
	for _, l := range lines {
		if strings.HasPrefix(l, "#") {
			continue
		}
		op, reason, _ := strings.Cut(l, "#")
		op, reason = strings.Join(strings.Fields(op), " "), strings.TrimSpace(reason)
		if reason == "" {
			return nil, fmt.Errorf("%s: %q has no reason (METHOD /path  # reason)", file, op)
		}
		out[op] = reason
	}
	return out, nil
}
