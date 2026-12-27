package harnesssource

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Actions of a plan.
const (
	ActionCreate  = "create"
	ActionUpdate  = "update"
	ActionAdopt   = "adopt"         // back up what is there, then write
	ActionBlocked = "needs --adopt" // not LeanKG's to replace
	ActionRefused = "refused"       // never written
)

// Step is what apply does, or will not do, for one target.
type Step struct {
	Action string `json:"action"`
	Result
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
}

// Plan is every target that is not in sync.
type Plan struct {
	Steps []Step   `json:"steps"`
	Notes []string `json:"notes"`
}

// ExitCode is 2 after an error, 1 while a target is not in sync and 0 else.
func (p Plan) ExitCode() int {
	code := 0
	for _, s := range p.Steps {
		switch {
		case s.Error != "" || s.State == StateError:
			return 2
		case !s.Done:
			code = 1
		}
	}
	return code
}

// NewPlan says what Apply would do. It writes nothing. adopt names targets
// whose present content may be replaced after a backup.
func NewPlan(o Options, adopt []string) (Plan, error) {
	all, notes, sources, l, err := o.load()
	if err != nil {
		return Plan{}, err
	}
	return o.plan(o.report(all, notes, sources, l), l, adopt)
}

func (o Options) plan(rep Report, l ledger, adopt []string) (Plan, error) {
	p := Plan{Steps: []Step{}, Notes: rep.Notes}
	wanted := map[string]bool{}
	for _, a := range adopt {
		abs, err := filepath.Abs(a)
		if err != nil {
			return p, err
		}
		wanted[abs] = true
	}
	for _, r := range rep.Results {
		if r.State == StateOK || r.State == StateUnsupported {
			delete(wanted, r.Target)
			continue
		}
		step := Step{Result: r, Action: ActionRefused}
		switch {
		case r.it == nil: // a broken link the manifest does not name
			continue
		case r.State == StateMissing:
			step.Action = ActionCreate
		case r.State == StateStale || (r.State == StateBrokenLink && ourLink(r.Target, l)):
			step.Action = ActionUpdate
		case r.State == StateEdited || r.State == StateForeign || r.State == StateBrokenLink:
			switch {
			case r.it.server != nil:
				step.Detail += ": an MCP entry is never replaced, remove it from the config file first"
			case wanted[r.Target]:
				step.Action = ActionAdopt
				delete(wanted, r.Target)
			default:
				step.Action = ActionBlocked
			}
		}
		p.Steps = append(p.Steps, step)
	}
	if len(wanted) > 0 {
		names := make([]string, 0, len(wanted))
		for w := range wanted {
			names = append(names, w)
		}
		slices.Sort(names)
		return p, fmt.Errorf("--adopt: no target that can be adopted at %v", names)
	}
	return p, nil
}

// ourLink reports whether the link at target is the one LeanKG made.
func ourLink(target string, l ledger) bool {
	dest, err := os.Readlink(target)
	return err == nil && l.Targets[target].Link == dest
}
