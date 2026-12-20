package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SuperMarioYL/omitledger/internal/ledger"
)

// connect starts the MCP server over an in-memory transport and returns a
// connected client session. The server lifecycle is tied to the test through
// the deferred cleanup: the client session closes first, then the server Run
// result is checked.
func connect(t *testing.T, st *ledger.Store) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	serverT, clientT := mcp.NewInMemoryTransports()
	srv := New(st, "test")
	serverDone := make(chan error, 1)
	go func() { serverDone <- srv.server.Run(ctx, serverT) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "omitledger-test-client", Version: "0"}, nil)
	conn, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
		select {
		case err := <-serverDone:
			if err != nil {
				t.Errorf("server run: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("server run did not return after client disconnect")
		}
	})
	return conn
}

// call invokes a tool and returns its single text content.
func call(t *testing.T, conn *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := conn.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	return text, res.IsError
}

// m12: `omitledger mcp` must serve the ledger over the MCP stdio transport —
// pinned here with a full offline client round trip on the in-memory transport.
func TestMCPServerRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	t.Setenv("OMITLEDGER_SESSION", "mcp-test-session")

	conn := connect(t, st)
	ctx := context.Background()

	// tools/list advertises exactly the three ledger tools.
	listed, err := conn.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	got := map[string]bool{}
	for _, tl := range listed.Tools {
		got[tl.Name] = true
	}
	for _, want := range []string{"record_omission", "list_omissions", "reopen_omission"} {
		if !got[want] {
			t.Fatalf("tools/list = %v, want it to advertise %q", got, want)
		}
	}
	if len(got) != 3 {
		t.Fatalf("tools/list advertised %d tools (%v), want exactly 3", len(got), got)
	}

	// record_omission stores a record with env-derived session provenance.
	text, isErr := call(t, conn, "record_omission", map[string]any{
		"item": "parser unit test", "reason": "trivial getter, low risk", "file": "parser.go", "category": "test",
	})
	if isErr {
		t.Fatalf("record_omission returned an error: %s", text)
	}
	if !strings.Contains(text, "recorded omission ") || !strings.Contains(text, "parser unit test") {
		t.Fatalf("record_omission text = %q", text)
	}

	// reopen_omission accepts a 1-based line ref and re-injects.
	text, isErr = call(t, conn, "reopen_omission", map[string]any{"ref": "1", "note": "needs the test"})
	if isErr {
		t.Fatalf("reopen_omission returned an error: %s", text)
	}
	if !strings.Contains(text, "reopened ") || !strings.Contains(text, "needs the test") {
		t.Fatalf("reopen_omission text = %q", text)
	}
	data, err := st.List(ledger.ListFilter{})
	if err != nil {
		t.Fatalf("list store: %v", err)
	}
	if data[0].Status != ledger.StatusReopened || data[0].SessionID != "mcp-test-session" {
		t.Fatalf("stored record = %+v, want reopened with the env session", data[0])
	}

	// list_omissions returns a JSON array honoring the status filter.
	text, isErr = call(t, conn, "list_omissions", map[string]any{"status": "reopened"})
	if isErr {
		t.Fatalf("list_omissions returned an error: %s", text)
	}
	var records []ledger.Omission
	if err := json.Unmarshal([]byte(text), &records); err != nil {
		t.Fatalf("list_omissions output is not a JSON array: %v\n%s", err, text)
	}
	if len(records) != 1 || records[0].Item != "parser unit test" || records[0].ReopenNote != "needs the test" {
		t.Fatalf("list_omissions = %+v", records)
	}

	// The per-ledger reopen log gained one re-injection event, matching the CLI path.
	logPath, err := ledger.ReopenLogPath(st.Path())
	if err != nil {
		t.Fatalf("reopen log path: %v", err)
	}
	events, err := readJSONLLines(logPath)
	if err != nil {
		t.Fatalf("read reopen log: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("reopen log has %d event(s), want 1", len(events))
	}
	var event ledger.Omission
	if err := json.Unmarshal([]byte(events[0]), &event); err != nil {
		t.Fatalf("reopen log line is not JSON: %v", err)
	}
	if event.Status != ledger.StatusReopened || event.ReopenNote != "needs the test" {
		t.Fatalf("reopen event = %+v", event)
	}

	// Tool failures surface as error results, not transport errors: an
	// out-of-range line ref names the range in the error text.
	text, isErr = call(t, conn, "reopen_omission", map[string]any{"ref": "7"})
	if !isErr || !strings.Contains(text, "out of range") {
		t.Fatalf("out-of-range reopen: isErr=%v text=%q, want an error result naming the range", isErr, text)
	}

	// Schema-level failure: reason is required in the tool's inferred input
	// schema, so the client gets a params validation error.
	_, err = conn.CallTool(ctx, &mcp.CallToolParams{
		Name: "record_omission", Arguments: map[string]any{"item": "no reason given"},
	})
	if err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("record without reason: err=%v, want schema rejection naming the field", err)
	}

	// Store-level failure: a whitespace reason passes the schema but fails
	// ledger validation, surfacing as an error tool result.
	text, isErr = call(t, conn, "record_omission", map[string]any{"item": "x", "reason": "   "})
	if !isErr || !strings.Contains(text, "reason") {
		t.Fatalf("record with blank reason: isErr=%v text=%q, want the validation error", isErr, text)
	}
}

// m14: list_omissions records carry an absolute 1-based `line` from the full
// sorted ledger, so a numeric ref taken from any filtered or limited response
// resolves to the same record in reopen_omission (never the filtered index).
func TestMCPListLineRefsAreAbsolute(t *testing.T) {
	dir := t.TempDir()
	st, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	a, err := st.Add(ledger.Omission{Item: "A", Reason: "r", SessionID: "s1", CreatedAt: base})
	if err != nil {
		t.Fatalf("add A: %v", err)
	}
	b, err := st.Add(ledger.Omission{Item: "B", Reason: "r", SessionID: "s1", CreatedAt: base.Add(time.Second)})
	if err != nil {
		t.Fatalf("add B: %v", err)
	}
	c, err := st.Add(ledger.Omission{Item: "C", Reason: "r", SessionID: "s2", CreatedAt: base.Add(2 * time.Second)})
	if err != nil {
		t.Fatalf("add C: %v", err)
	}

	conn := connect(t, st)
	type record struct {
		ledger.Omission
		Line int `json:"line"`
	}
	list := func(args map[string]any) []record {
		t.Helper()
		text, isErr := call(t, conn, "list_omissions", args)
		if isErr {
			t.Fatalf("list_omissions %v returned an error: %s", args, text)
		}
		var got []record
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("list_omissions %v output is not a JSON array with line: %v\n%s", args, err, text)
		}
		return got
	}
	type wantRow struct {
		item string
		line int
	}
	check := func(label string, got []record, want ...wantRow) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %d record(s) %+v, want %d", label, len(got), got, len(want))
		}
		for i, w := range want {
			if got[i].Item != w.item || got[i].Line != w.line {
				t.Fatalf("%s[%d] = item %q line %d, want item %q line %d", label, i, got[i].Item, got[i].Line, w.item, w.line)
			}
		}
	}

	// Control: the unfiltered view numbers the full ledger 1..3.
	check("full list", list(map[string]any{}),
		wantRow{"A", 1}, wantRow{"B", 2}, wantRow{"C", 3})

	// Reopen A by ULID; filtered and limited views must keep absolute lines.
	text, isErr := call(t, conn, "reopen_omission", map[string]any{"ref": a.ID})
	if isErr || !strings.Contains(text, "reopened "+a.ID) {
		t.Fatalf("reopen A by ULID: isErr=%v text=%q", isErr, text)
	}
	openRows := list(map[string]any{"status": "open"})
	check("open filter", openRows, wantRow{"B", 2}, wantRow{"C", 3})
	check("open + limit", list(map[string]any{"status": "open", "limit": 1}), wantRow{"B", 2})
	check("session s2", list(map[string]any{"session_id": "s2"}), wantRow{"C", 3})
	check("session s1", list(map[string]any{"session_id": "s1"}), wantRow{"A", 1}, wantRow{"B", 2})

	// The line from the filtered list resolves to B, not the first open row.
	text, isErr = call(t, conn, "reopen_omission", map[string]any{"ref": "2"})
	if isErr {
		t.Fatalf("reopen by absolute line 2 returned an error: %s", text)
	}
	if !strings.Contains(text, "reopened "+b.ID) || !strings.Contains(text, "B") {
		t.Fatalf("reopen by line 2 = %q, want it to name B (%s)", text, b.ID)
	}
	if strings.Contains(text, a.ID) || strings.Contains(text, c.ID) {
		t.Fatalf("reopen by line 2 targeted the wrong record: %q", text)
	}

	all, err := st.List(ledger.ListFilter{})
	if err != nil {
		t.Fatalf("list store: %v", err)
	}
	if len(all) != 3 || all[0].Status != ledger.StatusReopened || all[1].Status != ledger.StatusReopened || all[2].Status != ledger.StatusOpen {
		t.Fatalf("statuses after reopen line 2 = %+v, want A reopened, B reopened, C open", all)
	}
	if all[2].ID != c.ID {
		t.Fatalf("C changed: %+v", all[2])
	}

	logPath, err := ledger.ReopenLogPath(st.Path())
	if err != nil {
		t.Fatalf("reopen log path: %v", err)
	}
	events, err := readJSONLLines(logPath)
	if err != nil {
		t.Fatalf("read reopen log: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("reopen log has %d event(s), want 2 (A then B):\n%s", len(events), strings.Join(events, "\n"))
	}
	var last ledger.Omission
	if err := json.Unmarshal([]byte(events[1]), &last); err != nil {
		t.Fatalf("last reopen event is not JSON: %v", err)
	}
	if last.ID != b.ID || last.Item != "B" {
		t.Fatalf("last reopen event = %+v, want B (%s)", last, b.ID)
	}
}

func readJSONLLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil, nil
	}
	return lines, nil
}
