// The harness index verbs: `leankg harness <subcommand>`. Domain logic lives in
// internal/harnessdocs; these functions only parse flags and print.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/harnessdocs"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// harnessSynopsis is the usage of `leankg harness`, one subcommand per line.
var harnessSynopsis = []string{
	"leankg harness sync [--project DIR] [--dry-run] [--json]",
	"leankg harness list [--harness H] [--kind K]",
	"leankg harness search <query...> [--kind K] [--harness H] [--limit N] (keyword search)",
}

var harnessSubcommands = map[string]verbFunc{
	"sync":   cmdHarnessSync,
	"list":   cmdHarnessList,
	"search": cmdHarnessSearch,
}

func cmdHarness(ctx context.Context, args []string) error {
	if len(args) > 0 {
		if fn, ok := harnessSubcommands[args[0]]; ok {
			return fn(ctx, args[1:])
		}
		fmt.Fprintf(os.Stderr, "leankg harness: unknown subcommand %q\n", args[0])
	}
	fmt.Fprintln(os.Stderr, "usage: "+strings.Join(harnessSynopsis, "\n       "))
	return cliexit.Code(1)
}

func cmdHarnessSync(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("harness sync", flag.ContinueOnError)
	project := flags.String("project", ".", "the project whose files are indexed besides the user-level ones")
	dryRun := flags.Bool("dry-run", false, "report the plan; write nothing")
	jsonOut := flags.Bool("json", false, "print the result as JSON")
	if _, err := parseInterspersed("harness sync", flags, args, 0); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return verbFatal(err)
	}
	res, err := harnessdocs.Sync(ctx, harnessdocs.SyncOptions{Home: home, ProjectDir: *project, DryRun: *dryRun, Wait: true})
	if err != nil {
		return verbFatal(err)
	}
	if *jsonOut {
		return printOrgJSON(res)
	}
	printHarnessSync(res, *dryRun)
	return nil
}

func printHarnessSync(res harnessdocs.SyncResult, dryRun bool) {
	verb := "harness sync"
	if dryRun {
		verb += " (dry run)"
	}
	fmt.Printf("%s: %d paths, %d rows, %d files read, %d upserted, %d deleted, %d skipped\n",
		verb, res.Paths, res.Documents, res.Read, res.Upserted, res.Deleted, len(res.Skipped))
	if res.DeletesWithheld {
		fmt.Println("deletes withheld: a scan failed or found nothing")
	}
	if res.ProjectExcluded {
		fmt.Printf("project %s is excluded: not indexed\n", res.Project)
	}
	for _, group := range []struct {
		name   string
		counts map[string]int
	}{{"by harness", res.ByHarness}, {"by kind", res.ByKind}} {
		parts := []string{}
		for _, k := range slices.Sorted(maps.Keys(group.counts)) {
			parts = append(parts, fmt.Sprintf("%s %d", k, group.counts[k]))
		}
		fmt.Printf("%s: %s\n", group.name, strings.Join(parts, ", "))
	}
	for _, s := range res.Skipped {
		fmt.Printf("skipped %s: %s\n", s.Path, s.Reason)
	}
	fmt.Println(res.Note)
}

func cmdHarnessList(ctx context.Context, args []string) error {
	return harnessRead(ctx, "harness list", args, false)
}

func cmdHarnessSearch(ctx context.Context, args []string) error {
	return harnessRead(ctx, "harness search", args, true)
}

// harnessRead is list and search: the rows the current directory may see,
// filtered, and ranked when search is set.
func harnessRead(ctx context.Context, verb string, args []string, search bool) error {
	flags := flag.NewFlagSet(verb, flag.ContinueOnError)
	harness := flags.String("harness", "", strings.Join(harnessdocs.Harnesses, ", "))
	var kinds stringList
	flags.Var(&kinds, "kind", "keep only this kind ("+strings.Join(harnessdocs.Kinds, ", ")+"); repeatable")
	var limit *int
	maxArgs := 0
	if search {
		limit, maxArgs = flags.Int("limit", memory.RecallLimit, "maximum rows"), -1
	}
	words, err := parseInterspersed(verb, flags, args, maxArgs)
	if err != nil {
		return err
	}
	req := harnessdocs.Request{Kinds: kinds, Harness: *harness, Query: strings.Join(words, " ")}
	if search {
		req.Limit = *limit
		if strings.TrimSpace(req.Query) == "" {
			return cliexit.Usage(errors.New(verb + ": a query is required"))
		}
	}
	if err := req.Validate(); err != nil {
		return cliexit.Usage(err)
	}
	if req.Home, err = os.UserHomeDir(); err != nil {
		return verbFatal(err)
	}
	if req.Dir, err = os.Getwd(); err != nil {
		return verbFatal(err)
	}
	// The deny-list masks what was stored before a pattern was added, as recall does.
	if err := ccmemory.InstallDenyList(memory.GlobalRoot(req.Home)); err != nil {
		fmt.Fprintf(os.Stderr, "deny-list not loaded, reading without it: %v\n", err)
	}
	mem, err := harnessdocs.Open(ctx, req.Home)
	if err != nil {
		return verbFatal(err)
	}
	defer mem.Close()
	read := harnessdocs.List
	if search {
		read = harnessdocs.Search
	}
	rows, err := read(ctx, mem, req)
	if err != nil {
		return verbFatal(err)
	}
	fmt.Println(harnessdocs.DataNote)
	for _, r := range rows {
		fmt.Printf("%s %s %s [%s] %s\n", r.Scope, r.Kind, r.Name, strings.Join(r.Harnesses, ","), r.Path)
		if search && r.Description != "" {
			fmt.Println("    " + r.Description)
		}
	}
	return nil
}

// harnessHookBudget bounds the index refresh of a session start, the same
// share the memory sync gets. The hook's own deadline bounds it further.
const harnessHookBudget = 2 * time.Second

// hookHarnessSync refreshes an existing harness index at session start. It
// skips when another sync runs, prints nothing on success and one line when it
// could not finish, and never fails the hook.
func hookHarnessSync(ctx context.Context, home, dir string, stderr io.Writer) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(stderr, "leankg memory hook: harness sync: panic: %v\n", r)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, harnessHookBudget)
	defer cancel()
	_, err := harnessdocs.Sync(ctx, harnessdocs.SyncOptions{Home: home, ProjectDir: dir, Refresh: true})
	if err != nil && !errors.Is(err, ccmemory.ErrLockHeld) {
		// The error may name a path: write the home as ~.
		fmt.Fprintf(stderr, "leankg memory hook: harness sync: %s\n", memory.Redact(err.Error()))
	}
}
