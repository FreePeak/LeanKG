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
	Unknown      int            `json:"unknown"`
	ByClient     map[string]int `json:"by_client"`
	Lookups      []DayLookup    `json:"lookups"` // oldest first
}

// DayLookup is one question asked on a day.
type DayLookup struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Question  string `json:"question"`
	Verdict   string `json:"verdict"`
	Action    string `json:"action"`
	LatencyMS int64  `json:"latency_ms"`
	Judged    bool   `json:"judged"` // counted in Judgement; else it cannot be judged
}

// ClientLookups is one client's share of the window.
type ClientLookups struct {
	Client  string `json:"client"`
	Lookups int    `json:"lookups"`
}

// Metric is one measured figure. Value is null when not measured; a real zero
// is 0. Previous is null unless the whole previous window was recorded.
type Metric struct {
	Group    string   `json:"group"`
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Value    *float64 `json:"value"`
	Unit     string   `json:"unit"` // count | percent | ms | tokens | usd | bytes | days
	Previous *float64 `json:"previous"`
	Basis    string   `json:"basis"` // measured | estimate
	N        int      `json:"n"`
	Method   string   `json:"method"`
	Link     string   `json:"link"`
}

// Share is one bar of a breakdown.
type Share struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
	// Detail is the full recorded text behind a short label.
	Detail string `json:"detail,omitempty"`
}

// ActionStat is one row of the actions table.
type ActionStat struct {
	Action      string  `json:"action"`
	Lookups     int     `json:"lookups"`
	Full        int     `json:"full"`
	Partial     int     `json:"partial"`
	None        int     `json:"none"`
	Unknown     int     `json:"unknown"`
	P50MS       float64 `json:"p50_ms"`
	P95MS       float64 `json:"p95_ms"`
	OutTokens   int64   `json:"out_tokens"`
	TokensSaved int64   `json:"tokens_saved"`
}

// DayMetrics is one day of speed and tokens.
type DayMetrics struct {
	Date        string   `json:"date"`
	P50MS       *float64 `json:"p50_ms"`
	P95MS       *float64 `json:"p95_ms"`
	OutTokens   int64    `json:"out_tokens"`
	TokensSaved int64    `json:"tokens_saved"`
	Sessions    int      `json:"sessions"`
}

// Benchmark is the imported controlled A/B evidence. EnoughRuns says only that
// the runs suffice to conclude anything (3 valid ones per arm per question),
// not that LeanKG won: that is what Rules say, as imported.
type Benchmark struct {
	Date       time.Time    `json:"date"`
	EnoughRuns bool         `json:"enough_runs"`
	Runs       int          `json:"runs"`
	Questions  int          `json:"questions"`
	Note       string       `json:"note"`
	Metrics    []ArmCompare `json:"metrics"`
	Rules      []PassRule   `json:"rules"`
	// Levels is absent when nothing imported carries a difficulty level.
	Levels []BenchLevel `json:"levels,omitempty"`
}

// BenchLevel is one row of the benchmark by difficulty: an imported pass rule
// result of that level, or, without one, the figures of its runs (no verdict).
type BenchLevel struct {
	Level     string `json:"level"`
	Group     string `json:"group,omitempty"`
	Questions int    `json:"questions"`
	// DirectionOnly: too few questions to read more than which way it points.
	DirectionOnly  bool     `json:"direction_only"`
	TokenChangePct *float64 `json:"token_change_pct"`
	Score          *float64 `json:"score"`
	ScoreTarget    *float64 `json:"score_target"`
	Met            *bool    `json:"met"`
}

// PassRule is the imported verdict of the benchmark's pass rule for one group
// of questions.
type PassRule struct {
	Group          string   `json:"group"`
	TokenChangePct float64  `json:"token_change_pct"`
	TargetPct      float64  `json:"target_pct"`
	Score          *float64 `json:"score"`
	ScoreTarget    *float64 `json:"score_target"`
	Met            bool     `json:"met"`
}

// Judgement is the honest total of the look-ups: the judged are those that
// could have been answered in full, the rest cannot be judged.
type Judgement struct {
	Judged      int         `json:"judged"`
	Full        int         `json:"full"`
	Partial     int         `json:"partial"`
	Failed      int         `json:"failed"`
	CannotJudge CannotJudge `json:"cannot_judge"`
}

// CannotJudge keeps the two reasons apart.
type CannotJudge struct {
	BeforeMark int `json:"before_mark"` // recorded without a mark or a body
	NoClaim    int `json:"no_claim"`    // the answer claims no completeness
}

// Usage is GET /overview.
type Usage struct {
	Totals    UsageTotals     `json:"totals"`
	Judgement Judgement       `json:"judgement"`
	Daily     []UsageDay      `json:"daily"`
	Clients   []ClientLookups `json:"clients"`
	Causes    []Count         `json:"causes"`
	Benchmark *Benchmark      `json:"benchmark"`

	Metrics      []Metric           `json:"metrics"`
	Breakdowns   map[string][]Share `json:"breakdowns"`
	Actions      []ActionStat       `json:"actions"`
	DailyMetrics []DayMetrics       `json:"daily_metrics"`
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
	// NoCompare says why there is no comparison with a plain search to ask for.
	NoCompare string `json:"no_compare"`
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
