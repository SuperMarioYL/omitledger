// Package omitledger embeds the omit-ledger agent skill so `omitledger init`
// can install it from the binary without a source checkout.
package omitledger

import _ "embed"

//go:embed SKILL.md
var SkillMD []byte
