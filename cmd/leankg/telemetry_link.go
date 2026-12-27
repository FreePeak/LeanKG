package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/sessionlink"
	"github.com/FreePeak/LeanKG/internal/sessionlink/all"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// cmdTelemetryLink implements `leankg telemetry link [--older-than 2m]`: one
// linking pass over unlinked calls older than the cutoff. It prints the
// LinkStats as JSON. Transcripts are opened only for consented clients.
func cmdTelemetryLink(ctx context.Context, args []string) error {
	olderThan, err := parseOlderThan(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "usage: leankg telemetry link [--older-than 2m]\n  links captured calls at least this old to their agent transcripts (granted clients only)")
		return nil
	}
	if err != nil {
		return fatalJSON(err)
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return fatalJSON(err)
	}
	home := telemetry.Home()
	// With no ledger there is nothing to link. Do not create one here.
	if _, err := os.Stat(telemetry.DBPath(home)); errors.Is(err, os.ErrNotExist) {
		printJSON(sessionlink.LinkStats{})
		return nil
	}
	if _, err := telemetry.LoadConfig(home); err != nil {
		return fatalJSON(err)
	}
	st, err := telemetry.OpenStore(ctx, home, false)
	if err != nil {
		return fatalJSON(err)
	}
	defer st.Close()
	// The agent stores live under the real user home, never LEANKG_HOME.
	current := func() telemetry.Config {
		cfg, err := telemetry.LoadConfig(home)
		if err != nil {
			return telemetry.Config{Capture: telemetry.Off}
		}
		return cfg
	}
	stats, err := sessionlink.LinkLive(ctx, st, current, userHome, all.Adapters(), time.Now(), olderThan)
	if err != nil {
		return fatalJSON(err)
	}
	printJSON(stats)
	return nil
}

// parseOlderThan reads --older-than (default sessionlink.DefaultOlderThan).
func parseOlderThan(args []string) (time.Duration, error) {
	fs := flag.NewFlagSet("telemetry link", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	d := fs.Duration("older-than", sessionlink.DefaultOlderThan, "link calls at least this old")
	if err := cliexit.Parse(fs, args); err != nil {
		return 0, err
	}
	if *d < 0 {
		return 0, errors.New("telemetry link: --older-than must not be negative")
	}
	return *d, nil
}
