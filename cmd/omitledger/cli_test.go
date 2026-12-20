package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperMarioYL/omitledger/internal/ledger"
)

// captureStdout runs fn with os.Stdout redirected to a pipe and returns what
// it printed.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("copy stdout: %v", err)
	}
	return buf.String()
}

// seedStore points the CLI at a fresh temp ledger and returns the store path.
func seedStore(t *testing.T, records ...ledger.Omission) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.db")
	st, err := ledger.Open(path)
	if err != nil {
		t.Fatalf("open seed store: %v", err)
	}
	defer st.Close()
	for _, o := range records {
		if _, err := st.Add(o); err != nil {
			t.Fatalf("seed add %q: %v", o.Item, err)
		}
	}
	storeFlag = path
	t.Cleanup(func() { storeFlag = "" })
	return path
}

func TestExportJSONDecodesIntoOmissions(t *testing.T) {
	seedStore(t,
		ledger.Omission{Item: "parser unit test", Reason: "trivial", File: "parser.go", Category: "test", SessionID: "s1"},
		ledger.Omission{Item: "beta doc", Reason: "r2", SessionID: "s2"},
	)
	exportStatus, exportSession = "", ""
	out := captureStdout(t, func() {
		if err := exportCmd.RunE(exportCmd, []string{"json"}); err != nil {
			t.Errorf("export run: %v", err)
		}
	})
	var got []ledger.Omission
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("export output is not a JSON array: %v\n%s", err, out)
	}
	if len(got) != 2 {
		t.Fatalf("exported %d records, want 2", len(got))
	}
	if got[0].Item != "parser unit test" || got[0].File != "parser.go" || got[0].SessionID != "s1" {
		t.Fatalf("record 0 = %+v", got[0])
	}
}

func TestExportJSONEmptyLedgerRendersArray(t *testing.T) {
	seedStore(t)
	exportStatus, exportSession = "", ""
	out := captureStdout(t, func() {
		if err := exportCmd.RunE(exportCmd, []string{}); err != nil {
			t.Errorf("export run: %v", err)
		}
	})
	if out == "null\n" || out == "null" {
		t.Fatalf("empty ledger exported null, want []:\n%q", out)
	}
	var got []ledger.Omission
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 0 {
		t.Fatalf("empty export = %q (err %v)", out, err)
	}
}

func TestExportJSONStatusAndSessionFilters(t *testing.T) {
	st := seedStore(t,
		ledger.Omission{Item: "a", Reason: "r", SessionID: "s1"},
		ledger.Omission{Item: "b", Reason: "r", SessionID: "s2"},
	)
	// reopen line 1 (record a) so --status open leaves only b.
	s, err := ledger.Open(st)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	id, err := s.ResolveRef("1")
	if err != nil {
		t.Fatalf("resolve line 1: %v", err)
	}
	if _, err := s.Reopen(id, ""); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	s.Close()

	exportStatus = "open"
	out := captureStdout(t, func() {
		if err := exportCmd.RunE(exportCmd, []string{"json"}); err != nil {
			t.Errorf("export run: %v", err)
		}
	})
	var got []ledger.Omission
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("status-filtered export not JSON: %v\n%s", err, out)
	}
	if len(got) != 1 || got[0].Item != "b" {
		t.Fatalf("status-filtered export = %+v", got)
	}

	exportStatus = ""
	exportSession = "s1"
	out = captureStdout(t, func() {
		if err := exportCmd.RunE(exportCmd, []string{"json"}); err != nil {
			t.Errorf("export run: %v", err)
		}
	})
	got = nil
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("session-filtered export not JSON: %v\n%s", err, out)
	}
	if len(got) != 1 || got[0].Item != "a" || got[0].Status != ledger.StatusReopened {
		t.Fatalf("session-filtered export = %+v", got)
	}
	exportSession = ""
}

func TestReportCommandSessionFilter(t *testing.T) {
	seedStore(t,
		ledger.Omission{Item: "in session", Reason: "r", Category: "test", SessionID: "s1"},
		ledger.Omission{Item: "other session", Reason: "r", Category: "doc", SessionID: "s2"},
	)
	reportSession = "s1"
	reportOut = ""
	defer func() { reportSession, reportOut = "", "" }()
	out := captureStdout(t, func() {
		if err := reportCmd.RunE(reportCmd, []string{}); err != nil {
			t.Errorf("report run: %v", err)
		}
	})
	if !bytes.Contains([]byte(out), []byte("in session")) {
		t.Fatalf("session record missing from report:\n%s", out)
	}
	if bytes.Contains([]byte(out), []byte("other session")) {
		t.Fatalf("other session leaked into --session s1 report:\n%s", out)
	}
}

func TestReopenCommandAppendsReinjectionLog(t *testing.T) {
	path := seedStore(t, ledger.Omission{Item: "parser unit test", Reason: "trivial", Category: "test"})
	reopenNote = "needs the test"
	defer func() { reopenNote = "" }()
	if err := reopenCmd.RunE(reopenCmd, []string{"1"}); err != nil {
		t.Fatalf("reopen run: %v", err)
	}
	logPath, err := ledger.ReopenLogPath(path)
	if err != nil {
		t.Fatalf("reopen log path: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("per-ledger reopen log not written next to the ledger: %v", err)
	}
	var rec ledger.Omission
	if err := json.Unmarshal(data[:len(data)-1], &rec); err != nil { // drop trailing \n
		t.Fatalf("reopen log line is not JSON: %v\n%s", err, data)
	}
	if rec.Item != "parser unit test" || rec.ReopenNote != "needs the test" || rec.Status != ledger.StatusReopened {
		t.Fatalf("reinject record = %+v", rec)
	}
}

// m4: --out is a file contract. A filtered-empty selection must still write the
// report (and must not claim the whole ledger is empty).
func TestReportOutWritesEmptySessionReport(t *testing.T) {
	seedStore(t, ledger.Omission{Item: "in s2", Reason: "r", SessionID: "s2"})
	out := filepath.Join(t.TempDir(), "report.md")
	reportSession, reportOut = "s1", out
	defer func() { reportSession, reportOut = "", "" }()
	stdout := captureStdout(t, func() {
		if err := reportCmd.RunE(reportCmd, nil); err != nil {
			t.Errorf("report run: %v", err)
		}
	})
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("report --out wrote no file: %v (stdout %q)", err, stdout)
	}
	if !strings.Contains(string(data), "0 omission(s) recorded") {
		t.Fatalf("empty-session report = %q, want a 0-record report", data)
	}
	if !strings.Contains(stdout, out) {
		t.Fatalf("stdout = %q, want it to confirm the written path", stdout)
	}
}

// m4: with no file requested, the hint must name the session instead of
// describing a non-empty ledger as empty.
func TestReportEmptyHintNamesSession(t *testing.T) {
	seedStore(t, ledger.Omission{Item: "in s2", Reason: "r", SessionID: "s2"})
	reportSession, reportOut = "s1", ""
	defer func() { reportSession, reportOut = "", "" }()
	out := captureStdout(t, func() {
		if err := reportCmd.RunE(reportCmd, nil); err != nil {
			t.Errorf("report run: %v", err)
		}
	})
	if !strings.Contains(out, "s1") {
		t.Fatalf("hint = %q, want it to name session s1", out)
	}
	if strings.Contains(out, "no omissions recorded yet") {
		t.Fatalf("hint = %q misdescribes a ledger that has records", out)
	}
}

// m3: the skill resolves the log through this command, so it must print the
// store-adjacent path — even when the store lives outside the working directory.
func TestReopenLogCommandPrintsStoreAdjacentPath(t *testing.T) {
	path := seedStore(t, ledger.Omission{Item: "parser unit test", Reason: "r"})
	out := captureStdout(t, func() {
		if err := reopenLogCmd.RunE(reopenLogCmd, nil); err != nil {
			t.Errorf("reopen-log run: %v", err)
		}
	})
	want, err := ledger.ReopenLogPath(path)
	if err != nil {
		t.Fatalf("reopen log path: %v", err)
	}
	if got := strings.TrimSpace(out); got != want {
		t.Fatalf("reopen-log printed %q, want %q", got, want)
	}
	reopenNote = ""
	if err := reopenCmd.RunE(reopenCmd, []string{"1"}); err != nil {
		t.Fatalf("reopen run: %v", err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("reopen log not written at the printed path: %v", err)
	}
}

// m15: init must install the skill embedded in the binary to $HOME so it works
// from any repo, not just the omitledger source clone.
func TestInitInstallsEmbeddedSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ledgerPath := filepath.Join(t.TempDir(), "ledger.db")
	storeFlag = ledgerPath
	defer func() { storeFlag = "" }()

	var runErr error
	out := captureStdout(t, func() { runErr = run([]string{"init"}) })
	if runErr != nil {
		t.Fatalf("init run: %v", runErr)
	}
	dest := filepath.Join(home, ".claude", "skills", "omit-ledger", "SKILL.md")
	wantBytes, err := os.ReadFile(filepath.Join(repoRoot, "skills", "omit-ledger", "SKILL.md"))
	if err != nil {
		t.Fatalf("read source skill: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("init did not install skill at %s: %v\nstdout:\n%s", dest, err, out)
	}
	if !bytes.Equal(got, wantBytes) {
		t.Fatalf("installed skill bytes differ from skills/omit-ledger/SKILL.md")
	}
	if !strings.Contains(out, "omitledger ledger ready: "+ledgerPath) {
		t.Fatalf("init output lost its ledger-ready line:\n%s", out)
	}
	if !strings.Contains(out, "0 omission(s) recorded, 0 open") {
		t.Fatalf("init output lost its count line:\n%s", out)
	}
	if !strings.Contains(out, dest) {
		t.Fatalf("init output = %q, want the resolved skill destination %q", out, dest)
	}
	if _, err := os.Stat(ledgerPath); err != nil {
		t.Fatalf("init did not create the ledger at %s: %v", ledgerPath, err)
	}

	// Re-running init is idempotent and leaves the same skill bytes.
	var rerunErr error
	out = captureStdout(t, func() { rerunErr = run([]string{"init"}) })
	if rerunErr != nil {
		t.Fatalf("second init run: %v", rerunErr)
	}
	got, err = os.ReadFile(dest)
	if err != nil {
		t.Fatalf("skill missing after second init: %v", err)
	}
	if !bytes.Equal(got, wantBytes) {
		t.Fatalf("second init changed the installed skill bytes")
	}
	if !strings.Contains(out, dest) {
		t.Fatalf("second init output = %q, want %q", out, dest)
	}
}

// m16: a store named reopen.jsonl must not become its own re-injection log; the
// per-ledger log is derived from the DB basename and stays a separate file.
func TestReopenLogCollisionAvoidedWithStoreNamedReopenJSONL(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "reopen.jsonl")
	storeFlag = storePath
	addItem, addReason, addFile, addCategory = "victim", "r", "v.go", "test"
	defer func() {
		storeFlag = ""
		addItem, addReason, addFile, addCategory = "", "", "", ""
		reopenNote = ""
	}()

	var addErr error
	captureStdout(t, func() { addErr = addCmd.RunE(addCmd, nil) })
	if addErr != nil {
		t.Fatalf("add run: %v", addErr)
	}

	var logErr error
	var logOut string
	logOut = captureStdout(t, func() { logErr = reopenLogCmd.RunE(reopenLogCmd, nil) })
	if logErr != nil {
		t.Fatalf("reopen-log run: %v", logErr)
	}
	logPath := strings.TrimSpace(logOut)
	if logPath == storePath {
		t.Fatalf("reopen-log printed the DB path itself: %q", logPath)
	}
	if want := filepath.Join(dir, "reopen.jsonl"+ledger.ReopenLogSuffix); logPath != want {
		t.Fatalf("reopen-log printed %q, want %q", logPath, want)
	}

	var reopenErr error
	captureStdout(t, func() { reopenErr = reopenCmd.RunE(reopenCmd, []string{"1"}) })
	if reopenErr != nil {
		t.Fatalf("reopen run: %v", reopenErr)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("per-ledger reopen log missing at %s: %v", logPath, err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("reopen log has %d line(s), want 1:\n%s", len(lines), data)
	}
	var event ledger.Omission
	if err := json.Unmarshal([]byte(lines[0]), &event); err != nil {
		t.Fatalf("reopen log line is not JSON: %v", err)
	}
	if event.Item != "victim" {
		t.Fatalf("reopen event item = %q, want victim", event.Item)
	}

	// The store path is still a valid SQLite ledger and received no event bytes.
	dbBytes, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read store DB: %v", err)
	}
	if bytes.Contains(dbBytes, []byte(`"item":"victim"`)) {
		t.Fatalf("reopen event JSON was appended into the SQLite database file")
	}
	st, err := ledger.Open(storePath)
	if err != nil {
		t.Fatalf("store no longer opens as a ledger: %v", err)
	}
	defer st.Close()
	items, err := st.List(ledger.ListFilter{})
	if err != nil || len(items) != 1 || items[0].Item != "victim" {
		t.Fatalf("store contents after reopen = %+v (err %v), want the victim record", items, err)
	}
}

// m16: two ledgers in one directory must have distinct reopen logs and never
// share re-request events.
func TestReopenLogsDistinctForTwoStoresInSameDir(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.db")
	bPath := filepath.Join(dir, "b.db")
	defer func() {
		storeFlag = ""
		addItem, addReason, addFile, addCategory = "", "", "", ""
		reopenNote = ""
	}()

	seed := func(path, item string) {
		storeFlag = path
		addItem, addReason, addFile, addCategory = item, "r", "", ""
		var err error
		captureStdout(t, func() { err = addCmd.RunE(addCmd, nil) })
		if err != nil {
			t.Fatalf("add %s: %v", item, err)
		}
	}
	seed(aPath, "alpha")
	seed(bPath, "beta")

	logFor := func(path string) string {
		storeFlag = path
		var err error
		var out string
		out = captureStdout(t, func() { err = reopenLogCmd.RunE(reopenLogCmd, nil) })
		if err != nil {
			t.Fatalf("reopen-log %s: %v", path, err)
		}
		return strings.TrimSpace(out)
	}
	aLog := logFor(aPath)
	bLog := logFor(bPath)
	if aLog == bLog {
		t.Fatalf("two ledgers share one reopen log: %q", aLog)
	}
	if want := filepath.Join(dir, "a.db"+ledger.ReopenLogSuffix); aLog != want {
		t.Fatalf("a.db log = %q, want %q", aLog, want)
	}
	if want := filepath.Join(dir, "b.db"+ledger.ReopenLogSuffix); bLog != want {
		t.Fatalf("b.db log = %q, want %q", bLog, want)
	}

	// Reopening in a.db writes only a.db's log; b.db's log stays absent.
	storeFlag = aPath
	var reopenErr error
	captureStdout(t, func() { reopenErr = reopenCmd.RunE(reopenCmd, []string{"1"}) })
	if reopenErr != nil {
		t.Fatalf("reopen a.db: %v", reopenErr)
	}
	data, err := os.ReadFile(aLog)
	if err != nil {
		t.Fatalf("a.db log missing: %v", err)
	}
	if !strings.Contains(string(data), `"item":"alpha"`) {
		t.Fatalf("a.db log = %s, want the alpha event", data)
	}
	if _, err := os.Stat(bLog); !os.IsNotExist(err) {
		t.Fatalf("reopening a.db created b.db's log (stat err %v)", err)
	}
}

// m17: a failed report --out write must leave the previous report byte-identical
// and remove its temporary file.
func TestReportOutAtomicWriteFailureKeepsPreviousReport(t *testing.T) {
	seedStore(t, ledger.Omission{Item: "atomic report", Reason: "r", Category: "test"})
	dir := t.TempDir()
	out := filepath.Join(dir, "report.md")
	previous := []byte("# previous valid report\n")
	if err := os.WriteFile(out, previous, 0o644); err != nil {
		t.Fatalf("seed previous report: %v", err)
	}
	oldWrite := writeReportTemp
	writeReportTemp = func(*os.File, []byte) error { return errors.New("simulated write failure") }
	defer func() { writeReportTemp = oldWrite }()
	reportSession, reportOut = "", out
	defer func() { reportSession, reportOut = "", "" }()

	if err := reportCmd.RunE(reportCmd, nil); err == nil {
		t.Fatal("report --out must fail when the temporary write fails")
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("previous report disappeared: %v", err)
	}
	if !bytes.Equal(got, previous) {
		t.Fatalf("previous report changed: got %q, want %q", got, previous)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "report.md" {
		t.Fatalf("leftover temporary files after failed write: %v", entries)
	}
}

// m17: on success the atomically written report equals stdout and prints the path.
func TestReportOutMatchesStdout(t *testing.T) {
	seedStore(t, ledger.Omission{Item: "atomic report", Reason: "r", Category: "test"})
	reportSession, reportOut = "", ""
	defer func() { reportSession, reportOut = "", "" }()
	var stdoutErr error
	out := captureStdout(t, func() { stdoutErr = reportCmd.RunE(reportCmd, nil) })
	if stdoutErr != nil {
		t.Fatalf("report stdout run: %v", stdoutErr)
	}
	reportPath := filepath.Join(t.TempDir(), "report.md")
	reportOut = reportPath
	var fileErr error
	var confirm string
	confirm = captureStdout(t, func() { fileErr = reportCmd.RunE(reportCmd, nil) })
	if fileErr != nil {
		t.Fatalf("report --out run: %v", fileErr)
	}
	got, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("report --out wrote no file: %v", err)
	}
	if string(got) != out {
		t.Fatalf("report file differs from stdout:\nfile:\n%s\nstdout:\n%s", got, out)
	}
	if !strings.Contains(confirm, reportPath) {
		t.Fatalf("confirmation = %q, want it to name %s", confirm, reportPath)
	}
}

// m20: unexpected positional arguments must fail with the documented error
// shape before any store mutation or side effect.
func TestPositionalArgsRejected(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "ledger.db")
	storeFlag = storePath
	defer func() {
		storeFlag = ""
		addItem, addReason, addFile, addCategory = "", "", "", ""
		reportSession, reportOut = "", ""
	}()

	stderr, err := captureStderr(t, func() error {
		return run([]string{"add", "--item", "parser unit test", "--reason", "deferred", "parser.go"})
	})
	if err == nil || !strings.HasPrefix(stderr, "omitledger:") {
		t.Fatalf("add with positional: err=%v stderr=%q, want an omitledger-prefixed error", err, stderr)
	}
	if _, statErr := os.Stat(storePath); !os.IsNotExist(statErr) {
		t.Fatalf("rejected add created the store %s (stat err %v)", storePath, statErr)
	}

	stderr, err = captureStderr(t, func() error { return run([]string{"list", "open"}) })
	if err == nil || !strings.HasPrefix(stderr, "omitledger:") {
		t.Fatalf("list with positional: err=%v stderr=%q", err, stderr)
	}
	if _, statErr := os.Stat(storePath); !os.IsNotExist(statErr) {
		t.Fatalf("rejected list created the store %s (stat err %v)", storePath, statErr)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	initStore := filepath.Join(t.TempDir(), "ledger.db")
	storeFlag = initStore
	stderr, err = captureStderr(t, func() error { return run([]string{"init", "extra"}) })
	if err == nil || !strings.HasPrefix(stderr, "omitledger:") {
		t.Fatalf("init with positional: err=%v stderr=%q", err, stderr)
	}
	if _, statErr := os.Stat(initStore); !os.IsNotExist(statErr) {
		t.Fatalf("rejected init created the store %s (stat err %v)", initStore, statErr)
	}
	if _, statErr := os.Stat(filepath.Join(home, ".claude", "skills", "omit-ledger", "SKILL.md")); !os.IsNotExist(statErr) {
		t.Fatalf("rejected init installed the skill (stat err %v)", statErr)
	}

	reportPath := filepath.Join(t.TempDir(), "report.md")
	reportOut = reportPath
	stderr, err = captureStderr(t, func() error { return run([]string{"report", "extra"}) })
	if err == nil || !strings.HasPrefix(stderr, "omitledger:") {
		t.Fatalf("report with positional: err=%v stderr=%q", err, stderr)
	}
	if _, statErr := os.Stat(reportPath); !os.IsNotExist(statErr) {
		t.Fatalf("rejected report wrote %s (stat err %v)", reportPath, statErr)
	}
	reportOut = ""

	stderr, err = captureStderr(t, func() error { return run([]string{"mcp", "extra"}) })
	if err == nil || !strings.HasPrefix(stderr, "omitledger:") {
		t.Fatalf("mcp with positional: err=%v stderr=%q", err, stderr)
	}
}

// m20 control: the documented flag-based invocations and existing validators
// keep working alongside the positional-arg rejection.
func TestPositionalControlsStillWork(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "ledger.db")
	storeFlag = storePath
	defer func() {
		storeFlag = ""
		addItem, addReason, addFile, addCategory = "", "", "", ""
		listStatus, reopenNote = "", ""
	}()

	addItem, addReason, addFile, addCategory = "", "", "", ""
	stderr, err := captureStderr(t, func() error {
		return run([]string{"add", "--item", "parser unit test", "--reason", "deferred", "--file", "parser.go"})
	})
	if err != nil {
		t.Fatalf("valid add failed: %v (stderr %s)", err, stderr)
	}
	st, err := ledger.Open(storePath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	items, err := st.List(ledger.ListFilter{})
	st.Close()
	if err != nil || len(items) != 1 || items[0].File != "parser.go" {
		t.Fatalf("recorded = %+v (err %v), want FILE parser.go", items, err)
	}

	addItem, addReason, addFile, addCategory = "", "", "", ""
	stderr, err = captureStderr(t, func() error {
		return run([]string{"add", "--item", "beta doc", "--reason", "r"})
	})
	if err != nil {
		t.Fatalf("second add failed: %v (stderr %s)", err, stderr)
	}
	reopenNote = ""
	stderr, err = captureStderr(t, func() error { return run([]string{"reopen", "1"}) })
	if err != nil {
		t.Fatalf("reopen failed: %v (stderr %s)", err, stderr)
	}

	var listErr error
	var out string
	out = captureStdout(t, func() { listErr = run([]string{"list", "--status", "open"}) })
	if listErr != nil {
		t.Fatalf("list --status open failed: %v", listErr)
	}
	if !strings.Contains(out, "beta doc") || strings.Contains(out, "parser unit test") {
		t.Fatalf("list --status open output = %q, want only the open record", out)
	}

	for _, args := range [][]string{{"reopen", "1", "2"}, {"export", "json", "extra"}, {"reopen-log", "extra"}} {
		stderr, err := captureStderr(t, func() error { return run(args) })
		if err == nil || !strings.HasPrefix(stderr, "omitledger:") {
			t.Fatalf("%v: err=%v stderr=%q, want an omitledger-prefixed error", args, err, stderr)
		}
	}
}
