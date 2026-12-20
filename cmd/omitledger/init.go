package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	skillpkg "github.com/SuperMarioYL/omitledger/skills/omit-ledger"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize the omission ledger in this repo",
	Long: `Creates the local SQLite ledger (.omitledger/ledger.db by default) and its
schema. Any subcommand also self-initializes, so init is the friendly explicit
entry point — run it once in a repo root to confirm the ledger is ready and
install the embedded agent skill snippet.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		store, err := openStore()
		if err != nil {
			return err
		}
		defer store.Close()
		open, total, err := store.Counts()
		if err != nil {
			return err
		}
		fmt.Printf("omitledger ledger ready: %s\n", store.Path())
		fmt.Printf("  %d omission(s) recorded, %d open\n", total, open)
		skillPath, err := installAgentSkill()
		if err != nil {
			return err
		}
		fmt.Println()
		fmt.Printf("agent skill installed: %s\n", skillPath)
		fmt.Println("Then, when your agent deliberately skips something, record it:")
		fmt.Println("  omitledger add --item \"parser unit test\" --reason \"trivial getter, low risk\" --file parser.go --category test")
		return nil
	},
}

// installAgentSkill writes the skill embedded in the binary to the user's
// Claude Code skills directory. It creates parent directories and overwrites
// the file idempotently, so re-running init always leaves the current skill.
func installAgentSkill() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for agent skill install: %w", err)
	}
	dest := filepath.Join(home, ".claude", "skills", "omit-ledger", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", fmt.Errorf("create agent skill directory: %w", err)
	}
	if err := os.WriteFile(dest, skillpkg.SkillMD, 0o644); err != nil {
		return "", fmt.Errorf("install agent skill %s: %w", dest, err)
	}
	return dest, nil
}
