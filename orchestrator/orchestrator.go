// Package orchestrator holds the digest orchestrator's instructions, built
// into overview so that an install runs them without this repository.
package orchestrator

import _ "embed"

// Instructions is AGENTS.md, which overview writes into the directory the
// orchestrator runs in.
//
//go:embed AGENTS.md
var Instructions string
