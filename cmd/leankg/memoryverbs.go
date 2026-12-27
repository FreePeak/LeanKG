// Central agent memory verbs: `leankg memory <subcommand>`. Each subcommand is
// one entry in memorySubcommands. Domain logic lives in internal/ccmemory and
// internal/memory; these functions only parse flags, resolve paths and print.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// withMemoryTelemetry wires the process memory recorder for one memory verb: the
// serve wiring (telemetryRecorder, memory.SetRecorder, closeTelemetry) with the
// caller identity added to ctx on the stdio transport. With capture Off it opens
// nothing, so no recorder and no ledger file. The returned closer detaches the
// recorder and flushes it within telemetryCloseBudget.
func withMemoryTelemetry(ctx context.Context, id telemetry.Identity) (context.Context, func()) {
	return withMemoryTelemetryFlush(ctx, id, closeTelemetry)
}

// withMemoryTelemetryFlush is withMemoryTelemetry with the flush step supplied by
// the caller, so a run with its own deadline can bound the flush by that deadline.
func withMemoryTelemetryFlush(ctx context.Context, id telemetry.Identity, flush func()) (context.Context, func()) {
	cfg, err := telemetry.LoadConfig(telemetry.Home())
	if err == nil && telemetry.EffectiveLevel(cfg, os.Getenv("LEANKG_TELEMETRY")) == telemetry.Off {
		return ctx, func() {}
	}
	memory.SetRecorder(telemetryRecorder(ctx))
	return telemetry.WithIdentity(ctx, id, telemetry.TransportStdio), func() {
		memory.SetRecorder(nil)
		flush()
	}
}

// memorySynopsis is the usage of `leankg memory`, one subcommand per line. The
// main usage and memoryUsage both print it, so each subcommand is listed once.
var memorySynopsis = []string{
	"leankg memory sync [--dry-run] [--rebuild] [--project SLUG] [--json]",
	"leankg memory migrate [--project SLUG] [--dry-run] [--json]",
	"leankg memory restore --into DIR [--project SLUG] [--deleted] [--json]",
	"leankg memory recall <query...> [--scope project|global|all] [--type KIND ...] [--limit N] [--dir DIR] [--json] (keyword search)",
	"leankg memory remember <name> <content...> --type user|feedback|project|reference [--description TEXT] [--scope project|global] [--dir DIR] [--json]",
	"leankg memory supersede <old> <name> <content...> [--type KIND] [--description TEXT] [--scope project|global] [--dir DIR] [--json]",
	"leankg memory forget <name|id> [--scope project|global] [--dir DIR] [--json]",
	"leankg memory hook (SessionStart: reads the hook JSON on stdin; always exits 0)",
}

// memoryUsageText joins memorySynopsis; every line after the first starts with
// indent. The caller writes the indent for the first line.
func memoryUsageText(indent string) string {
	return strings.Join(memorySynopsis, "\n"+indent)
}

// memorySubcommands routes `leankg memory <name>` to its handler.
var memorySubcommands = map[string]verbFunc{
	"sync":    cmdMemorySync,
	"migrate": cmdMemoryMigrate,
	"restore": cmdMemoryRestore,
	"recall":  cmdMemoryRecall,
	"hook":    cmdMemoryHook,

	ccmemory.CommandRemember:  cmdMemoryWrite(ccmemory.CommandRemember, 2),
	ccmemory.CommandSupersede: cmdMemoryWrite(ccmemory.CommandSupersede, 3),
	ccmemory.CommandForget:    cmdMemoryWrite(ccmemory.CommandForget, 1),
}

func cmdMemory(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return memoryUsage()
	}
	fn, ok := memorySubcommands[args[0]]
	if !ok {
		fmt.Fprintf(os.Stderr, "leankg memory: unknown subcommand %q\n", args[0])
		return memoryUsage()
	}
	return fn(ctx, args[1:])
}

func memoryUsage() error {
	fmt.Fprintln(os.Stderr, "usage: "+memoryUsageText("       "))
	return cliexit.Code(1)
}

// cmdMemorySync makes the central cc- banks equal the Claude Code memory files
// under the projects root, compacting them under the same lock. It waits for a
// sync already running, unlike the session hook, which skips.
func cmdMemorySync(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("memory sync", flag.ContinueOnError)
	dryRun := flags.Bool("dry-run", false, "report the plan; write nothing")
	rebuild := flags.Bool("rebuild", false, "delete every cc- row, then sync from scratch; rows of vanished files are archived")
	slug := flags.String("project", "", "limit the sync to this project slug; with --rebuild, forget that project's rows without archiving")
	jsonOut := flags.Bool("json", false, "print the result as JSON")
	if _, err := parseInterspersed("memory sync", flags, args, 0); err != nil {
		return err
	}
	ctx, flush := withMemoryTelemetry(ctx, telemetry.Identity{})
	defer flush()
	home, err := os.UserHomeDir()
	if err != nil {
		return verbFatal(err)
	}
	var res ccmemory.SyncResult
	central, err := runOnCentral(ctx, home, *dryRun, func(mem *memory.Memory) error {
		var err error
		res, err = ccmemory.Sync(ctx, mem, ccmemory.SyncOptions{
			Projects:    claudecode.ProjectsRoot(home),
			CentralRoot: mem.Root(),
			DryRun:      *dryRun,
			Rebuild:     *rebuild,
			WaitForLock: true,
			OnlySlug:    *slug,
		})
		return err
	})
	if err != nil {
		return verbFatal(err)
	}
	res.Root = central
	if *jsonOut {
		return printOrgJSON(res)
	}
	printMemorySyncSummary(res, *dryRun)
	return nil
}

// cmdMemoryMigrate is the one-time import of every Claude Code memory file into
// the central root. It runs the sync apply and then verifies the rows. Exit 0
// when verified, 1 otherwise; a dry run exits 0 after printing the plan.
func cmdMemoryMigrate(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("memory migrate", flag.ContinueOnError)
	slug := flags.String("project", "", "migrate only this project slug")
	dryRun := flags.Bool("dry-run", false, "print the inventory and plan; write nothing")
	jsonOut := flags.Bool("json", false, "print the result as JSON")
	if _, err := parseInterspersed("memory migrate", flags, args, 0); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return verbFatal(err)
	}
	var res ccmemory.MigrateResult
	central, err := runOnCentral(ctx, home, *dryRun, func(mem *memory.Memory) error {
		var err error
		res, err = ccmemory.Migrate(ctx, mem, ccmemory.SyncOptions{
			Projects:    claudecode.ProjectsRoot(home),
			CentralRoot: mem.Root(),
			DryRun:      *dryRun,
			WaitForLock: true,
			OnlySlug:    *slug,
		})
		return err
	})
	if err != nil {
		return verbFatal(err)
	}
	res.Root = central
	if *jsonOut {
		if err := printOrgJSON(res); err != nil {
			return verbFatal(err)
		}
	} else {
		printMigrateSummary(res, *dryRun)
	}
	if *dryRun {
		return nil
	}
	if code := migrateExitCode(res); code != 0 {
		return cliexit.Code(code)
	}
	return nil
}

// cmdMemoryRestore rebuilds Claude Code memory files under --into from the
// central cc- banks, and from the archive bank with --deleted. It only reads the
// central root, so an absent root is an empty scratch root and is never created.
func cmdMemoryRestore(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("memory restore", flag.ContinueOnError)
	into := flags.String("into", "", "directory to write the memory files under (required; never the Claude Code projects directory)")
	slug := flags.String("project", "", "restore only this project slug; the only way to write an isolated project's files")
	deleted := flags.Bool("deleted", false, "also restore rows kept in the archive banks")
	jsonOut := flags.Bool("json", false, "print the counts as JSON")
	if _, err := parseInterspersed("memory restore", flags, args, 0); err != nil {
		return err
	}
	if *into == "" {
		return cliexit.Usage(errors.New("memory restore: --into DIR is required"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return verbFatal(err)
	}
	var res ccmemory.RestoreResult
	if _, err := runOnCentral(ctx, home, true, func(mem *memory.Memory) error {
		var err error
		res, err = ccmemory.Restore(ctx, mem, ccmemory.RestoreOptions{
			Projects: claudecode.ProjectsRoot(home),
			Into:     *into,
			OnlySlug: *slug,
			Deleted:  *deleted,
		})
		return err
	}); err != nil {
		return verbFatal(err)
	}
	if *jsonOut {
		return printOrgJSON(res)
	}
	line := fmt.Sprintf("memory restore: %d written, %d skipped, %d archived-included", res.Written, res.Skipped, res.ArchivedIncluded)
	if res.SkippedIsolated > 0 {
		line += fmt.Sprintf(", %d skipped-isolated", res.SkippedIsolated)
	}
	fmt.Println(line)
	return nil
}

// cmdMemoryRecall ranks the central memories for a query with ccmemory.Recall,
// the function the agent_recall MCP command calls, so the rows match. No
// embedder is wired on this path, so the ranking is keyword (BM25) only.
func cmdMemoryRecall(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("memory recall", flag.ContinueOnError)
	scope := flags.String("scope", "project", "project, global or all")
	var types stringList
	flags.Var(&types, "type", "keep only this kind (user, feedback, project, reference, unknown); repeatable")
	limit := flags.Int("limit", memory.RecallLimit, "maximum rows")
	dir := flags.String("dir", "", "caller repository (default: the current directory)")
	jsonOut := flags.Bool("json", false, "print the result as JSON")
	words, err := parseInterspersed("memory recall", flags, args, -1)
	if err != nil {
		return err
	}
	query := strings.Join(words, " ")
	if strings.TrimSpace(query) == "" {
		return cliexit.Usage(errors.New("memory recall: a query is required"))
	}
	ctx, flush := withMemoryTelemetry(ctx, telemetry.Identity{})
	defer flush()
	home, err := os.UserHomeDir()
	if err != nil {
		return verbFatal(err)
	}
	repo, err := filepath.Abs(*dir) // Abs("") is the working directory
	if err != nil {
		return verbFatal(err)
	}
	// The deny-list is read on every run, so a pattern added after a row was
	// stored masks the recalled text too. A bad file is one stderr line and the
	// recall still runs, as serve does.
	if err := ccmemory.InstallDenyList(memory.GlobalRoot(home)); err != nil {
		fmt.Fprintf(os.Stderr, "deny-list not loaded, recall without it: %v\n", err)
	}
	h := ccmemory.NewHandle(home, nil)
	defer h.Close()
	mem, err := h.Get(ctx)
	if err != nil {
		return verbFatal(err)
	}
	res, err := ccmemory.Recall(ctx, mem, ccmemory.RecallRequest{
		Query:  query,
		Limit:  *limit,
		Scope:  *scope,
		Types:  types,
		Caller: ccmemory.ProjectKey(claudecode.ProjectsRoot(home), repo),
	})
	if err != nil {
		return verbFatal(err)
	}
	if *jsonOut {
		return printOrgJSON(res)
	}
	printRecallText(res)
	return nil
}

func printRecallText(res ccmemory.RecallResult) {
	if res.Count == 0 {
		fmt.Println("recall: no memories match")
		return
	}
	for i, m := range res.Memories {
		project := m.Project
		if project == "" {
			project = "global"
		}
		fmt.Printf("%d. [%s] %s (%s)\n", i+1, m.Kind, m.Name, project)
		if m.Description != "" {
			fmt.Printf("   %s\n", m.Description)
		}
		fmt.Printf("   %s\n", recallPreview(m.Content))
	}
}

// recallPreview is the first non-empty line of content, cut to 120 runes.
func recallPreview(content string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(content), "\n")
	if r := []rune(line); len(r) > 120 {
		return string(r[:120]) + "..."
	}
	return line
}

// cmdMemoryWrite serves remember, forget and supersede, the functions the
// import{action:"memory"} commands call. The command takes at least minWords
// words: its names first, then the content.
func cmdMemoryWrite(command string, minWords int) verbFunc {
	return func(ctx context.Context, args []string) error {
		verb := "memory " + command
		flags := flag.NewFlagSet(verb, flag.ContinueOnError)
		kind := flags.String("type", "", "user, feedback, project or reference")
		description := flags.String("description", "", "one-line summary (default: the first line of the content)")
		scope := flags.String("scope", "", "project or global (default: by type)")
		dir := flags.String("dir", "", "caller repository (default: the current directory)")
		jsonOut := flags.Bool("json", false, "print the result as JSON")
		words, err := parseInterspersed(verb, flags, args, -1)
		if err != nil {
			return err
		}
		if len(words) < minWords || command == ccmemory.CommandForget && len(words) != 1 {
			return cliexit.Usage(errors.New(verb + ": missing or extra arguments; run `leankg memory` for the usage"))
		}
		req := ccmemory.NoteRequest{Type: *kind, Description: *description, Scope: *scope}
		switch command {
		case ccmemory.CommandForget:
			req.Name = words[0]
		case ccmemory.CommandSupersede:
			req.Old, req.Name, req.Content = words[0], words[1], strings.Join(words[2:], " ")
		default:
			req.Name, req.Content = words[0], strings.Join(words[1:], " ")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return verbFatal(err)
		}
		if req.Cwd, err = filepath.Abs(*dir); err != nil {
			return verbFatal(err)
		}
		req.Projects = claudecode.ProjectsRoot(home)
		ctx, flush := withMemoryTelemetry(ctx, telemetry.Identity{})
		defer flush()
		h := ccmemory.NewHandle(home, nil)
		defer h.Close()
		mem, err := h.Create(ctx)
		if err != nil {
			return verbFatal(err)
		}
		res, err := ccmemory.Write(ctx, mem, command, req)
		if err != nil {
			return verbFatal(err)
		}
		if *jsonOut {
			return printOrgJSON(res)
		}
		printMemoryWrite(res)
		return nil
	}
}

func printMemoryWrite(res ccmemory.NoteResult) {
	fmt.Printf("memory %s: %s (%s)\n", res.Command, res.Name, res.ID)
	if res.File != "" {
		fmt.Printf("  file: %s\n", res.File)
	}
	if res.Superseded != "" {
		fmt.Printf("  superseded: %s\n", res.Superseded)
	}
	for _, f := range res.EditFiles {
		fmt.Printf("  hidden from recall; edit or delete the Claude Code file: %s\n", f)
	}
	for _, s := range res.Similar {
		fmt.Printf("  similar: [%s] %s (%s) - %s\n", s.Type, s.Name, s.ID, s.Description)
	}
}

// migrateExitCode maps a migrate result to the process status: 0 when every
// row matches the desired set, 1 otherwise.
func migrateExitCode(res ccmemory.MigrateResult) int {
	if res.Verified {
		return 0
	}
	return 1
}

// runOnCentral opens the central root under home and calls run with it. A dry
// run on an absent root calls run on an empty scratch root instead, so the
// central root is never created. It returns the central root path, which the
// caller reports as the result's root. Compaction is not done here: the sync
// and migrate passes run it under their own lock.
func runOnCentral(ctx context.Context, home string, dryRun bool, run func(*memory.Memory) error) (string, error) {
	central := memory.GlobalRoot(home)
	if _, err := os.Stat(central); dryRun && errors.Is(err, os.ErrNotExist) {
		scratch, err := os.MkdirTemp("", "leankg-memory-dry-run-")
		if err != nil {
			return central, verbFatal(err)
		}
		defer os.RemoveAll(scratch)
		mem, err := memory.Open(ctx, scratch, false)
		if err != nil {
			return central, err
		}
		defer mem.Close()
		return central, run(mem)
	}
	mem, err := memory.Open(ctx, "", true)
	if err != nil {
		return central, err
	}
	defer mem.Close()
	return central, run(mem)
}

func printMemorySyncSummary(res ccmemory.SyncResult, dryRun bool) {
	prefix := "memory sync"
	if dryRun {
		prefix = "memory sync (dry run, nothing written)"
	}
	fmt.Printf("%s: %d documents, %d upserted, %d deleted, %d skipped\n",
		prefix, res.Documents, res.Upserted, res.Deleted, res.Skipped)
	if res.Isolated > 0 {
		fmt.Printf("  isolated: %d documents in isolated banks\n", res.Isolated)
	}
	if res.DeletesWithheld {
		fmt.Println("  WARNING: deletes withheld: a project's memory directory was not found, so its rows were kept (a missing projects root gives the same result). memory sync --rebuild (unscoped) archives them; memory sync --rebuild --project SLUG forgets that project without an archive.")
	}
	if len(res.FailedProjects) > 0 {
		fmt.Printf("  WARNING: scan failed for %s; their rows were kept.\n", strings.Join(res.FailedProjects, ", "))
	}
	for _, b := range res.Banks {
		project := b.Project
		if project == "" {
			project = "global"
		}
		mark := ""
		if b.Isolated {
			mark = " (isolated)"
		}
		fmt.Printf("  %-24s %-24s %d rows%s\n", b.Bank, project, b.Rows, mark)
	}
}

func printMigrateSummary(res ccmemory.MigrateResult, dryRun bool) {
	prefix := "memory migrate"
	if dryRun {
		prefix = "memory migrate (dry run, nothing written)"
	}
	fmt.Println(prefix)
	fmt.Printf("  %-24s %-24s %6s %7s %8s\n", "project", "bank", "files", "global", "skipped")
	for _, p := range res.Projects {
		fmt.Printf("  %-24s %-24s %6d %7d %8d\n", p.Slug, p.Bank, p.Files, p.Global, p.Skipped)
	}
	action := "applied"
	if dryRun {
		action = "planned"
	}
	fmt.Printf("%s: %d documents, %d upserted, %d deleted, %d skipped\n",
		action, res.Documents, res.Upserted, res.Deleted, res.Skipped)
	if res.DeletesWithheld {
		fmt.Println("  WARNING: deletes withheld; the scope holds no memories while central rows exist.")
	}
	if !dryRun {
		if res.Verified {
			fmt.Printf("verification: verified, %d documents match their rows\n", res.Documents)
		} else {
			fmt.Printf("verification: FAILED, %d mismatches\n", len(res.Mismatches))
			for _, m := range res.Mismatches {
				fmt.Printf("  %s %s %s\n", m.Bank, m.DocID, m.Reason)
			}
		}
	}
	fmt.Println("slug to bank:")
	for _, p := range res.Projects {
		fmt.Printf("  %s -> %s\n", p.Slug, p.Bank)
	}
}
