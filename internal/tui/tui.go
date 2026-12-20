// Package tui reserves the interactive ledger viewer surface: a
// charmbracelet/bubbles-based table with cursor-selectable reopen. The CLI
// `list` table view is the current review surface; this package is a
// placeholder and is not wired into the command tree yet.
package tui

import (
	"errors"

	// Pinned for the planned interactive viewer, which will build on
	// charmbracelet/bubbles. The blank import keeps the dependency present in
	// go.mod for the planned stack; no viewer code ships yet.
	_ "github.com/charmbracelet/bubbles/table"
)

// ErrNotImplemented is returned while the interactive viewer is a placeholder.
var ErrNotImplemented = errors.New("omitledger tui: interactive viewer is not implemented")

// Viewer is the placeholder interactive viewer.
type Viewer struct {
	// TODO: bubbles table.Model + a *ledger.Store.
}

// New returns a placeholder viewer.
func New() *Viewer { return &Viewer{} }

// Run reports that the interactive viewer is not implemented.
func (v *Viewer) Run() error { return ErrNotImplemented }
