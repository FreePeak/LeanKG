package ccmemory

import (
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/memory"
)

// readPolicy is the one read rule of recall and the SessionStart hook. It decides
// which banks a caller reads and which rows of those banks it keeps. An isolated
// project's memory lives in its own bank, and its rows are kept only for that
// project's own caller.
type readPolicy struct {
	ex               excludeList
	isolatedRegistry map[string]bool // masked slugs the isolated-projects registry lists
	hidden           map[string]bool // Claude Code rows an agent forgot or superseded
	caller           string          // the caller's project slug; empty when unknown
	callerMasked     string          // the caller as stored in row metadata (memory.Redact)
}

// newReadPolicy builds the read rule for caller under the central root. It reads
// the isolated registry once; a missing registry lists none, and one that cannot be
// read is an error, so no reader runs on a partial rule. An empty or unknown caller
// fails closed: it reads no isolated bank, and every row of an isolated project is
// dropped.
func newReadPolicy(ex excludeList, central, caller string) (readPolicy, error) {
	registry, err := readIsolatedRegistry(central)
	if err != nil {
		return readPolicy{}, err
	}
	hidden, err := readHidden(central)
	if err != nil {
		return readPolicy{}, err
	}
	return readPolicy{ex: ex, isolatedRegistry: registry, hidden: hidden, caller: caller, callerMasked: memory.Redact(caller)}, nil
}

// hasOwnBank reports whether the caller has a bank in all: its project bank or its
// isolated bank.
func (rp readPolicy) hasOwnBank(all []string) bool {
	return rp.caller != "" && (slices.Contains(all, ProjectBank(rp.caller)) || slices.Contains(all, IsolatedBank(rp.caller)))
}

// banks lists the banks scope reads from all. The cc- banks come from scopeBanks.
// For project and all the caller's isolated bank comes first, when it exists. The
// global scope never reads an isolated bank.
func (rp readPolicy) banks(scope string, all []string) []string {
	projectBank := ""
	if rp.caller != "" && slices.Contains(all, ProjectBank(rp.caller)) {
		projectBank = ProjectBank(rp.caller)
	}
	banks := scopeBanks(scope, projectBank, centralBanks(all))
	if own := IsolatedBank(rp.caller); rp.caller != "" && scope != scopeGlobal && slices.Contains(all, own) {
		banks = append([]string{own}, banks...)
	}
	return banks
}

// isolated reports whether the masked slug p is an isolated project: an isolate
// marker line names it, or the registry lists it after its marker line is gone.
func (rp readPolicy) isolated(p string) bool {
	return rp.ex.isolates(p) || rp.isolatedRegistry[p]
}

// keep reports whether a row read from a bank may be returned to the caller. The
// row's project is its stored, masked slug, the form the registry lists too. An
// excluded project is never kept. An isolated project is kept only for its own
// caller.
func (rp readPolicy) keep(e memory.Entry) bool {
	p := metaString(e, "project")
	return !rp.ex.excludes(p) && (!rp.isolated(p) || p == rp.callerMasked)
}

// hides reports whether an agent asked to drop e. restore ignores this: it
// rebuilds the files, which LeanKG never deleted.
func (rp readPolicy) hides(e memory.Entry) bool {
	return rp.hidden[hiddenKey(metaString(e, "document_id"), metaString(e, "content_id"))]
}

// centralBanks keeps the cc- banks of all. Isolated banks sit under the cci- prefix
// and are not among them.
func centralBanks(all []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(b string) bool { return !strings.HasPrefix(b, CentralBankPrefix) })
}
