# OmitLedger demo tape — the v0.5.0 install, record, review and reopen path.
# Drives the real `omitledger` binary: init -> one deliberate omission ->
# list -> reopen it by line number -> list reopened. The add/list/reopen
# commands mirror examples/presentation-demo.sh and docs/demo-results.json.
# Rendered to assets/demo.gif by `vhs docs/demo.tape` (locally or via the
# `demo` GitHub Actions workflow).
Output assets/demo.gif
Require omitledger

Set FontSize 13
Set Width 1080
Set Height 560
Set Padding 20
Set Theme "Dracula"
Set TypingSpeed 6ms

# Fresh scratch dir so the demo starts from a clean ledger every run.
Type "rm -rf /tmp/ol-demo && mkdir -p /tmp/ol-demo/home && cd /tmp/ol-demo"
Sleep 200ms
Enter
Sleep 500ms

Type "export HOME=/tmp/ol-demo/home OMITLEDGER_STORE=/tmp/ol-demo/ledger.db OMITLEDGER_SESSION=presentation-demo"
Sleep 200ms
Enter
Sleep 500ms

Type "omitledger init"
Sleep 200ms
Enter
Sleep 1200ms

Type "omitledger add --item 'retry-path test' --reason 'deferred during initial implementation' --file retry.go --category test"
Sleep 200ms
Enter
Sleep 900ms

Type "omitledger list"
Sleep 200ms
Enter
Sleep 1200ms

Type "omitledger reopen 1 --note 'cover the retry branch'"
Sleep 200ms
Enter
Sleep 900ms

Type "omitledger list --status reopened"
Sleep 200ms
Enter
Sleep 2500ms
