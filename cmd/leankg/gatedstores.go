package main

// Which stores of a home have accounts on, as the usage ledger remembers them
// (internal/telemetry/gated.go): noting one, asking whether one closes the
// usage data, and `leankg telemetry accounts`.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

func init() {
	// Accounts switched on by any verb or listener of this program are
	// remembered at once, so a ledger is made if the home has none.
	auth.OnAccounts = func(ctx context.Context, st auth.Store) {
		rememberGated(context.WithoutCancel(ctx), st, true)
	}
}

// rememberGated notes in the usage ledger that st has accounts on, when it has,
// and completes the ledger's first check of its projects. Without create, a
// home that has no ledger is left without one.
func rememberGated(ctx context.Context, st auth.Store, create bool) {
	led, err := openGatedLedger(ctx, telemetry.Home(), create)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		defer led.Close()
		err = remember(ctx, led, st)
	}
	if err != nil {
		log.Printf("usage ledger: could not note the stores with accounts on, so a dashboard without accounts may show usage data: %v", err)
	}
}

func remember(ctx context.Context, led *telemetry.SQLiteStore, st auth.Store) error {
	file, ok := st.(interface {
		Path() string
		Engine() string
	})
	if !ok || file.Engine() != store.EngineSQLite {
		return nil
	}
	on, err := auth.AccountsOn(ctx, st)
	if err != nil || !on {
		return err
	}
	path, err := filepath.Abs(file.Path())
	if err != nil {
		return err
	}
	return led.RememberGated(ctx, path)
}

// storeAccounts reports whether the SQLite store file at path has accounts on.
// A file that is missing or cannot be read is an error.
func storeAccounts(ctx context.Context, path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		return false, err
	}
	st, err := openStoreWith(ctx, ".", store.EngineSQLite, path, store.RO)
	if err != nil {
		return false, err
	}
	defer st.Close()
	return auth.AccountsOn(ctx, st)
}

// accountStores is those with accounts on among the shared store and the stores
// of dirs, in either layout: the one check of a ledger from before it
// remembered them. A store that cannot be read is not known to have any.
func accountStores(ctx context.Context, dirs []string) []string {
	paths := []string{store.DefaultDBPath()}
	for _, dir := range dirs {
		paths = append(paths, store.SQLitePath(dir), filepath.Join(dir, ".leankg", "leankg.db"))
	}
	slices.Sort(paths)
	var out []string
	for _, path := range slices.Compact(paths) {
		on, err := storeAccounts(ctx, path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("usage ledger: %s cannot be read, so it is not remembered as a store with accounts: %v", path, err)
		}
		if abs, err := filepath.Abs(path); on && err == nil {
			out = append(out, abs)
		}
	}
	return out
}

// openGatedLedger opens the ledger of home with its remembered stores
// complete. Without create, a home without a ledger gives an error wrapping
// os.ErrNotExist.
func openGatedLedger(ctx context.Context, home string, create bool) (*telemetry.SQLiteStore, error) {
	open := telemetry.OpenExisting
	if create {
		open = func(ctx context.Context, home string) (*telemetry.SQLiteStore, error) {
			return telemetry.OpenSQLite(ctx, telemetry.DBPath(home), false)
		}
	}
	led, err := open(ctx, home)
	if err != nil {
		return nil, err
	}
	if err := led.ScanGated(ctx, accountStores); err != nil {
		_ = led.Close()
		return nil, err
	}
	return led, nil
}

// closedBy names the remembered store that closes the usage data to anonymous
// callers, or "". With an error, path names what cannot be read: a remembered
// store, or the ledger. A remembered store that reads with accounts off is
// forgotten; a store that was never remembered is not looked at.
func closedBy(ctx context.Context) (path string, err error) {
	ledger := telemetry.DBPath(telemetry.Home())
	led, err := openGatedLedger(ctx, telemetry.Home(), false)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return ledger, err
	}
	defer led.Close()
	stores, err := led.GatedStores(ctx)
	if err != nil {
		return ledger, err
	}
	// Accounts found on win over a store that cannot be read.
	for _, g := range stores {
		on, readErr := storeAccounts(ctx, g.Path)
		switch {
		case readErr != nil:
			// Not wrapped as it is: a missing store is not a missing ledger.
			path, err = g.Path, fmt.Errorf("a store that had accounts: %v", readErr)
		case on:
			return g.Path, nil
		default:
			if ferr := led.ForgetGated(ctx, g.Path); ferr != nil {
				log.Printf("usage ledger: %v", ferr)
			}
		}
	}
	return path, err
}

// gatedState is one row of `leankg telemetry accounts`.
type gatedState struct {
	Path      string    `json:"path"`
	FirstSeen time.Time `json:"first_seen"`
	State     string    `json:"state"`
}

// telemetryAccounts is `leankg telemetry accounts`: it lists the stores the
// ledger remembers with accounts on, or forgets one. It refuses to forget a
// store that reads with accounts on.
func telemetryAccounts(ctx context.Context, forget string, asJSON bool, out io.Writer) error {
	var stores []telemetry.GatedStore
	led, err := openGatedLedger(ctx, telemetry.Home(), false)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		defer led.Close()
		if stores, err = led.GatedStores(ctx); err != nil {
			return err
		}
	}
	if forget != "" {
		path, err := filepath.Abs(forget)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(stores, func(g telemetry.GatedStore) bool { return g.Path == path }) {
			return fmt.Errorf("telemetry accounts: %s is not a remembered store", path)
		}
		if on, err := storeAccounts(ctx, path); err == nil && on {
			return fmt.Errorf("telemetry accounts: %s can be read and has accounts on, so it stays remembered", path)
		}
		if err := led.ForgetGated(ctx, path); err != nil {
			return err
		}
		fmt.Fprintf(out, "forgot %s\n", path)
		return nil
	}
	rows := []gatedState{}
	for _, g := range stores {
		state := "accounts off"
		if on, err := storeAccounts(ctx, g.Path); err != nil {
			state = "missing or cannot be read"
		} else if on {
			state = "accounts on"
		}
		rows = append(rows, gatedState{Path: g.Path, FirstSeen: g.FirstSeen, State: state})
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(out, "no store is remembered with accounts on")
	}
	for _, r := range rows {
		fmt.Fprintf(out, "%s\n  first seen %s, %s\n", r.Path, r.FirstSeen.Format(time.RFC3339), r.State)
	}
	return nil
}
