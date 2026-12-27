package core

import (
	"context"
	"slices"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// CheckMemoryBanks guards a shared memory tree (--memory-global), which holds
// every repository's banks: a project-limited caller reaches only the bank of
// the project it is served, projectDir. Any other bank cannot be tied to a
// project here, and naming none means the tree's own files or all of it; both
// are refused. A project's own tree is already bounded by the project grant.
func CheckMemoryBanks(ctx context.Context, mem *memory.Memory, projectDir string, banks ...string) error {
	if mem == nil || !mem.Shared() || !auth.ProjectLimited(ctx) {
		return nil
	}
	own := ""
	if projectDir != "" {
		own = memory.BankName(projectDir)
	}
	if len(banks) == 0 || slices.ContainsFunc(banks, func(b string) bool { return b != own }) {
		return auth.SpanningDenied()
	}
	return nil
}
