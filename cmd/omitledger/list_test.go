package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SuperMarioYL/omitledger/internal/ledger"
)

func TestTruncIsRuneSafe(t *testing.T) {
	// 60 CJK runes = 180 bytes: the byte-based truncation splits a rune.
	cjk := strings.Repeat("测", 60)
	got := trunc(cjk, 48)
	if !utf8.ValidString(got) {
		t.Fatalf("trunc produced invalid UTF-8: %q", got)
	}
	if want := strings.Repeat("测", 47) + "…"; got != want {
		t.Fatalf("trunc CJK = %q, want %q", got, want)
	}
}

func TestTruncShortStringsPassThrough(t *testing.T) {
	for _, s := range []string{"", "short", strings.Repeat("测", 10), "  padded  "} {
		if got := trunc(s, 48); got != strings.TrimSpace(s) {
			t.Fatalf("trunc(%q) = %q, want passthrough %q", s, got, strings.TrimSpace(s))
		}
	}
}

func TestWriteOmissionTableValidUTF8(t *testing.T) {
	all := []ledger.Omission{
		{
			ID:       "000T13NAHVHCJ3N4PW8EBRXFDV",
			Status:   ledger.StatusOpen,
			Item:     strings.Repeat("跳过", 40),
			Reason:   strings.Repeat("理由", 40),
			Category: ledger.CategoryTest,
			File:     "parser.go",
		},
	}
	rows, err := omissionRows(all, "")
	if err != nil {
		t.Fatalf("omissionRows: %v", err)
	}
	var buf bytes.Buffer
	writeOmissionTable(&buf, rows)
	if !utf8.ValidString(buf.String()) {
		t.Fatalf("table output is not valid UTF-8:\n%q", buf.String())
	}
}

func TestListFilteredRowsKeepAbsoluteNumbers(t *testing.T) {
	// Three omissions, the first one already reopened. The open-filtered
	// view must number its rows 2 and 3 (absolute ledger positions), NOT
	// renumber from 1 — `reopen 1` resolves against the full ledger, so a
	// renumbered view would send it to the wrong record.
	all := []ledger.Omission{
		{ID: "id1", Status: ledger.StatusReopened, Item: "alpha", Reason: "r1"},
		{ID: "id2", Status: ledger.StatusOpen, Item: "beta", Reason: "r2"},
		{ID: "id3", Status: ledger.StatusOpen, Item: "gamma", Reason: "r3"},
	}
	rows, err := omissionRows(all, ledger.StatusOpen)
	if err != nil {
		t.Fatalf("omissionRows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("open filter returned %d rows, want 2", len(rows))
	}
	for i, want := range []int{2, 3} {
		if rows[i].num != want {
			t.Fatalf("row %d numbered %d, want absolute position %d", i, rows[i].num, want)
		}
		if rows[i].o.ID != all[want-1].ID {
			t.Fatalf("row %d is %s, want %s", i, rows[i].o.ID, all[want-1].ID)
		}
	}
	// The unfiltered view keeps 1-based positions of the full ledger.
	allRows, err := omissionRows(all, "")
	if err != nil {
		t.Fatalf("omissionRows all: %v", err)
	}
	for i, r := range allRows {
		if r.num != i+1 {
			t.Fatalf("unfiltered row %d numbered %d", i, r.num)
		}
	}
}

func TestOmissionRowsUnknownStatusErrors(t *testing.T) {
	all := []ledger.Omission{{ID: "id1", Status: ledger.StatusOpen, Item: "a", Reason: "r"}}
	// A typo or wrong casing must be an error, never an empty ledger.
	for _, bad := range []string{"bogus", "Open", "CLOSED", "reopened "} {
		if _, err := omissionRows(all, bad); err == nil {
			t.Fatalf("status %q: expected error, got rows", bad)
		}
	}
}

// m5: the command path must reject an unknown --status instead of printing a
// false "no <status> omissions recorded" and exiting 0.
func TestListUnknownStatusExits(t *testing.T) {
	seedStore(t, ledger.Omission{Item: "alpha", Reason: "r1"})
	listStatus = ""
	t.Cleanup(func() { listStatus = "" })

	stderr, err := captureStderr(t, func() error {
		return run([]string{"list", "--status", "bogus"})
	})
	if err == nil {
		t.Fatal("list --status bogus must return an error")
	}
	if !strings.HasPrefix(stderr, "omitledger:") || !strings.Contains(stderr, "bogus") {
		t.Fatalf("stderr = %q, want the omitledger-prefixed error naming the unknown status", stderr)
	}
	if strings.Contains(stderr, "no bogus omissions recorded") {
		t.Fatalf("stderr = %q, want an error, not an empty-ledger message", stderr)
	}
}

// m1: the milestone happy path through the real command surface — init
// installs the embedded skill, the agent records two deliberate omissions,
// list shows both reasons, reopen 1 marks the first re-requested and appends
// the re-injection event, and the open view keeps absolute row numbers.
func TestM1RecordAndListHappyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OMITLEDGER_SESSION", "m1-test")
	storePath := filepath.Join(t.TempDir(), "ledger.db")
	storeFlag = storePath
	t.Cleanup(func() {
		storeFlag = ""
		listStatus = ""
		reopenNote = ""
		addItem, addReason, addFile, addCategory = "", "", "", ""
	})

	var err error
	out := captureStdout(t, func() { err = run([]string{"init"}) })
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if !strings.Contains(out, "omitledger ledger ready: "+storePath) {
		t.Fatalf("init output = %q, want the ledger-ready line naming %s", out, storePath)
	}
	if !strings.Contains(out, "0 omission(s) recorded, 0 open") {
		t.Fatalf("init output = %q, want the count line", out)
	}
	skillDest := filepath.Join(home, ".claude", "skills", "omit-ledger", "SKILL.md")
	installed, err := os.ReadFile(skillDest)
	if err != nil {
		t.Fatalf("init did not install the skill at %s: %v", skillDest, err)
	}
	source, err := os.ReadFile(filepath.Join(repoRoot, "skills", "omit-ledger", "SKILL.md"))
	if err != nil {
		t.Fatalf("read source skill: %v", err)
	}
	if !bytes.Equal(installed, source) {
		t.Fatal("installed skill bytes differ from skills/omit-ledger/SKILL.md")
	}

	for _, args := range [][]string{
		{"add", "--item", "parser unit test", "--reason", "trivial getter, low risk", "--file", "parser.go", "--category", "test"},
		{"add", "--item", "retry-path error log", "--reason", "rare branch, deferred to follow-up", "--file", "retry.go", "--category", "log"},
	} {
		var addErr error
		captureStdout(t, func() { addErr = run(args) })
		if addErr != nil {
			t.Fatalf("%v: %v", args, addErr)
		}
	}

	out = captureStdout(t, func() { err = run([]string{"list"}) })
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, want := range []string{
		"parser unit test", "trivial getter, low risk",
		"retry-path error log", "rare branch, deferred to follow-up",
		"2 omission(s)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("list output missing %q:\n%s", want, out)
		}
	}

	out = captureStdout(t, func() {
		err = run([]string{"reopen", "1", "--note", "needs the test"})
	})
	if err != nil {
		t.Fatalf("reopen 1: %v", err)
	}
	if !strings.Contains(out, "reopened") || !strings.Contains(out, "parser unit test") {
		t.Fatalf("reopen output = %q", out)
	}
	logPath, err := ledger.ReopenLogPath(storePath)
	if err != nil {
		t.Fatalf("reopen log path: %v", err)
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("reopen log not written at %s: %v", logPath, err)
	}
	var event ledger.Omission
	if err := json.Unmarshal(bytes.TrimSpace(logBytes), &event); err != nil {
		t.Fatalf("reopen log line is not JSON: %v\n%s", err, logBytes)
	}
	if event.Item != "parser unit test" || event.ReopenNote != "needs the test" || event.Status != ledger.StatusReopened {
		t.Fatalf("reopen event = %+v", event)
	}

	out = captureStdout(t, func() { err = run([]string{"list", "--status", "open"}) })
	if err != nil {
		t.Fatalf("list --status open: %v", err)
	}
	if strings.Contains(out, "parser unit test") {
		t.Fatalf("open view still shows the reopened record:\n%s", out)
	}
	var openRow string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "retry-path error log") {
			openRow = line
		}
	}
	if openRow == "" {
		t.Fatalf("open view missing the remaining record:\n%s", out)
	}
	if !strings.HasPrefix(strings.TrimSpace(openRow), "2 ") {
		t.Fatalf("open view row = %q, want absolute ledger position 2", openRow)
	}
	if !strings.Contains(out, "1 omission(s)") {
		t.Fatalf("open view count missing:\n%s", out)
	}
}

// m1: the installed skill snippet documents the record/list/reopen loop and
// resolves the re-injection log through `omitledger reopen-log`.
func TestAgentSkillDocumentsM1Commands(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "skills", "omit-ledger", "SKILL.md"))
	if err != nil {
		t.Fatalf("read skill: %v", err)
	}
	skill := string(raw)
	for _, want := range []string{"omitledger add", "omitledger list", "omitledger reopen", "omitledger reopen-log"} {
		if !strings.Contains(skill, want) {
			t.Fatalf("skills/omit-ledger/SKILL.md is missing %q", want)
		}
	}
}
