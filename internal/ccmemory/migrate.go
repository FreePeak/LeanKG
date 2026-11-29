package ccmemory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/memory"
)

// ProjectInventory is one project slug as the migrate inventory reports it.
// Files counts the slug's documents, Global the ones that land in cc-global
// and Skipped the slug's files that discovery did not read. Isolated marks a
// project routed to its isolated bank, which is then Bank.
type ProjectInventory struct {
	Slug     string `json:"slug"`
	Bank     string `json:"bank"`
	Isolated bool   `json:"isolated,omitempty"`
	Files    int    `json:"files"`
	Global   int    `json:"global"`
	Skipped  int    `json:"skipped"`
}

// BuildInventory groups a discovery by project slug, sorted by slug. isolated
// reports whether a project, by its masked slug, is routed to an isolated bank.
func BuildInventory(disc Discovery, projectsRoot string, isolated func(slug string) bool) []ProjectInventory {
	bySlug := map[string]*ProjectInventory{}
	entry := func(slug string) *ProjectInventory {
		p, ok := bySlug[slug]
		if !ok {
			p = &ProjectInventory{Slug: slug, Bank: ProjectBank(slug)}
			if p.Isolated = isolated(memory.Redact(slug)); p.Isolated {
				p.Bank = IsolatedBank(slug)
			}
			bySlug[slug] = p
		}
		return p
	}
	for _, d := range disc.Docs {
		p := entry(d.Slug)
		p.Files++
		if routeBank(string(d.Kind), d.Slug, p.Isolated) == GlobalBank {
			p.Global++
		}
	}
	for _, s := range disc.Skipped {
		entry(slugOf(projectsRoot, s.Path)).Skipped++
	}
	out := make([]ProjectInventory, 0, len(bySlug))
	for _, p := range bySlug {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b ProjectInventory) int {
		return strings.Compare(a.Slug, b.Slug)
	})
	return out
}

// Mismatch is one row that differs from the desired set after an apply.
type Mismatch struct {
	Bank   string `json:"bank"`
	DocID  string `json:"document_id"`
	Reason string `json:"reason"` // "missing", "extra" or "hash"
}

const (
	mismatchMissing    = "missing"
	mismatchExtra      = "extra"
	mismatchHash       = "hash"
	mismatchIsolation  = "isolation"
	mismatchScanFailed = "scan_failed"
)

// verifyRoutes is VerifyRows plus the isolation check. An extra row, one the
// desired set does not hold, is reported as isolation when its bank kind does not
// match its project's routing: an isolated project's row in cc-global or cc-p-, or
// a normal project's row in an isolated bank. rowSlug gives each actual row's
// masked slug, and isolated reports the routing of a masked slug.
func verifyRoutes(desired, actual map[Key]string, rowSlug map[Key]string, isolated func(slug string) bool) []Mismatch {
	out := VerifyRows(desired, actual)
	for i := range out {
		key := Key{Bank: out[i].Bank, DocID: out[i].DocID}
		if out[i].Reason == mismatchExtra && misrouted(key.Bank, isolated(rowSlug[key])) {
			out[i].Reason = mismatchIsolation
		}
	}
	sortMismatches(out)
	return out
}

// misrouted reports whether a managed bank is of the wrong kind for a project
// that is, or is not, isolated.
func misrouted(bank string, isolated bool) bool {
	return managedBank(bank) && strings.HasPrefix(bank, IsolatedBankPrefix) != isolated
}

// isolatedRouting returns the routing of each project for this run, read before
// the sync applies anything: the marker list, plus the projects already sticky in
// an isolated bank or listed in the registry. The argument is a masked slug, as
// stored rows keep it.
func isolatedRouting(mem *memory.Memory, opts SyncOptions) (func(slug string) bool, error) {
	ex, err := loadExcludeList()
	if err != nil {
		return nil, err
	}
	rows, err := actualRows(mem, opts.OnlySlug)
	if err != nil {
		return nil, err
	}
	registry, err := readIsolatedRegistry(opts.CentralRoot)
	if err != nil {
		return nil, err
	}
	sticky := stickyRoutes(rows, registry)
	return func(slug string) bool { return isolatedSlug(ex, sticky, slug) }, nil
}

// VerifyRows compares the rows read back after an apply with the desired set.
// It reports each missing row, each extra row and each row whose hash differs,
// sorted by bank, then document id. An equal pair returns an empty, non-nil slice.
func VerifyRows(desired, actual map[Key]string) []Mismatch {
	out := []Mismatch{}
	for key, want := range desired {
		have, ok := actual[key]
		switch {
		case !ok:
			out = append(out, Mismatch{Bank: key.Bank, DocID: key.DocID, Reason: mismatchMissing})
		case have != want:
			out = append(out, Mismatch{Bank: key.Bank, DocID: key.DocID, Reason: mismatchHash})
		}
	}
	for key := range actual {
		if _, ok := desired[key]; !ok {
			out = append(out, Mismatch{Bank: key.Bank, DocID: key.DocID, Reason: mismatchExtra})
		}
	}
	sortMismatches(out)
	return out
}

func sortMismatches(ms []Mismatch) {
	slices.SortFunc(ms, func(a, b Mismatch) int {
		return cmp.Or(strings.Compare(a.Bank, b.Bank), strings.Compare(a.DocID, b.DocID), strings.Compare(a.Reason, b.Reason))
	})
}

// MigrateResult is the outcome of one migrate run, in the JSON shape of plan
// 6.4a. Deleted and DeletesWithheld are for the human summary only.
type MigrateResult struct {
	Root            string             `json:"root"`
	Projects        []ProjectInventory `json:"projects"`
	Documents       int                `json:"documents"`
	Upserted        int                `json:"upserted"`
	Skipped         int                `json:"skipped"`
	Verified        bool               `json:"verified"`
	Mismatches      []Mismatch         `json:"mismatches"`
	Deleted         int                `json:"-"`
	DeletesWithheld bool               `json:"-"`
}

// Migrate is the one-time import of Claude Code memory into the central root.
// It runs the sync apply for opts (limited to opts.OnlySlug when set) and then,
// still under the sync lock, reads the cc- rows back and compares them with the
// desired set. A dry run plans only: nothing is applied and nothing is verified.
func Migrate(ctx context.Context, mem *memory.Memory, opts SyncOptions) (MigrateResult, error) {
	if err := InstallDenyList(opts.CentralRoot); err != nil {
		return MigrateResult{}, err
	}
	if err := requireSlugMemory(mem, opts); err != nil {
		return MigrateResult{}, err
	}
	var (
		verified   bool
		mismatches = []Mismatch{}
	)
	isolated, err := isolatedRouting(mem, opts)
	if err != nil {
		return MigrateResult{}, err
	}
	verify := func(st syncState) error {
		rowSlug := map[Key]string{}
		actual, err := actualSet(mem, st.projectOf, rowSlug, opts.OnlySlug)
		if err != nil {
			return err
		}
		for key := range failedRows(rowSlug, st.disc.FailedSlugs) {
			delete(actual, key) // kept on purpose; reported once per project below
		}
		mismatches = verifyRoutes(st.desired, actual, rowSlug, isolated)
		for _, slug := range st.disc.FailedSlugs {
			mismatches = append(mismatches, Mismatch{Bank: ProjectBank(slug), Reason: mismatchScanFailed})
		}
		sortMismatches(mismatches)
		verified = len(mismatches) == 0
		return nil
	}
	res, st, err := syncPass(ctx, mem, opts, verify)
	if err != nil {
		return MigrateResult{}, err
	}
	return MigrateResult{
		Root:            res.Root,
		Projects:        BuildInventory(st.disc, opts.Projects, isolated),
		Documents:       res.Documents,
		Upserted:        res.Upserted,
		Skipped:         res.Skipped,
		Verified:        verified,
		Mismatches:      mismatches,
		Deleted:         res.Deleted,
		DeletesWithheld: res.DeletesWithheld,
	}, nil
}

// requireSlugMemory fails a scoped migrate whose slug has neither a memory
// directory under the projects root nor any row in the central banks: the slug
// is mistyped. It runs before the sync lock, so the error writes nothing. A slug
// with central rows but no source keeps sync's withheld-deletes behaviour.
func requireSlugMemory(mem *memory.Memory, opts SyncOptions) error {
	if opts.OnlySlug == "" || isDir(memoryDirOf(opts.Projects, opts.OnlySlug)) {
		return nil
	}
	rows, err := actualSet(mem, map[string]string{}, map[Key]string{}, opts.OnlySlug)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("no memory found for project %s", opts.OnlySlug)
	}
	return nil
}
