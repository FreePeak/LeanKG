package metrics

// The figures of the overview. Each has one definition here, built on the
// verdicts, signals, memory and evidence calculations of this package.

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

const (
	measured  = "measured"
	estimated = "estimate"
)

// NewMetric is a figure with no previous window.
func NewMetric(group, key, label, unit, link string, value *float64, n int) report.Metric {
	return report.Metric{Group: group, Key: key, Label: label, Unit: unit, Link: link, Value: value, N: n, Basis: measured}
}

// Value wraps a measured number.
func Value[T int | int64 | float64](v T) *float64 {
	f := float64(v)
	return &f
}

// Shares ranks the keys as the bars of a breakdown.
func Shares(keys []string) []report.Share {
	out := []report.Share{}
	for _, c := range countBy(keys) {
		out = append(out, report.Share{Key: c.Key, Label: c.Key, Count: int(c.Count), Share: float64(c.Count) / float64(len(keys))})
	}
	return out
}

// figures computes every windowed metric. recorded false makes all null.
func figures(all []judgedSession, mem []telemetry.MemoryEvent, recorded bool) []report.Metric {
	var lk []judged
	for _, js := range all {
		lk = append(lk, js.lookups...)
	}
	calls := make([]telemetry.CallEvent, 0, len(lk))
	verdicts := map[string]int{}
	var lat []float64
	var again, linked, fellBack, used, returned, guided, followed, failedLinked, abandoned, withBaseline, degraded, low int
	var baseline, trimmed int64
	clients, projects, actions, transports := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, l := range lk {
		c := l.call
		calls = append(calls, c)
		verdicts[l.lookup.Verdict]++
		lat = append(lat, float64(c.LatencyMS))
		if l.lookup.NextStep.Kind == report.NextSearchedAgain {
			again++
		}
		if s := l.signals; s != nil {
			linked++
			used += s.HitsUsed
			returned += s.HitsReturned
			if s.Fallback {
				fellBack++
			}
			if s.FollowedGuide != nil {
				guided++
				if *s.FollowedGuide {
					followed++
				}
			}
			if c.Outcome == telemetry.OutcomeZeroHit || strings.HasPrefix(c.Outcome, telemetry.OutcomeErrorPrefix) {
				failedLinked++
				if s.AbandonedAfter {
					abandoned++
				}
			}
		}
		if c.BaselineMethod != "" && c.BaselineMethod != telemetry.BaselineNone {
			withBaseline++
			baseline += c.BaselineTokens
		}
		trimmed += c.BudgetTrimmedTokens
		switch c.Outcome {
		case telemetry.OutcomeCold, telemetry.OutcomeStale, telemetry.OutcomeDegraded:
			degraded++
		}
		if c.Confidence == "low" {
			low++
		}
		clients[c.ClientName], projects[c.Project], actions[c.Action], transports[c.Transport] = true, true, true, true
	}

	when := func(ok bool, v float64) *float64 {
		if !recorded || !ok {
			return nil
		}
		return &v
	}
	out := []report.Metric{}
	add := func(group, key, label, unit, link string, ok bool, v float64, n int) {
		out = append(out, NewMetric(group, key, label, unit, link, when(ok, v), n))
	}
	count := func(group, key, label, link string, v int) {
		add(group, key, label, "count", link, true, float64(v), v)
	}
	percent := func(group, key, label, link string, part, whole int) {
		add(group, key, label, "percent", link, whole > 0, float64(part)/float64(max(whole, 1))*100, whole)
	}

	count("answers", "lookups", "Look-ups", "sessions", len(lk))
	count("answers", "sessions", "Sessions", "sessions", len(all))
	count("answers", "full", "Answered in full", "sessions?verdict=full", verdicts[report.VerdictFull])
	count("answers", "partial", "Needed a second search", "sessions?verdict=partial", verdicts[report.VerdictPartial])
	count("answers", "none", "Failed", "failures", verdicts[report.VerdictNone])
	count("answers", "unknown", "Not checked", "sessions?verdict=unknown", verdicts[report.VerdictUnknown])
	count("answers", "searched_again", "Searched again", "sessions?searched_again=1", again)
	add("answers", "fell_back", "Fell back to plain search", "count", "sessions", linked > 0, float64(fellBack), linked)
	percent("answers", "results_used", "Results used of results returned", "sessions", used, returned)
	add("answers", "guidance_followed", "Guidance followed", "count", "sessions", guided > 0, float64(followed), guided)
	add("answers", "abandoned", "Abandoned", "count", "sessions", failedLinked > 0, float64(abandoned), failedLinked)
	add("speed", "p50_ms", "Latency p50", "ms", "sessions", len(lk) > 0, percentile(lat, 0.5), len(lk))
	add("speed", "p95_ms", "Latency p95", "ms", "sessions", len(lk) > 0, percentile(lat, 0.95), len(lk))
	add("tokens", "out_tokens", "Tokens returned", "tokens", "sessions", true, float64(sumDelivered(calls)), len(lk))
	add("tokens", "baseline_tokens", "Baseline tokens", "tokens", "sessions", withBaseline > 0, float64(baseline), withBaseline)
	add("tokens", "tokens_saved", "Estimated saving", "tokens", "sessions", withBaseline > 0, float64(sumSaved(calls)), withBaseline)
	out[len(out)-2].Basis, out[len(out)-2].Method = estimated, savedMethod
	out[len(out)-1].Basis, out[len(out)-1].Method = estimated, savedMethod
	add("tokens", "budget_trimmed_tokens", "Cut to fit the token budget", "tokens", "sessions", true, float64(trimmed), len(lk))
	count("usage", "clients", "Clients", "overview#usage", len(clients))
	count("usage", "projects", "Projects", "overview#usage", len(projects))
	count("usage", "actions", "Actions used", "overview#actions", len(actions))
	count("usage", "transports", "Transports", "overview#usage", len(transports))
	percent("quality", "degraded_share", "Cold, stale or degraded", "overview#quality", degraded, len(lk))
	add("quality", "low_confidence", "Low confidence answers", "count", "overview#quality", true, float64(low), len(lk))

	var recalls, hits, written, skipped, replaced, deleted int
	var injected int64
	var ages []float64
	merged := make([]telemetry.MemoryEvent, 0, len(mem))
	for _, m := range mem {
		switch m.Verb {
		case "recall":
			recalls++
			if m.Returned > 0 {
				hits++
				ages = append(ages, float64(m.AgeMedianS)/86400)
			}
		case "inject":
			injected += m.Tokens
		}
		written += m.Written
		skipped += m.Skipped
		replaced += m.Replaced
		deleted += m.Deleted
		m.Banks = "all"
		merged = append(merged, m)
	}
	never := 0.0
	if b := bankStats(merged, ""); len(b) == 1 {
		never = b[0].NeverRecalled * 100
	}
	count("memory", "recalls", "Recalls", "overview#memory", recalls)
	percent("memory", "recall_hit_rate", "Recall hit rate", "overview#memory", hits, recalls)
	count("memory", "written", "Memories written", "overview#memory", written)
	count("memory", "skipped", "Writes skipped", "overview#memory", skipped)
	count("memory", "replaced", "Memories replaced", "overview#memory", replaced)
	count("memory", "deleted", "Memories deleted", "overview#memory", deleted)
	add("memory", "never_recalled", "Never recalled", "percent", "overview#memory", written > 0, never, written)
	out[len(out)-1].Basis, out[len(out)-1].Method = estimated, "1 minus distinct ids returned over rows written"
	add("memory", "median_age", "Median age of recalled memories", "days", "overview#memory", len(ages) > 0, percentile(ages, 0.5), len(ages))
	add("memory", "injected_tokens", "Injected tokens", "tokens", "overview#memory", true, float64(injected), len(mem))
	return out
}

// measureAll fills the metrics, breakdowns, actions, daily figures and the
// benchmark of the overview from the window's judged sessions.
func (v View) measureAll(ctx context.Context, st telemetry.Store, all []judgedSession, out *report.Usage) error {
	f := telemetry.CallFilter{Since: v.Since, Client: v.Client, Project: v.Project}
	mem, err := v.memory(ctx, st, f)
	if err != nil {
		return err
	}
	stats, err := st.Stats(ctx)
	if err != nil {
		return err
	}
	recorded := v.Level.Rank() > 0 || !stats.OldestTS.IsZero()
	out.Metrics = figures(all, mem, recorded)

	days := len(out.Daily)
	prev := v
	prev.Since, prev.Until = v.Since.AddDate(0, 0, -days), v.Since.Add(-time.Nanosecond)
	if !stats.OldestTS.IsZero() && !stats.OldestTS.After(prev.Since) {
		before, err := prev.sessions(ctx, st, "")
		if err != nil {
			return err
		}
		pf := f
		pf.Since, pf.Until = prev.Since, prev.Until
		pm, err := v.memory(ctx, st, pf)
		if err != nil {
			return err
		}
		for i, m := range figures(before, pm, true) {
			out.Metrics[i].Previous = m.Value
		}
	}

	var lk []judged
	for _, js := range all {
		lk = append(lk, js.lookups...)
	}
	keys := map[string][]string{}
	for _, name := range []string{"by_client", "by_project", "by_action", "by_transport", "rung", "confidence",
		"freshness", "outcome_reason", "error_code", "correlation", "link_status", "by_bank", "memory_verb"} {
		keys[name] = nil
	}
	put := func(name, key string) {
		if key != "" {
			keys[name] = append(keys[name], key)
		}
	}
	byAction := map[string][]judged{}
	folders := map[string]string{}
	reasons := map[string]string{} // short key -> one full text
	byDay := map[string][]judged{}
	for _, js := range all {
		for _, l := range js.lookups {
			c := l.call
			put("by_client", c.ClientName)
			if c.Project != "" {
				put("by_project", filepath.Base(c.Project))
				folders[filepath.Base(c.Project)] = c.Project
			}
			put("by_action", l.lookup.Action)
			put("by_transport", c.Transport)
			put("rung", c.Rung)
			put("confidence", c.Confidence)
			put("freshness", c.Freshness)
			if key := reasonKey(c); key != "" {
				put("outcome_reason", key)
				reasons[key] = c.OutcomeReason
			}
			put("error_code", c.ErrorCode)
			put("correlation", c.Correlation)
			link := js.s.LinkStatus
			if link == "" {
				link = "none"
			}
			put("link_status", link)
			byAction[l.lookup.Action] = append(byAction[l.lookup.Action], l)
			byDay[dayKey(c.TS)] = append(byDay[dayKey(c.TS)], l)
		}
	}
	for _, m := range mem {
		for _, b := range splitBanks(m.Banks) {
			put("by_bank", b)
		}
		put("memory_verb", m.Verb)
	}
	out.Breakdowns = map[string][]report.Share{}
	for name, k := range keys {
		out.Breakdowns[name] = Shares(k)
	}
	for i, s := range out.Breakdowns["by_project"] {
		out.Breakdowns["by_project"][i].Label, out.Breakdowns["by_project"][i].Detail = ProjectName(folders[s.Key]), folders[s.Key]
	}
	for i, s := range out.Breakdowns["outcome_reason"] {
		out.Breakdowns["outcome_reason"][i].Label, out.Breakdowns["outcome_reason"][i].Detail = reasonLabel(s.Key), reasons[s.Key]
	}

	out.Actions = []report.ActionStat{}
	for action, ls := range byAction {
		a := report.ActionStat{Action: action, Lookups: len(ls)}
		var lat []float64
		for _, l := range ls {
			lat = append(lat, float64(l.call.LatencyMS))
			a.OutTokens += l.call.OutTokensPost
			a.TokensSaved += l.call.TokensSaved
			switch l.lookup.Verdict {
			case report.VerdictFull:
				a.Full++
			case report.VerdictPartial:
				a.Partial++
			case report.VerdictNone:
				a.None++
			default:
				a.Unknown++
			}
		}
		a.P50MS, a.P95MS = percentile(lat, 0.5), percentile(lat, 0.95)
		out.Actions = append(out.Actions, a)
	}
	sort.Slice(out.Actions, func(i, j int) bool {
		if out.Actions[i].Lookups != out.Actions[j].Lookups {
			return out.Actions[i].Lookups > out.Actions[j].Lookups
		}
		return out.Actions[i].Action < out.Actions[j].Action
	})

	out.DailyMetrics = []report.DayMetrics{}
	for _, d := range out.Daily {
		m := report.DayMetrics{Date: d.Date}
		var lat []float64
		sessions := map[string]bool{}
		for _, l := range byDay[d.Date] {
			lat = append(lat, float64(l.call.LatencyMS))
			m.OutTokens += l.call.OutTokensPost
			m.TokensSaved += l.call.TokensSaved
			sessions[l.call.SessionID] = true
		}
		if len(lat) > 0 {
			m.P50MS, m.P95MS = Value(percentile(lat, 0.5)), Value(percentile(lat, 0.95))
		}
		m.Sessions = len(sessions)
		out.DailyMetrics = append(out.DailyMetrics, m)
	}

	runs, err := st.ABRuns(ctx)
	if err != nil {
		return err
	}
	var count *float64
	if len(runs) > 0 {
		ev, err := Evidence(ctx, st, Options{}, nil)
		if err != nil {
			return err
		}
		b := &report.Benchmark{Runs: ev.ControlledRuns, EnoughRuns: ev.ControlledValid, Note: ev.ControlledNote,
			Metrics: ev.Controlled, Rules: []report.PassRule{}}
		paired := pairedRuns(runs)
		questions := map[string]bool{}
		for _, r := range paired {
			questions[r.Task] = true
		}
		b.Questions = len(questions)
		// Too few runs to conclude is said, not hidden: the figures still show.
		if !ev.ControlledValid && len(paired) > 0 {
			b.Metrics = controlledPanel(paired)
		}
		rules, err := st.ABRules(ctx)
		if err != nil {
			return err
		}
		b.Levels = benchLevels(runs, rules)
		for _, r := range rules {
			if r.Level != "" {
				continue
			}
			b.Rules = append(b.Rules, report.PassRule{Group: r.Group, TokenChangePct: r.TokenChangePct, TargetPct: r.TargetPct,
				Score: r.Score, ScoreTarget: r.ScoreTarget, Met: r.Met})
		}
		for _, r := range runs {
			if r.ImportedAt.After(b.Date) {
				b.Date = r.ImportedAt
			}
		}
		out.Benchmark, count = b, Value(ev.ControlledRuns)
	}
	bm := NewMetric("benchmark", "benchmark_runs", "Valid benchmark runs", "count", "overview#benchmark", count, 0)
	if out.Benchmark != nil {
		bm.N = out.Benchmark.Runs
	} else {
		bm.Method = "import runs with: leankg telemetry import-ab <dir>"
	}
	out.Metrics = append(out.Metrics, bm)
	return nil
}
