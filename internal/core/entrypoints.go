package core

// query action "entrypoints": what a framework is told to call, as the index
// holds it (internal/index/tsentry.go).

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/store"
)

const actionEntrypoints = "entrypoints"

// entrypointLimit is the entries listed without a limit.
const entrypointLimit = 50

type entrypointArgs struct {
	envelopeArgs
	Kind string `json:"kind"`
}

func (e *Engine) queryEntrypoints(ctx context.Context, req QueryRequest, a entrypointArgs) (map[string]any, error) {
	if a.Kind != "" && !slices.Contains(index.EntryKinds, a.Kind) {
		return nil, errs.NewError(errs.InvalidParam, fmt.Sprintf("unknown kind %q", a.Kind), "use one of "+strings.Join(index.EntryKinds, ", "))
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	have, otherLanguages := make(map[string]bool, len(records)), false
	for _, f := range records {
		have[f.Path] = true
		switch lang, _ := langs.ExtLanguage(path.Ext(f.Path)); lang {
		case "", langs.TypeScript, langs.TSX, langs.JavaScript, langs.JSX, langs.Markdown, langs.SQL, langs.Cypher, langs.GLSL, langs.HLSL:
		default: // code whose registrations are not read
			otherLanguages = otherLanguages || !isTestPath(f.Path)
		}
	}
	report, err := index.ReadEntryPoints(ctx, e.st, have, index.RepoReader(e.projectDir), isTestPath)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(req.Query)
	points, tests, unresolved := []index.EntryPoint{}, 0, 0
	for _, p := range report.Points {
		if a.Kind != "" && p.Kind != a.Kind ||
			needle != "" && !strings.Contains(strings.ToLower(p.Label+"\n"+p.File+"\n"+p.Handler+"\n"+p.HandlerFile), needle) {
			continue
		}
		if a.Scope != "all" && isTestPath(p.File) {
			tests++
			continue
		}
		if p.Unresolved || p.Open != "" {
			unresolved++
		}
		points = append(points, p)
	}
	limit := req.Limit
	if limit <= 0 {
		limit = entrypointLimit
	}
	notParsed, err := e.scriptsNotParsed(ctx)
	if err != nil {
		return nil, err
	}
	resp := map[string]any{"total": len(points), "truncated": len(points) > limit, "unresolved": unresolved,
		"tests_left_out": tests, "not_read": report.NotRead, "unproven_receivers": report.Unproven,
		"mounts_not_joined": report.Mounted, "files_not_parsed": notParsed, "other_languages": otherLanguages,
		"files_not_read": report.Failed, "timers_not_judged": report.Timers, "forms_not_read": report.Seen}
	points = points[:min(limit, len(points))]
	resp["entrypoints"] = points
	changed := e.changedFiles(ctx)
	if slices.ContainsFunc(points, func(p index.EntryPoint) bool {
		_, dirty := slices.BinarySearch(changed, p.File)
		return dirty
	}) {
		stampWorktree(resp, changed)
		defer demoteFreshness(resp)
	}
	return e.stampProvenance(ctx, resp, "graph", "registrations read at index time")
}

// scriptsNotParsed counts the TypeScript and JavaScript files the index holds
// in part or not at all.
func (e *Engine) scriptsNotParsed(ctx context.Context) (int, error) {
	partial, err := index.PartialFiles(ctx, e.st)
	if err != nil {
		return 0, err
	}
	unparsed, err := index.Unparsed(ctx, e.st)
	if err != nil {
		return 0, err
	}
	all := append(partial, unparsed...)
	slices.Sort(all)
	return len(slices.DeleteFunc(slices.Compact(all), func(f string) bool { return !index.IsScriptPath(f) })), nil
}

func (e *Engine) compactEntrypoints(ctx context.Context, req QueryRequest) (string, map[string]any, error) {
	req.Format = FormatCompact
	resp, err := e.Query(ctx, req)
	if err != nil {
		return "", resp, err
	}
	points, _ := resp["entrypoints"].([]index.EntryPoint)
	lines := make([]string, len(points))
	for i, p := range points {
		var line answerText
		line.line("%s", entryLine(p))
		lines[i] = line.String()
	}
	kept, dropped := fitLines(lines, 3*stateRoom, req.Style.maxBytes)
	total, _ := resp["total"].(int)
	var cut []string
	if dropped {
		full := 3 * stateRoom
		for i, l := range lines {
			full += len(l)
			if i >= len(kept) {
				req.Style.leave(len(l))
			}
		}
		cut = append(cut, req.Style.tokenBudget(full))
		resp["truncated"] = true
	}
	if total > len(points) {
		cut = append(cut, req.Style.limit(total))
	}
	return strings.Join(kept, "") + entryState(resp, req.Style, cut), resp, nil
}

// entryLine is "kind label file:line handler".
func entryLine(p index.EntryPoint) string {
	short := func(qn string) string { return strings.TrimPrefix(qn, p.File+"::") }
	var handler string
	switch {
	case p.Open != "":
		handler = "unresolved: " + p.Open
	case p.Inline && p.HandlerFile != "" && p.HandlerFile != p.File:
		handler = fmt.Sprintf("%s:%d inline", p.HandlerFile, p.HandlerLine)
	case p.Inline && p.Handler != "":
		handler = "inline in " + short(p.Handler)
	case p.Inline:
		handler = "inline"
	default:
		handler = short(p.Handler)
	}
	line := fmt.Sprintf("%s %s %s:%d %s", p.Kind, p.Label, p.File, p.Line, handler)
	if p.HandlerFile == p.File && p.HandlerLine != p.Line && !(p.Inline && p.HandlerFile != p.File) {
		line += fmt.Sprintf(" at :%d", p.HandlerLine)
	}
	if p.Unresolved {
		line += " (unresolved)"
	}
	return line
}

// entryState is the state line of an entry point list. The list is complete
// only for the registration forms that are read, so it never says more.
func entryState(resp map[string]any, style CompactStyle, cut []string) string {
	count := func(key, one, many string) string {
		switch n, _ := resp[key].(int); n {
		case 0:
			return ""
		case 1:
			return "1 " + one
		default:
			return fmt.Sprintf("%d %s", n, many)
		}
	}
	var open []string
	add := func(s string) {
		if s != "" {
			open = append(open, s)
		}
	}
	if names := Strings(resp["not_read"]); len(names) > 0 {
		add(strings.Join(names, " and ") + " not read")
	}
	add(count("unproven_receivers", "route-like call on an unproven receiver", "route-like calls on unproven receivers"))
	if forms := Strings(resp["forms_not_read"]); len(forms) > 0 {
		add("seen, not read: " + strings.Join(forms, ", "))
	}
	add(count("files_not_parsed", "file not parsed whole", "files not parsed whole"))
	add(count("files_not_read", "file not read whole for entry points", "files not read whole for entry points"))
	if resp["mounts_not_joined"] == true {
		add("mount prefixes of other files not joined")
	}
	if resp["other_languages"] == true {
		add("only TypeScript and JavaScript are read")
	}
	index := answerIndex(resp)
	// An index without an element is none, as after a first run that failed.
	if resp["freshness"] == store.FreshnessCold {
		open = []string{"nothing is indexed"}
		index = indexBehind
	}
	var words []string
	if len(cut) > 0 {
		words = append(words, "cut ("+strings.Join(cut, " and ")+" for all)")
	}
	switch {
	case len(open) > 0:
		words = append(words, stateUnverified+": "+strings.Join(open, ", "))
	case index != indexFresh:
		words = append(words, stateUnverified)
	case len(words) == 0:
		words = append(words, stateComplete+" for known forms")
	}
	// One interval that may end does not make the list unverified.
	if s := count("timers_not_judged", "timer not judged", "timers not judged"); s != "" {
		words = append(words, s)
	}
	if n, _ := resp["unresolved"].(int); n > 0 {
		words = append(words, fmt.Sprintf("unresolved=%d", n))
	}
	if n, _ := resp["tests_left_out"].(int); n > 0 {
		words = append(words, fmt.Sprintf("%d in tests left out", n))
	}
	return "-- " + state(words, "", index, style) + "\n"
}
