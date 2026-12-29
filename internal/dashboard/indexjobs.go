package dashboard

// Updating and rebuilding project indexes from the dashboard: one runner, one
// project at a time.

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/httpx"
)

// IndexFunc updates the index of dir, or rebuilds it, and reports the files it
// read. Once ctx is done it stops between directories and returns.
type IndexFunc func(ctx context.Context, dir string, rebuild bool) (files int, err error)

const (
	jobWaiting = "waiting"
	jobRunning = "running"
	jobDone    = "done"
	jobFailed  = "failed"
	jobStopped = "stopped"
)

type indexJob struct {
	Project string `json:"project"` // the project id, "" for a folder chosen on the page
	Name    string `json:"name"`
	Root    string `json:"root"` // the folder, to a reader who may start runs
	Rebuild bool   `json:"rebuild"`
	First   bool   `json:"first"` // the folder has no index yet
	State   string `json:"state"`
	Seconds int    `json:"seconds"`
	Files   int    `json:"files"`
	Reason  string `json:"reason"`
	Batch   string `json:"batch,omitempty"` // the folder its repository was chosen in

	started time.Time
	base    context.Context // outlives the request that asked
	stop    context.CancelFunc
	stopped bool // asked to stop, it may still be ending
}

func (j *indexJob) live() bool { return j.State == jobWaiting || j.State == jobRunning }

type indexStatus struct {
	Actions   bool       `json:"actions"` // may this reader start a run
	CSRFToken string     `json:"csrf_token,omitempty"`
	Running   bool       `json:"running"`
	Jobs      []indexJob `json:"jobs"`
}

type indexer struct {
	run  IndexFunc
	now  func() time.Time
	mu   sync.Mutex
	jobs []*indexJob
	busy bool
	shut bool
	wg   sync.WaitGroup
}

// add queues the jobs. One whose folder is waiting joins it, and so does one
// the running run covers; else it waits behind that run.
func (x *indexer) add(ctx context.Context, jobs []*indexJob) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.shut {
		return
	}
	if !x.busy {
		x.jobs = nil
	}
	for _, j := range jobs {
		j.base = context.WithoutCancel(ctx)
		in := func(state string) int {
			return slices.IndexFunc(x.jobs, func(o *indexJob) bool { return o.Root == j.Root && o.State == state })
		}
		if i := in(jobWaiting); i >= 0 {
			x.jobs[i].Rebuild = x.jobs[i].Rebuild || j.Rebuild
			x.jobs[i].Batch = cmp.Or(j.Batch, x.jobs[i].Batch)
			continue
		}
		if i := in(jobRunning); i >= 0 && !x.jobs[i].stopped && (x.jobs[i].Rebuild || !j.Rebuild) {
			x.jobs[i].Batch = cmp.Or(j.Batch, x.jobs[i].Batch)
			continue
		}
		x.forget(j.Root)
		x.jobs = append(x.jobs, j)
	}
	if !x.busy && len(jobs) > 0 {
		x.busy = true
		x.wg.Add(1)
		go x.loop()
	}
}

func (x *indexer) loop() {
	defer x.wg.Done()
	x.mu.Lock()
	defer x.mu.Unlock()
	for {
		i := slices.IndexFunc(x.jobs, func(j *indexJob) bool { return j.State == jobWaiting })
		if i < 0 {
			x.busy = false
			return
		}
		j := x.jobs[i]
		x.forget(j.Root) // the run before it, which it was queued behind
		ctx, cancel := context.WithCancel(j.base)
		j.State, j.started, j.stop = jobRunning, x.now(), cancel
		x.mu.Unlock()
		files, err := x.run(ctx, j.Root, j.Rebuild)
		x.mu.Lock()
		j.Seconds, j.Files = int(x.now().Sub(j.started).Seconds()), files
		switch {
		case err == nil:
			j.State = jobDone
		case ctx.Err() != nil:
			j.State = jobStopped
		default:
			j.State, j.Reason = jobFailed, err.Error()
		}
		cancel()
	}
}

// forget drops the ended runs of root.
func (x *indexer) forget(root string) {
	x.jobs = slices.DeleteFunc(x.jobs, func(o *indexJob) bool { return o.Root == root && !o.live() })
}

// halt stops the running job and drops the waiting ones.
func (x *indexer) halt() {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, j := range x.jobs {
		switch j.State {
		case jobWaiting:
			j.State = jobStopped
		case jobRunning:
			j.stopped = true
			j.stop()
		}
	}
}

// close halts, takes no more work and waits for the run to end.
func (x *indexer) close() {
	x.mu.Lock()
	x.shut = true
	x.mu.Unlock()
	x.halt()
	x.wg.Wait()
}

func (x *indexer) snapshot() (bool, []indexJob) {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([]indexJob, len(x.jobs))
	for i, j := range x.jobs {
		out[i] = *j
		if j.State == jobRunning {
			out[i].Seconds = int(x.now().Sub(j.started).Seconds())
		}
	}
	return x.busy, out
}

// canIndex: only a loopback dashboard of this machine starts index runs.
func (s *Server) canIndex(r *http.Request) bool {
	return s.jobs.run != nil && !s.opts.AllowRemote && localRequest(r)
}

func (s *Server) indexState(w http.ResponseWriter, r *http.Request) {
	out := indexStatus{Actions: s.canIndex(r)}
	if out.Actions {
		out.CSRFToken = s.csrf
	}
	out.Running, out.Jobs = s.jobs.snapshot()
	if !out.Actions {
		for i := range out.Jobs {
			out.Jobs[i].Root, out.Jobs[i].Name, out.Jobs[i].Reason = "", "", ""
			out.Jobs[i].Batch = ""
		}
	}
	respondJSON(w, http.StatusOK, out)
}

// listed is the server's own project list, or the failure written to w.
func (s *Server) listed(w http.ResponseWriter, r *http.Request) ([]project, bool) {
	rc, ok := s.prepare(w, r)
	if !ok {
		return nil, false
	}
	all, err := s.projects(r.Context(), rc.st)
	if err != nil {
		s.respond(w, nil, err)
		return nil, false
	}
	return all, true
}

// indexPost starts a run: {"all":true}, {"project":id,"rebuild":bool} with an
// id of the server's own list of projects or folders, or {"path":folder} for a folder not yet indexed,
// which needs "confirm" when it is no git repository, or {"path":folder,
// "repos":[...]} for repositories that the folder's own list names.
func (s *Server) indexPost(w http.ResponseWriter, r *http.Request) {
	if !s.canIndex(r) {
		httpx.WriteMessage(w, http.StatusForbidden, "this dashboard does not start index runs")
		return
	}
	if !s.trustedPost(w, r) {
		return
	}
	var req struct {
		Project string   `json:"project"`
		All     bool     `json:"all"`
		Rebuild bool     `json:"rebuild"`
		Path    string   `json:"path"`
		Repos   []string `json:"repos"`
		Confirm bool     `json:"confirm"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConsentBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(&req)
	named := 0
	for _, is := range []bool{req.All, req.Project != "", req.Path != ""} {
		if is {
			named++
		}
	}
	if err != nil || named != 1 || req.Rebuild && req.Project == "" || len(req.Repos) > 0 && req.Path == "" {
		httpx.WriteError(w, errs.NewError(errs.InvalidParam, "name one project, one folder, or all projects to update", `send {"project":"<id>"}, {"path":"<folder>"} or {"all":true}`))
		return
	}
	all, ok := s.listed(w, r)
	if !ok {
		return
	}
	var jobs []*indexJob
	if req.Path != "" {
		chosen, status, refusal := s.chosenJobs(r.Context(), req.Path, req.Repos, req.Confirm, all)
		if refusal != "" {
			httpx.WriteMessage(w, status, refusal)
			return
		}
		jobs = chosen
	} else {
		chosen := all
		if !req.All {
			chosen = s.named(all, req.Project)
		}
		for _, p := range chosen {
			jobs = append(jobs, &indexJob{Project: p.ID, Name: p.Name, Root: p.dir, Rebuild: req.Rebuild, State: jobWaiting})
		}
		if req.Project != "" && len(jobs) == 0 {
			httpx.WriteMessage(w, http.StatusNotFound, "unknown project")
			return
		}
	}
	s.jobs.add(r.Context(), jobs)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) indexStop(w http.ResponseWriter, r *http.Request) {
	if !s.canIndex(r) {
		httpx.WriteMessage(w, http.StatusForbidden, "this dashboard does not start index runs")
		return
	}
	if !s.trustedPost(w, r) {
		return
	}
	s.jobs.halt()
	w.WriteHeader(http.StatusAccepted)
}
