package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/SuperMarioYL/omitledger/internal/ledger"
)

// repoRoot is the repo root relative to this package's directory (tests run
// from cmd/omitledger), both locally and on a CI checkout.
const repoRoot = "../.."

// TestVersionLockstep pins every version surface together: the CLI const,
// the VERSION file, web/site.json meta.content_version, both README hero tag
// lines, and the CHANGELOG sections. Bump them in lockstep or this test fails.
func TestVersionLockstep(t *testing.T) {
	versionFile, err := os.ReadFile(repoRoot + "/VERSION")
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	if got := strings.TrimSpace(string(versionFile)); got != version {
		t.Fatalf("VERSION file = %q, CLI const version = %q — bump in lockstep", got, version)
	}

	siteRaw, err := os.ReadFile(repoRoot + "/web/site.json")
	if err != nil {
		t.Fatalf("read web/site.json: %v", err)
	}
	var site struct {
		Meta struct {
			ContentVersion string `json:"content_version"`
		} `json:"meta"`
		Footer struct {
			Tag string `json:"tag"`
		} `json:"footer"`
	}
	if err := json.Unmarshal(siteRaw, &site); err != nil {
		t.Fatalf("parse web/site.json: %v", err)
	}
	if site.Meta.ContentVersion != version {
		t.Fatalf("web/site.json meta.content_version = %q, want %q", site.Meta.ContentVersion, version)
	}
	// The footer tag is a second spelling of the version on the same surface.
	if !strings.HasPrefix(site.Footer.Tag, version+" ") {
		t.Fatalf("web/site.json footer tag = %q, want it to start with %q", site.Footer.Tag, version+" ")
	}

	// The recorded demo output names the version it was produced against.
	demoRaw, err := os.ReadFile(repoRoot + "/docs/demo-results.json")
	if err != nil {
		t.Fatalf("read docs/demo-results.json: %v", err)
	}
	var demo struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(demoRaw, &demo); err != nil {
		t.Fatalf("parse docs/demo-results.json: %v", err)
	}
	if demo.Version != version {
		t.Fatalf("docs/demo-results.json version = %q, want %q", demo.Version, version)
	}

	// Both README hero tag lines carry the version too.
	for _, readme := range []string{"README.md", "README.en.md"} {
		raw, err := os.ReadFile(repoRoot + "/" + readme)
		if err != nil {
			t.Fatalf("read %s: %v", readme, err)
		}
		if want := "`v" + version + "` · `Go 1.24+`"; !strings.Contains(string(raw), want) {
			t.Fatalf("%s hero line is missing %q — bump every version surface in lockstep", readme, want)
		}
		// Demo/install captions must not keep a stale release or the old
		// clone-relative skill install path.
		if strings.Contains(string(raw), "0.4.0") {
			t.Fatalf("%s still mentions the previous version 0.4.0", readme)
		}
		if strings.Contains(string(raw), "cp skills/omit-ledger") {
			t.Fatalf("%s still prints the source-relative skill install command", readme)
		}
	}

	// The site and recorded demo are versioned and caption-clean too.
	for _, name := range []string{"web/site.json", "docs/demo-results.json"} {
		raw, err := os.ReadFile(repoRoot + "/" + name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(raw), "0.4.0") {
			t.Fatalf("%s still mentions the previous version 0.4.0", name)
		}
		if strings.Contains(string(raw), "cp skills/omit-ledger") {
			t.Fatalf("%s still contains the source-relative skill install command", name)
		}
	}

	changelog, err := os.ReadFile(repoRoot + "/CHANGELOG.md")
	if err != nil {
		t.Fatalf("read CHANGELOG.md: %v", err)
	}
	for _, want := range []string{"## [0.1.0]", "## [0.2.0]", "## [" + version + "]"} {
		if !strings.Contains(string(changelog), want) {
			t.Fatalf("CHANGELOG.md is missing the %q section", want)
		}
	}
}

// TestVersionFlag exercises the real surface: `omitledger --version` must
// print the version and exit 0 (cobra wires the flag from rootCmd.Version
// at Execute time).
func TestVersionFlag(t *testing.T) {
	rootCmd.SetArgs([]string{"--version"})
	defer rootCmd.SetArgs(nil)
	out := captureStdout(t, func() {
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("execute --version: %v", err)
		}
	})
	if want := "omitledger version " + version; !strings.Contains(out, want) {
		t.Fatalf("--version output = %q, want %q", out, want)
	}
}

// TestRecordedDemoSharedAcrossSurfaces keeps the recorded run, the website
// demo panel and both READMEs on the same command/output facts.
func TestRecordedDemoSharedAcrossSurfaces(t *testing.T) {
	type step struct {
		Command string `json:"command"`
		Output  string `json:"output"`
	}
	var record struct {
		Version string `json:"version"`
		Steps   []step `json:"steps"`
	}
	raw, err := os.ReadFile(repoRoot + "/docs/demo-results.json")
	if err != nil {
		t.Fatalf("read docs/demo-results.json: %v", err)
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatalf("parse docs/demo-results.json: %v", err)
	}
	if len(record.Steps) == 0 {
		t.Fatal("docs/demo-results.json has no recorded steps")
	}

	var site struct {
		Demo struct {
			Steps []step `json:"steps"`
		} `json:"demo"`
	}
	raw, err = os.ReadFile(repoRoot + "/web/site.json")
	if err != nil {
		t.Fatalf("read web/site.json: %v", err)
	}
	if err := json.Unmarshal(raw, &site); err != nil {
		t.Fatalf("parse web/site.json: %v", err)
	}
	if len(site.Demo.Steps) != len(record.Steps) {
		t.Fatalf("web/site.json has %d demo step(s), recorded run has %d", len(site.Demo.Steps), len(record.Steps))
	}
	for i, got := range site.Demo.Steps {
		want := record.Steps[i]
		if got.Command != want.Command {
			t.Fatalf("site demo step %d command = %q, want %q", i, got.Command, want.Command)
		}
		if got.Output != want.Output {
			t.Fatalf("site demo step %d output differs from docs/demo-results.json", i)
		}
	}

	for _, readme := range []string{"README.md", "README.en.md"} {
		raw, err := os.ReadFile(repoRoot + "/" + readme)
		if err != nil {
			t.Fatalf("read %s: %v", readme, err)
		}
		for i, st := range record.Steps {
			if !strings.Contains(string(raw), st.Command) {
				t.Fatalf("%s is missing recorded demo command %q", readme, st.Command)
			}
			if !strings.Contains(string(raw), strings.TrimSpace(st.Output)) {
				t.Fatalf("%s is missing the recorded output of demo step %d", readme, i)
			}
		}
	}
}

// TestReleasePackagingConfigured pins the polished-tier release surface: CI
// tests, a tag-triggered GoReleaser workflow and the artifact configuration.
func TestReleasePackagingConfigured(t *testing.T) {
	checks := []struct {
		path  string
		wants []string
	}{
		{
			path:  ".github/workflows/ci.yml",
			wants: []string{"go vet ./...", "go test ./... -race"},
		},
		{
			path:  ".github/workflows/release.yml",
			wants: []string{"tags:", "v*.*.*", "goreleaser/goreleaser-action", "GITHUB_TOKEN"},
		},
		{
			path: ".goreleaser.yaml",
			wants: []string{
				"version: 2", "main: ./cmd/omitledger",
				"linux", "darwin", "windows", "amd64", "arm64",
				"tar.gz", "checksums.txt",
			},
		},
	}
	for _, c := range checks {
		raw, err := os.ReadFile(repoRoot + "/" + c.path)
		if err != nil {
			t.Fatalf("read %s: %v", c.path, err)
		}
		for _, want := range c.wants {
			if !strings.Contains(string(raw), want) {
				t.Fatalf("%s is missing %q", c.path, want)
			}
		}
	}
}

// captureStderr runs fn with os.Stderr redirected to a pipe and returns what
// it printed (the mirror of captureStdout; run() is the CLI's single error
// print point, so its stderr output is the contract under test).
func captureStderr(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = w
	runErr := fn()
	w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("copy stderr: %v", err)
	}
	return buf.String(), runErr
}

// m10: the root command runs with SilenceErrors, so before the fix an unknown
// command exited 1 with ZERO output. Every cobra-raised error must surface in
// the documented `omitledger: ` stderr shape.
func TestUnknownCommandPrintsError(t *testing.T) {
	stderr, err := captureStderr(t, func() error { return run([]string{"lst"}) })
	if err == nil {
		t.Fatal("unknown command must return an error")
	}
	if !strings.Contains(stderr, "omitledger:") || !strings.Contains(stderr, "lst") {
		t.Fatalf("unknown command stderr = %q, want the omitledger-prefixed error naming the command", stderr)
	}
}

func TestUnknownFlagPrintsError(t *testing.T) {
	stderr, err := captureStderr(t, func() error { return run([]string{"list", "--stat"}) })
	if err == nil {
		t.Fatal("unknown flag must return an error")
	}
	if !strings.Contains(stderr, "omitledger:") || !strings.Contains(stderr, "--stat") {
		t.Fatalf("unknown flag stderr = %q, want the omitledger-prefixed error naming the flag", stderr)
	}
}

// RunE errors travel through the same single print point — exactly once, not
// once per layer.
func TestRunEErrorPrintsOnce(t *testing.T) {
	seedStore(t, ledger.Omission{Item: "only record", Reason: "r"})
	stderr, err := captureStderr(t, func() error { return run([]string{"reopen", "12345"}) })
	if err == nil {
		t.Fatal("out-of-range reopen must return an error")
	}
	if n := strings.Count(stderr, "omitledger:"); n != 1 {
		t.Fatalf("stderr printed the omitledger prefix %d times, want exactly once:\n%s", n, stderr)
	}
	if !strings.Contains(stderr, "out of range") {
		t.Fatalf("stderr = %q, want the out-of-range cause", stderr)
	}
}
