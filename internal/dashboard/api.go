package dashboard

import (
	"context"
	"errors"
	"log"
	"net/http"
	"reflect"

	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/sessionlink"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
)

// reqCtx is what every report handler needs for one request.
type reqCtx struct {
	st   telemetry.Store
	cfg  telemetry.Config
	opts metrics.Options
	// chosen are the folders of the project choice; nil when none is chosen.
	chosen map[string]bool
	// projects is the list the choice was read from; nil when none was read.
	projects []project
}

// prepare is view for the routes that read metrics.Options.
func (s *Server) prepare(w http.ResponseWriter, r *http.Request) (reqCtx, bool) {
	rc, _, ok := s.view(w, r)
	return rc, ok
}

// report is respond for a report whose rows are look-ups or sessions.
func (s *Server) report(w http.ResponseWriter, rc reqCtx, v any, err error) {
	if err == nil {
		v, err = rc.labelled(v)
	}
	s.respond(w, v, err)
}

func (s *Server) respond(w http.ResponseWriter, v any, err error) {
	if errors.Is(err, context.Canceled) {
		// The client went away mid-report: nothing to log, not a failure.
		w.WriteHeader(httpx.StatusClientClosedRequest)
		return
	}
	if err != nil {
		log.Printf("dashboard: %v", err)
		httpx.WriteMessage(w, http.StatusInternalServerError, "internal error")
		return
	}
	respondJSON(w, http.StatusOK, v)
}

func (s *Server) transcript(w http.ResponseWriter, r *http.Request) {
	rc, ok := s.prepare(w, r)
	if !ok {
		return
	}
	out, found, err := metrics.Transcript(r.Context(), rc.st, r.PathValue("id"), s.transcriptSource(rc.cfg))
	if err != nil {
		s.respond(w, nil, err)
		return
	}
	if !found {
		httpx.WriteMessage(w, http.StatusNotFound, "session not found")
		return
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) memory(w http.ResponseWriter, r *http.Request) {
	rc, ok := s.prepare(w, r)
	if !ok {
		return
	}
	out, err := metrics.Memory(r.Context(), rc.st, rc.opts, r.URL.Query().Get("bank"))
	s.respond(w, out, err)
}

// transcriptSource returns the transcript reader for the current config, or
// nil when no client has a sessions grant. The reader returns nil turns for a
// session whose client is not granted or that has no transcript path.
func (s *Server) transcriptSource(cfg telemetry.Config) metrics.TranscriptSource {
	if !s.anyGranted(cfg) {
		return nil
	}
	return func(ctx context.Context, sess telemetry.Session) ([]sessionlink.Turn, error) {
		// One transcript per session: stop before reading the next one once
		// the request is gone.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Read again: a grant withdrawn during this request ends the reading.
		if !telemetry.SessionsGranted(s.configFn()(), sess.ClientName) || sess.TranscriptPath == "" {
			return nil, nil
		}
		a := s.adapter(sess.ClientName)
		if a == nil {
			return nil, nil
		}
		return a.Transcript(ctx, sessionlink.TranscriptRef{
			Client:    sess.ClientName,
			Path:      telemetry.ExpandHome(sess.TranscriptPath), // stored redacted (~)
			SessionID: sess.ClientSessionID,
		}, maxTranscriptTurns)
	}
}

// respondJSON writes v through the shared writer with every nil slice written as [] (RS-09: no null lists).
func respondJSON(w http.ResponseWriter, status int, v any) {
	httpx.WriteJSON(w, status, withEmptyLists(v))
}

// withEmptyLists returns a copy of v in which every nil slice reachable through
// exported fields is an empty slice.
func withEmptyLists(v any) any {
	if v == nil {
		return v
	}
	cp := reflect.New(reflect.TypeOf(v))
	cp.Elem().Set(reflect.ValueOf(v))
	fillEmptyLists(cp.Elem())
	return cp.Elem().Interface()
}

func fillEmptyLists(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if t.Field(i).IsExported() {
				fillEmptyLists(v.Field(i))
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			fillEmptyLists(v.Elem())
		}
	case reflect.Slice:
		if v.IsNil() {
			if v.CanSet() {
				v.Set(reflect.MakeSlice(v.Type(), 0, 0))
			}
			return
		}
		for i := 0; i < v.Len(); i++ {
			fillEmptyLists(v.Index(i))
		}
	}
}
