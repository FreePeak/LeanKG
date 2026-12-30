package dashboard

// The overview figures that describe the server's state, not a window: the
// indexes and what is being recorded.

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

func (s *Server) stateMetrics(ctx context.Context, rc reqCtx, level telemetry.Level, out *report.Usage) error {
	projects := rc.projects
	if projects == nil {
		var err error
		if projects, err = s.projects(ctx, rc.st); err != nil {
			return err
		}
	}
	stats, err := rc.st.Stats(ctx)
	if err != nil {
		return err
	}
	var indexed, known, changedKnown, changed int
	var age *float64
	state := s.states(ctx, projects)
	for _, p := range projects {
		if !rc.covers(p) {
			continue
		}
		idx := state(p.dir)
		if idx.State != "unknown" {
			known++
			if idx.State != "not_indexed" {
				indexed++
			}
		}
		if idx.FilesChanged != nil {
			changedKnown++
			changed += *idx.FilesChanged
		}
		if idx.IndexedAt != nil {
			d := s.opts.Now().Sub(*idx.IndexedAt).Hours() / 24
			if age == nil || d < *age {
				age = &d
			}
		}
	}
	when := func(ok bool, v int) *float64 {
		if !ok {
			return nil
		}
		return metrics.Value(v)
	}
	granted := []string{}
	out.Breakdowns["transcripts"] = []report.Share{}
	for _, a := range s.opts.Adapters {
		n := 0
		if telemetry.SessionsGranted(rc.cfg, a.Client()) {
			n = 1
			granted = append(granted, a.Client())
		}
		out.Breakdowns["transcripts"] = append(out.Breakdowns["transcripts"], report.Share{Key: a.Client(), Label: a.Client(), Count: n, Share: float64(n)})
	}
	m := func(group, key, label, unit string, v *float64) {
		out.Metrics = append(out.Metrics, metrics.NewMetric(group, key, label, unit, "overview#"+group, v, 0))
	}
	m("index", "indexed_projects", "Indexed projects", "count", when(known > 0, indexed))
	m("index", "files_changed", "Files changed since indexing", "count", when(changedKnown > 0, changed))
	m("index", "days_since_index", "Days since last index", "days", age)
	name := string(level)
	if name == "" {
		name = string(telemetry.Off)
	}
	m("recording", "capture_level", "Recording level: "+name, "count", metrics.Value(level.Rank()))
	out.Metrics[len(out.Metrics)-1].Method = "0 off, 1 metadata, 2 bodies"
	m("recording", "transcript_clients", "Clients with transcripts", "count", metrics.Value(len(granted)))
	m("recording", "dropped_events", "Dropped events", "count", metrics.Value(stats.DroppedEvents))
	m("recording", "store_bytes", "Store size", "bytes", metrics.Value(stats.SizeBytes))
	m("recording", "retention_days", "Retention", "days", metrics.Value(rc.cfg.RetentionDays))
	return nil
}
