package metrics

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/FreePeak/LeanKG/internal/sessionlink"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// View is the window and the grants every usage route shares.
type View struct {
	Since   time.Time // inclusive start of the window
	Until   time.Time // zero = now
	Level   telemetry.Level
	Client  string
	Kind    string // KindAgents or KindScripts; "" is all
	Project string
	Now     time.Time
	Granted func(client string) bool // transcript grant; nil grants nobody
	// NoCompare says why a look-up of a session page cannot be compared, ""
	// when it can; nil says nothing.
	NoCompare func(telemetry.CallEvent) string
}

// WindowStart is the start of a window of days calendar days ending today.
func WindowStart(days int, now time.Time) time.Time {
	return dayStart(now).AddDate(0, 0, 1-days)
}

func (v View) granted(client string) bool { return v.Granted != nil && v.Granted(client) }

type judged struct {
	call    telemetry.CallEvent
	lookup  report.Lookup
	cause   string
	signals *report.Signals // nil without a transcript window
}

type judgedSession struct {
	s       telemetry.Session
	lookups []judged
	windows []sessionlink.Window // of the granted, linked calls
}

// sessions judges every look-up of the window, grouped by session, newest
// session first. id narrows to one session.
func (v View) sessions(ctx context.Context, st telemetry.Store, id string) ([]judgedSession, error) {
	// Clients are grouped after reading, so the store cannot filter on them.
	f := telemetry.CallFilter{Since: v.Since, Until: v.Until, Project: v.Project, SessionID: id}
	calls, err := toolCalls(ctx, st, f)
	if err != nil {
		return nil, err
	}
	rows, err := st.Sessions(ctx, telemetry.CallFilter{Project: v.Project})
	if err != nil {
		return nil, err
	}
	sortCalls(calls)
	by := map[string][]telemetry.CallEvent{}
	for _, c := range calls {
		c.ClientName = ClientGroup(c.ClientName)
		if IsLookup(c) && v.shows(c.ClientName) {
			by[c.SessionID] = append(by[c.SessionID], c)
		}
	}
	out := []judgedSession{}
	for _, s := range sessionsWithCalls(rows, by) {
		cs := by[s.ID]
		s.ClientName = ClientGroup(s.ClientName)
		if len(cs) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		js := judgedSession{s: s}
		links := map[string]telemetry.SessionLink{}
		if v.granted(s.ClientName) {
			ls, err := st.Links(ctx, s.ID)
			if err != nil {
				return nil, err
			}
			links = linksByCall(ls)
		}
		for i, c := range cs {
			var w *sessionlink.Window
			if l, ok := links[c.ID]; ok {
				if win, ok := decodeWindow(l.Window); ok {
					w = &win
					js.windows = append(js.windows, win)
				}
			}
			js.lookups = append(js.lookups, v.judge(c, w, cs[i+1:]))
		}
		out = append(out, js)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].lookups[0].call.TS, out[j].lookups[0].call.TS
		if !a.Equal(b) {
			return a.After(b)
		}
		return out[i].s.ID < out[j].s.ID
	})
	return out, nil
}

func (v View) judge(c telemetry.CallEvent, w *sessionlink.Window, later []telemetry.CallEvent) judged {
	a := readAnswer(c)
	next := nextStep(c, a, w, later)
	verdictName, basis := verdict(c, a, next)
	action, query := CallArgs(c)
	res := report.Result{Count: max(a.count, 0), Unit: a.unit}
	res.Summary = fmt.Sprintf("%d %s", res.Count, res.Unit)
	if res.Count == 1 {
		res.Summary = "1 " + strings.TrimSuffix(res.Unit, "s")
	}
	if !a.known && c.Hits == 0 {
		res.Summary = "not recorded"
	}
	why := cause(c, a)
	if why != "" {
		res.Count, res.Summary = 0, causeText[why].Title
	}
	var signals *report.Signals
	if w != nil {
		sig := SignalsFor(seenCall(c, a), *w)
		signals = &sig
	}
	return judged{call: c, cause: why, signals: signals, lookup: report.Lookup{
		ID: c.ID, At: c.TS, Question: Question(action, query), Action: action, Query: query,
		Verdict: verdictName, VerdictBasis: basis, Result: res, NextStep: next,
		LatencyMS: c.LatencyMS, Tokens: c.OutTokensPost, Freshness: c.Freshness,
	}}
}

const titleRunes = 80

// shown is the look-up as the sessions pages show it. What the overview does
// not count as judged cannot be judged here either: count decides for both.
func (l judged) shown() report.Lookup {
	look := l.lookup
	if !count(&report.Judgement{}, l) {
		look.Verdict, look.VerdictBasis = report.VerdictUnknown, report.BasisNone
	}
	return look
}

func (js judgedSession) card() report.SessionCard {
	first, last := js.lookups[0].call.TS, js.lookups[len(js.lookups)-1].call.TS
	card := report.SessionCard{
		ID: js.s.ID, TitleSource: "none", Client: js.s.ClientName, StartedAt: first,
		DurationS: last.Sub(first).Seconds(), Lookups: make([]string, 0, len(js.lookups)),
	}
	for _, l := range js.lookups {
		card.Lookups = append(card.Lookups, l.shown().Verdict)
		if l.lookup.NextStep.Kind == report.NextSearchedAgain {
			card.SearchedAgain++
		}
	}
	// windows exist only for granted clients.
	for _, w := range js.windows {
		if line, _, _ := strings.Cut(strings.TrimSpace(w.Prompt), "\n"); line != "" {
			if utf8.RuneCountInString(line) > titleRunes {
				line = string([]rune(line)[:titleRunes]) + "..."
			}
			card.Title, card.TitleSource = line, "prompt"
			break
		}
	}
	return card
}

// Cards is GET /sessions: after is the id of the last row the caller has; day
// (YYYY-MM-DD, local, "" = any) keeps the sessions that asked something then.
func Cards(ctx context.Context, st telemetry.Store, v View, day, after string, limit int) ([]report.SessionCard, error) {
	all, err := v.sessions(ctx, st, "")
	if err != nil {
		return nil, err
	}
	if day != "" {
		all = slices.DeleteFunc(all, func(js judgedSession) bool {
			return !slices.ContainsFunc(js.lookups, func(l judged) bool { return dayKey(l.call.TS) == day })
		})
	}
	if after != "" {
		i := slices.IndexFunc(all, func(js judgedSession) bool { return js.s.ID == after })
		if i < 0 {
			return []report.SessionCard{}, nil
		}
		all = all[i+1:]
	}
	out := []report.SessionCard{}
	for _, js := range all[:min(limit, len(all))] {
		out = append(out, js.card())
	}
	return out, nil
}

// Page is GET /sessions/{id}; ok false when the window holds no look-up of it.
func Page(ctx context.Context, st telemetry.Store, v View, id string) (report.SessionPage, bool, error) {
	all, err := v.sessions(ctx, st, id)
	if err != nil || len(all) == 0 {
		return report.SessionPage{}, false, err
	}
	js := all[0]
	p := report.SessionPage{Session: js.card(), Insight: js.insight(), Prompts: []report.Prompt{}, Lookups: []report.Lookup{}}
	for _, l := range js.lookups {
		if v.NoCompare != nil {
			l.lookup.NoCompare = v.NoCompare(l.call)
		}
		p.Lookups = append(p.Lookups, l.shown())
	}
	seen := map[string]bool{}
	for _, w := range js.windows {
		if w.Prompt != "" && !seen[w.Prompt] {
			seen[w.Prompt] = true
			at := p.Session.StartedAt
			if w.Matched != nil {
				at = w.Matched.TS
			}
			p.Prompts = append(p.Prompts, report.Prompt{At: at, Text: w.Prompt})
		}
		for _, t := range w.After {
			if t.Role == "user" {
				break
			}
			if t.Role == "assistant" && t.Text != "" {
				text := t.Text
				p.Answer = &text
			}
		}
	}
	return p, true, nil
}

var causeText = map[string]report.Cause{
	"not_found": {Title: "Nothing found", Explanation: "No indexed element matched the question.",
		Fix: report.Fix{Text: "Re-index the project, then ask again with the exact name.", Command: "leankg index"}},
	"not_indexed": {Title: "Project not indexed", Explanation: "The index held no elements when the question arrived.",
		Fix: report.Fix{Text: "Index the project.", Command: "leankg index"}},
	"refused": {Title: "Refused", Explanation: "The server declined the call: permission, authentication or a path outside the project.",
		Fix: report.Fix{Text: "Check the token and the path.", Command: "leankg auth token list"}},
	"timeout": {Title: "Timed out", Explanation: "The answer did not arrive in time.",
		Fix: report.Fix{Text: "Ask a narrower question and check the index state.", Command: "leankg status"}},
	"error": {Title: "Error", Explanation: "The call ended with an error.",
		Fix: report.Fix{Text: "Read what the caller saw and check the server.", Command: "leankg status"}},
}

// causeCalls bounds the calls listed under one cause; Count stays exact.
const causeCalls = 50

// Causes is GET /failures: the look-ups whose verdict is none.
func Causes(ctx context.Context, st telemetry.Store, v View) (report.FailureReport, error) {
	all, err := v.sessions(ctx, st, "")
	if err != nil {
		return report.FailureReport{}, err
	}
	var failed []judged
	for _, js := range all {
		for _, l := range js.lookups {
			if l.cause != "" {
				failed = append(failed, l)
			}
		}
	}
	sort.SliceStable(failed, func(i, j int) bool { return failed[i].call.TS.After(failed[j].call.TS) })
	by := map[string]*report.Cause{}
	for _, l := range failed {
		c := by[l.cause]
		if c == nil {
			t := causeText[l.cause]
			t.Key, t.Calls = l.cause, []report.FailedCall{}
			c, by[l.cause] = &t, &t
		}
		c.Count++
		if len(c.Calls) < causeCalls {
			saw := l.call.OutcomeReason
			if saw == "" {
				saw = l.call.Outcome
			}
			c.Calls = append(c.Calls, report.FailedCall{ID: l.call.ID, SessionID: l.call.SessionID, At: l.call.TS,
				Question: l.lookup.Question, Client: l.call.ClientName, Saw: saw})
		}
	}
	out := report.FailureReport{Total: len(failed), Causes: []report.Cause{}}
	for _, c := range by {
		out.Causes = append(out.Causes, *c)
	}
	sort.Slice(out.Causes, func(i, j int) bool {
		if out.Causes[i].Count != out.Causes[j].Count {
			return out.Causes[i].Count > out.Causes[j].Count
		}
		return out.Causes[i].Key < out.Causes[j].Key
	})
	return out, nil
}

// Totals is GET /overview.
func Totals(ctx context.Context, st telemetry.Store, v View) (report.Usage, error) {
	all, err := v.sessions(ctx, st, "")
	if err != nil {
		return report.Usage{}, err
	}
	out := report.Usage{Daily: []report.UsageDay{}, Clients: []report.ClientLookups{}, Causes: []report.Count{}}
	index := map[string]int{}
	for d := dayStart(v.Since); !d.After(dayStart(v.Now)); d = d.AddDate(0, 0, 1) {
		index[dayKey(d)] = len(out.Daily)
		out.Daily = append(out.Daily, report.UsageDay{Date: dayKey(d), ByClient: map[string]int{}, Lookups: []report.DayLookup{}})
	}
	clients, causes := []string{}, []string{}
	var asked []judged
	for _, js := range all {
		asked = append(asked, js.lookups...)
	}
	sort.SliceStable(asked, func(i, j int) bool { return asked[i].call.TS.Before(asked[j].call.TS) })
	for _, l := range asked {
		out.Totals.Lookups++
		isJudged := count(&out.Judgement, l)
		clients = append(clients, l.call.ClientName)
		var day report.UsageDay
		i, ok := index[dayKey(l.call.TS)]
		if ok {
			day = out.Daily[i]
			day.ByClient[l.call.ClientName]++
			day.Lookups = append(day.Lookups, report.DayLookup{ID: l.call.ID, SessionID: l.call.SessionID, Question: l.lookup.Question, Verdict: l.lookup.Verdict,
				Action: l.lookup.Action, LatencyMS: l.lookup.LatencyMS, Judged: isJudged})
		}
		switch l.lookup.Verdict {
		case report.VerdictNone:
			out.Totals.Failed++
			day.Failed++
			causes = append(causes, l.cause)
		case report.VerdictPartial:
			out.Totals.SecondSearch++
			day.SecondSearch++
		case report.VerdictFull:
			out.Totals.FirstTime++
			day.FirstTime++
		default:
			out.Totals.Unknown++
			day.Unknown++
		}
		if ok {
			out.Daily[i] = day
		}
	}
	for _, c := range countBy(clients) {
		out.Clients = append(out.Clients, report.ClientLookups{Client: c.Key, Lookups: int(c.Count)})
	}
	out.Causes = append(out.Causes, countBy(causes)...)
	if err := v.measureAll(ctx, st, all, &out); err != nil {
		return report.Usage{}, err
	}
	return out, nil
}
