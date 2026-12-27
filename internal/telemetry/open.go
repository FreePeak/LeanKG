package telemetry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
)

// liveRecorder is the recorder Open returns. It follows telemetry.yaml: every
// call is recorded at the level the file grants now, so a consent change (the
// dashboard, the CLI, a hand edit) reaches a running process without a signal.
// A missing, unreadable or damaged file grants nothing.
//
// The ledger and its writer are built on the first call that needs them, so
// capture off creates no file. A ledger that already exists is swept for
// expired rows even while capture is off (DS-02).
type liveRecorder struct {
	ctx  context.Context
	home string

	cmu sync.Mutex // guards the parsed consent file
	raw []byte
	cfg Config

	mu            sync.Mutex  // guards everything below
	ceiling       Level       // SetLevel can only lower what consent grants
	rec           Recorder    // nil until the level first rises above Off
	file          os.FileInfo // the ledger rec writes to
	stopRetention func()
	swept         <-chan struct{} // closed when the first sweep has finished
	closed        bool
}

// consent is the consent file as of this call. The bytes are read each time and
// parsed only when they differ: a stat would miss a file made unreadable.
func (l *liveRecorder) consent() Config {
	b, err := os.ReadFile(ConfigPath(l.home))
	if err != nil {
		return DefaultConfig()
	}
	l.cmu.Lock()
	defer l.cmu.Unlock()
	if l.raw == nil || !bytes.Equal(b, l.raw) {
		cfg, err := parseConfig(b)
		if err != nil {
			log.Printf("telemetry: capture off: parse %s: %v", ConfigPath(l.home), err)
		}
		l.raw, l.cfg = b, cfg
	}
	return l.cfg
}

// granted is the level the consent file and the environment allow now.
func (l *liveRecorder) granted() Level {
	return EffectiveLevel(l.consent(), os.Getenv("LEANKG_TELEMETRY"))
}

// Level reports the level the next call is recorded at.
func (l *liveRecorder) Level() Level {
	lvl := l.granted()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ceiling.Rank() < lvl.Rank() {
		return l.ceiling
	}
	return lvl
}

// SetLevel lowers the level of this process. It never raises it above what the
// consent file grants.
func (l *liveRecorder) SetLevel(level Level) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return errors.New("telemetry: recorder is closed")
	}
	if validLevel(level) == "" {
		level = Off
	}
	l.ceiling = level
	return nil
}

func (l *liveRecorder) RecordCall(ev CallEvent) {
	if rec := l.writer(); rec != nil {
		rec.RecordCall(ev)
	}
}

func (l *liveRecorder) RecordMemory(ev MemoryEvent) {
	if rec := l.writer(); rec != nil {
		rec.RecordMemory(ev)
	}
}

// writer is the ledger writer, or nil when this call must not be recorded.
func (l *liveRecorder) writer() Recorder {
	if l.Level() == Off {
		return nil
	}
	rec, purged := l.current()
	if purged != nil {
		_ = purged.Close() // the flush asks Level, which takes mu
	}
	return rec
}

// current returns the writer of the ledger that is there now, building it when
// there is none. A purge, here or in another process, deletes the ledger's
// files; the writer that still holds them is returned as purged, to be closed.
func (l *liveRecorder) current() (rec, purged Recorder) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, nil
	}
	if l.rec != nil && Replaced(l.home, l.file) {
		purged, l.rec = l.rec, nil
		l.stopRetention()
		l.stopRetention = nil
	}
	if l.rec == nil {
		if err := l.build(); err != nil {
			log.Printf("telemetry: capture disabled: %v", err)
			return nil, purged
		}
	}
	return l.rec, purged
}

// build opens the ledger and starts its writer and sweeper. l.mu is held, or l
// is not shared yet.
func (l *liveRecorder) build() error {
	cfg := l.consent()
	maxBody := cfg.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = DefaultMaxBodyBytes
	}
	st, err := OpenSQLite(l.ctx, DBPath(l.home), false)
	if err != nil {
		return err
	}
	if l.file, err = os.Stat(DBPath(l.home)); err != nil {
		_ = st.Close()
		return err
	}
	if l.stopRetention != nil {
		l.stopRetention()
	}
	l.rec = newRecorder(l.ctx, st, Bodies, maxBody, l.Level)
	h := startRetention(l.ctx, st, cfg.RetentionDays)
	l.stopRetention, l.swept = h.stop, h.swept
	return nil
}

// Close stops the retention sweep, then flushes and closes the ledger.
func (l *liveRecorder) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	stop, rec := l.stopRetention, l.rec
	l.mu.Unlock() // the flush asks Level, which takes mu
	if stop != nil {
		stop()
	}
	if rec != nil {
		return rec.Close()
	}
	return nil
}

// sweptSignal returns the channel that is closed when the first retention
// sweep has finished.
func (l *liveRecorder) sweptSignal() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.swept
}

// Replaced reports whether the ledger of home is no longer the file was
// describes. Holding that file open keeps its identity from being reused.
func Replaced(home string, was os.FileInfo) bool {
	now, err := os.Stat(DBPath(home))
	return err != nil || was == nil || !os.SameFile(now, was)
}

// Open returns the process Recorder for home. It records nothing, and creates
// no file, until the consent file grants a level above Off; a ledger that
// opens is swept for expired rows at once and then daily (DS-02). On an error
// the recorder is still returned and still follows the consent file.
func Open(ctx context.Context, home string) (Recorder, error) {
	l := &liveRecorder{ctx: ctx, home: home, ceiling: Bodies}
	cfg, err := LoadConfig(home)
	if err != nil {
		return l, err
	}
	if EffectiveLevel(cfg, os.Getenv("LEANKG_TELEMETRY")) != Off {
		return l, l.build()
	}
	if _, err := os.Stat(DBPath(home)); err == nil {
		// The sweeper opens the ledger itself, so nothing is written here.
		h := startPathRetention(ctx, DBPath(home), cfg.RetentionDays)
		l.stopRetention, l.swept = h.stop, h.swept
	}
	return l, nil
}

// OpenStore opens DBPath(home). readOnly never creates the file and returns
// an error wrapping os.ErrNotExist when the ledger does not exist.
func OpenStore(ctx context.Context, home string, readOnly bool) (Store, error) {
	st, err := OpenSQLite(ctx, DBPath(home), readOnly)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// Projects lists the directories the ledger of home holds rows about: whose
// data is in it. A home without a ledger has none.
func Projects(ctx context.Context, home string) ([]string, error) {
	st, err := OpenSQLite(ctx, DBPath(home), true)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.projects(ctx)
}

// projects is the distinct directories calls, sessions and memory events name.
func (s *SQLiteStore) projects(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project FROM calls WHERE project <> ''
		UNION SELECT project FROM sessions WHERE project <> ''
		UNION SELECT cwd FROM memory_events WHERE cwd <> ''`)
	if err != nil {
		return nil, fmt.Errorf("telemetry: projects: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("telemetry: projects: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
