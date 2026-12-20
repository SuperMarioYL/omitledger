package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/SuperMarioYL/omitledger/internal/ledger"
	"github.com/SuperMarioYL/omitledger/internal/report"
)

var (
	reportSession string
	reportOut     string
)

// reportCmd is the m3 milestone: post-session markdown report. Reopened items
// also land in the per-ledger reopen log beside the ledger at reopen time (see
// reopen.go), and the export command feeds a CI merge-gate.
var reportCmd = &cobra.Command{
	Use:   "report",
	Short: "Emit a post-session omission report (markdown)",
	Long: `Emit a markdown post-session summary of the ledger: per-status counts,
the re-requested (reopened) items with their notes, and every omission
grouped by category. Reopened items are also re-injected into the next
agent session via the per-ledger reopen log beside the ledger (written on reopen; print the
path with ` + "`omitledger reopen-log`" + `); for a
machine-readable dump see ` + "`omitledger export json`" + `.

Prints to stdout by default; --out writes the report to a file.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		st, err := openStore()
		if err != nil {
			return err
		}
		defer st.Close()
		items, err := st.List(ledger.ListFilter{SessionID: reportSession})
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := report.Markdown(&buf, items); err != nil {
			return err
		}
		// --out is a file contract: write it even when the selection is empty
		// (a 0-record report), so callers never read a stale file from an
		// earlier run after an exit-0 "success".
		if reportOut != "" {
			if err := writeReportFile(reportOut, buf.Bytes()); err != nil {
				return fmt.Errorf("write report %s: %w", reportOut, err)
			}
			fmt.Printf("report written to %s\n", reportOut)
			return nil
		}
		if len(items) == 0 {
			if reportSession != "" {
				fmt.Printf("no omissions recorded for session %s\n", reportSession)
			} else {
				fmt.Println("no omissions recorded yet — run `omitledger add` when your agent skips something")
			}
			return nil
		}
		_, err = os.Stdout.Write(buf.Bytes())
		return err
	},
}

func init() {
	reportCmd.Flags().StringVar(&reportSession, "session", "", "restrict the report to one agent session id")
	reportCmd.Flags().StringVar(&reportOut, "out", "", "write the report to this file (default: stdout)")
}

// writeReportFile replaces path atomically: the bytes go to a temporary file in
// the same directory, are synced and closed, then renamed over path. On any
// failure the temporary file is removed and an existing path is left untouched.
func writeReportFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".report-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			os.Remove(tmpName)
		}
	}()
	if err := writeReportTemp(tmp, data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true
	return nil
}

// writeReportTemp writes and syncs the temporary report file; tests replace it
// to simulate a failing write without filling a volume.
var writeReportTemp = func(f *os.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}
