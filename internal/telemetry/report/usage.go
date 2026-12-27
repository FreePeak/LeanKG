package report

import "time"

// The shapes below serve the one dashboard app. The contract is
// internal/dashboard/testdata/contract.

// Verdicts: how well one look-up was answered. Unknown is never success.
const (
	VerdictFull    = "full"
	VerdictPartial = "partial"
	VerdictNone    = "none"
	VerdictUnknown = "unknown"
)

// What a verdict rests on.
const (
	BasisCompared = "compared"
	BasisNextStep = "next step"
	BasisAnswer   = "answer itself"
	BasisNone     = "none"
)

// What the agent did after a look-up.
const (
	NextSearchedAgain     = "searched_again"
	NextSearchedElsewhere = "searched_elsewhere"
	NextUsedResult        = "used_result"
	NextMovedOn           = "moved_on"
	NextUnknown           = "unknown"
)

// UsageTotals counts the look-ups of one window. FirstTime includes Unknown.
type UsageTotals struct {
	Lookups      int `json:"lookups"`
	FirstTime    int `json:"first_time"`
	SecondSearch int `json:"second_search"`
	Failed       int `json:"failed"`
	Unknown      int `json:"unknown"`
}

// UsageDay is one day of the window.
type UsageDay struct {
	Date         string         `json:"date"` // YYYY-MM-DD, local time
	FirstTime    int            `json:"first_time"`
	SecondSearch int            `json:"second_search"`
	Failed       int            `json:"failed"`
	ByClient     map[string]int `json:"by_client"`
}

// ClientLookups is one client's share of the window.
type ClientLookups struct {
	Client  string `json:"client"`
	Lookups int    `json:"lookups"`
}

// Benchmark is the controlled A/B evidence, present only when valid.
type Benchmark struct {
	Runs    int          `json:"runs"`
	Note    string       `json:"note"`
	Metrics []ArmCompare `json:"metrics"`
}

// Usage is GET /overview.
type Usage struct {
	Totals    UsageTotals     `json:"totals"`
	Daily     []UsageDay      `json:"daily"`
	Clients   []ClientLookups `json:"clients"`
	Causes    []Count         `json:"causes"`
	Benchmark *Benchmark      `json:"benchmark"`
}

// SessionCard is one row of GET /sessions.
type SessionCard struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	TitleSource   string    `json:"title_source"` // prompt | none
	Client        string    `json:"client"`
	StartedAt     time.Time `json:"started_at"`
	DurationS     float64   `json:"duration_s"`
	Lookups       []string  `json:"lookups"` // verdicts, oldest first
	SearchedAgain int       `json:"searched_again"`
}

// Prompt is one user prompt, shown only with the transcript grant.
type Prompt struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// Result sums up what a look-up returned.
type Result struct {
	Count   int    `json:"count"`
	Unit    string `json:"unit"`
	Summary string `json:"summary"`
}

// NextStep is what the agent did after a look-up.
type NextStep struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// Lookup is one question asked of LeanKG.
type Lookup struct {
	ID           string    `json:"id"`
	At           time.Time `json:"at"`
	Question     string    `json:"question"`
	Action       string    `json:"action"`
	Query        string    `json:"query"`
	Verdict      string    `json:"verdict"`
	VerdictBasis string    `json:"verdict_basis"`
	Result       Result    `json:"result"`
	NextStep     NextStep  `json:"next_step"`
	LatencyMS    int64     `json:"latency_ms"`
	Tokens       int64     `json:"tokens"`
	Freshness    string    `json:"freshness"`
}

// SessionPage is GET /sessions/{id}.
type SessionPage struct {
	Session SessionCard `json:"session"`
	Prompts []Prompt    `json:"prompts"`
	Lookups []Lookup    `json:"lookups"`
	Answer  *string     `json:"answer"`
	Insight []Insight   `json:"insight"`
}

// Insight is one sentence of "what happened in this session": the numbers and
// the look-ups they count. The wording is the app's.
type Insight struct {
	Key        string         `json:"key"` // result | effect | cost | action
	TextValues map[string]any `json:"text_values"`
	LookupIDs  []string       `json:"lookup_ids"`
}

// Fix is what to do about a cause, with the command to copy.
type Fix struct {
	Text    string `json:"text"`
	Command string `json:"command"`
}

// FailedCall is one failed look-up.
type FailedCall struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	At        time.Time `json:"at"`
	Question  string    `json:"question"`
	Client    string    `json:"client"`
	Saw       string    `json:"saw"`
}

// Cause groups the failed look-ups of one kind.
type Cause struct {
	Key         string       `json:"key"`
	Title       string       `json:"title"`
	Explanation string       `json:"explanation"`
	Fix         Fix          `json:"fix"`
	Count       int          `json:"count"`
	Calls       []FailedCall `json:"calls"`
}

// FailureReport is GET /failures.
type FailureReport struct {
	Total  int     `json:"total"`
	Causes []Cause `json:"causes"`
}
