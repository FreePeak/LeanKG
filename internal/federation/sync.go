// The batched push (see the package comment): the per-file hashes both ends
// compare, the client's three steps, and the receiver's manifest and commit.

package federation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The manifest and commit routes around PushPath.
const (
	ManifestPath = "/api/v2/graph/manifest"
	CommitPath   = "/api/v2/graph/commit"
)

// Provenance metadata a push adds beside MetaSource/MetaEnv/MetaPushedAt:
// MetaPush is the id of the push that last wrote the row, and MetaShared marks
// a row that also exists for someone else, which no commit removes.
const (
	MetaPush   = "federation_push"
	MetaShared = "federation_shared"
)

// pushIDLayout is fixed-width, so push ids order as strings.
const pushIDLayout = "20060102T150405.000000000Z"

// pushIDSkew is how far ahead of this server's clock a push id may be.
const pushIDSkew = 5 * time.Minute

// checkPushID refuses an id the server cannot have issued. A commit removes the
// rows written before it, so "z" or a date next year would remove them all.
func checkPushID(id string, now time.Time) error {
	at, err := time.Parse(pushIDLayout, id)
	if err != nil || at.Format(pushIDLayout) != id {
		return fmt.Errorf("federation: push_id %q is not one the manifest issues", id)
	}
	if at.After(now.Add(pushIDSkew)) {
		return fmt.Errorf("federation: push_id %q is in the future", id)
	}
	return nil
}

type manifestDocument struct {
	PushID string            `json:"push_id"`
	Files  map[string]string `json:"files"`
}

type commitRequest struct {
	Service  string   `json:"service"`
	PushID   string   `json:"push_id"`
	Identity string   `json:"identity,omitempty"`
	Files    []string `json:"files"`
}

type commitResult struct {
	RemovedElements      int `json:"removed_elements"`
	RemovedRelationships int `json:"removed_relationships"`
}

func ok2xx(status int) bool { return status >= 200 && status < 300 }

// sourceName and envName are the labels a row's provenance records.
func sourceName(service string) string {
	return firstNonEmpty(strings.TrimSpace(service), "unknown")
}

func envName(env string) string { return firstNonEmpty(strings.TrimSpace(env), localEnv) }

// withoutProvenance copies meta without the keys a sync owns.
func withoutProvenance(meta map[string]any) map[string]any {
	out := make(map[string]any, len(meta)+5)
	maps.Copy(out, meta)
	for _, k := range []string{MetaSource, MetaEnv, MetaPushedAt, MetaPush, MetaShared} {
		delete(out, k)
	}
	return out
}

// fileRows is what one file owns: its elements, and the relationships its
// elements (or the file itself) source.
type fileRows struct {
	els  []wireElement
	rels []wireRelationship
}

func fileIndex(els []wireElement) map[string]string {
	out := make(map[string]string, len(els))
	for _, e := range els {
		out[e.QualifiedName] = e.FilePath
	}
	return out
}

// owningFile is the file of the source element; a source that is no element (a
// path that sources edges itself) owns its own edges.
func owningFile(files map[string]string, source string) string {
	if file, ok := files[source]; ok {
		return file
	}
	return source
}

func groupByFile(els []wireElement, rels []wireRelationship) map[string]*fileRows {
	out := map[string]*fileRows{}
	at := func(file string) *fileRows {
		if out[file] == nil {
			out[file] = &fileRows{}
		}
		return out[file]
	}
	for _, e := range els {
		f := at(e.FilePath)
		f.els = append(f.els, e)
	}
	files := fileIndex(els)
	for _, r := range rels {
		f := at(owningFile(files, r.SourceQualified))
		f.rels = append(f.rels, r)
	}
	return out
}

// from keeps the rows last written by source.
func (f *fileRows) from(source string) *fileRows {
	out := &fileRows{}
	for _, e := range f.els {
		if e.Metadata[MetaSource] == source {
			out.els = append(out.els, e)
		}
	}
	for _, r := range f.rels {
		if r.Metadata[MetaSource] == source {
			out.rels = append(out.rels, r)
		}
	}
	return out
}

// digest hashes the rows as a push states them: sync metadata left out, and the
// env each row is (or would be) recorded under. Both ends compute it, so equal
// hashes mean the receiver already holds exactly this file.
func (f *fileRows) digest(env func(map[string]any) string) (string, error) {
	lines := make([]string, 0, len(f.els)+len(f.rels))
	add := func(row any) error {
		b, err := json.Marshal(row)
		lines = append(lines, string(b))
		return err
	}
	for _, e := range f.els {
		e.Env, e.Metadata = env(e.Metadata), withoutProvenance(e.Metadata)
		if err := add(e); err != nil {
			return "", err
		}
	}
	for _, r := range f.rels {
		r.Env, r.Metadata = env(r.Metadata), withoutProvenance(r.Metadata)
		if err := add(r); err != nil {
			return "", err
		}
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

// Push sends the local graph to the receiver: only the files it does not
// already hold, in requests under the cap, then the commit that removes what is
// gone. A receiver without the manifest route gets the whole graph and no
// commit.
//
// Only a local read, request-build, transport or response-read failure is
// returned as an error; a rejected request comes back as a PushResult with
// Failed() set.
func Push(ctx context.Context, st pushStore, opts Options) (PushResult, error) {
	var err error
	if opts.shown, err = shownRemote(opts.Remote); err != nil {
		return PushResult{}, err
	}
	els, err := st.Elements(ctx)
	if err != nil {
		return PushResult{}, fmt.Errorf("federation: read local elements: %w", err)
	}
	if len(els) == 0 && !opts.AllowEmpty {
		return PushResult{}, errors.New("federation: not pushing: the local store has no indexed elements, " +
			"so the server would delete every row it holds from this source; run `leankg index` first, " +
			"or pass --allow-empty to remove them on purpose")
	}
	rels, err := readRelationships(ctx, st)
	if err != nil {
		return PushResult{}, err
	}
	// The commit removes what a push did not send, so a graph that is not whole
	// deletes rows on the receiver.
	incomplete, err := store.IndexIncomplete(ctx, st)
	if err != nil {
		return PushResult{}, fmt.Errorf("federation: read local index state: %w", err)
	}
	if incomplete {
		return PushResult{}, errors.New("federation: not pushing: the last index of this store did not finish, " +
			"so the server would lose the rows that are missing here; run `leankg index` again")
	}
	res := PushResult{Service: firstNonEmpty(strings.TrimSpace(opts.Name), serviceName(opts.ProjectDir)), remote: opts.shown, env: opts.Env}
	local := groupByFile(wireElements(els), wireRelationships(rels))

	manifestURL := endpoint(opts.Remote, ManifestPath)
	sep := "?"
	if strings.Contains(manifestURL, "?") {
		sep = "&"
	}
	query := url.Values{"service": {res.Service}}
	if opts.Identity != "" {
		query.Set("identity", opts.Identity)
	}
	text, err := res.call(ctx, opts, http.MethodGet, manifestURL+sep+query.Encode(), nil)
	if err != nil {
		return PushResult{}, err
	}
	var hub manifestDocument
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed:
		res.NoManifest = true
	case !ok2xx(res.StatusCode):
		return res, nil
	default:
		res.NoManifest = json.Unmarshal(text, &hub) != nil || hub.Files == nil || hub.PushID == ""
	}
	if res.NoManifest {
		hub = manifestDocument{}
	}

	env := envName(opts.Env)
	var send, stale []string
	for _, file := range slices.Sorted(maps.Keys(local)) {
		held, known := hub.Files[file]
		if known {
			have, err := local[file].digest(func(map[string]any) string { return env })
			if err != nil {
				return PushResult{}, fmt.Errorf("federation: hash %s: %w", file, err)
			}
			if have == held {
				res.Unchanged++
				continue
			}
			stale = append(stale, file)
		}
		send = append(send, file)
	}
	for file := range hub.Files {
		if local[file] == nil {
			stale = append(stale, file)
		}
	}

	head := pushPayload{Env: opts.Env, Service: res.Service, PushID: hub.PushID, Identity: opts.Identity,
		Elements: []wireElement{}, Relationships: []wireRelationship{}}
	batches, oversize, err := batch(head, local, send)
	if err != nil {
		return PushResult{}, fmt.Errorf("federation: encode push payload: %w", err)
	}
	// An empty graph still posts once to a receiver with no manifest, so the
	// command learns whether it may push at all.
	if res.NoManifest && len(batches) == 0 {
		batches = []pushPayload{head}
	}
	for _, payload := range batches {
		body, err := json.Marshal(payload)
		if err != nil {
			return PushResult{}, fmt.Errorf("federation: encode push payload: %w", err)
		}
		text, err := res.call(ctx, opts, http.MethodPost, endpoint(opts.Remote, PushPath), body)
		if err != nil {
			return PushResult{}, err
		}
		if !ok2xx(res.StatusCode) {
			return res, nil
		}
		// An older server answers with no skip counts, and need not answer JSON.
		var done graphDocument
		if json.Unmarshal(text, &done) != nil {
			done = graphDocument{}
		}
		res.Elements += len(payload.Elements) - done.SkippedElements
		res.Relationships += len(payload.Relationships) - done.SkippedRelationships
		res.SkippedElements += done.SkippedElements
		res.SkippedRelationships += done.SkippedRelationships
	}

	for _, o := range oversize {
		res.TooLarge = append(res.TooLarge, o.row)
		// Its row was not written this time, so a commit would remove the
		// receiver's older copy of it.
		stale = slices.DeleteFunc(stale, func(f string) bool { return f == o.file })
	}
	slices.Sort(stale)
	for _, files := range chunk(stale) {
		body, err := json.Marshal(commitRequest{Service: res.Service, PushID: hub.PushID, Identity: opts.Identity, Files: files})
		if err != nil {
			return PushResult{}, fmt.Errorf("federation: encode commit: %w", err)
		}
		text, err := res.call(ctx, opts, http.MethodPost, endpoint(opts.Remote, CommitPath), body)
		if err != nil {
			return PushResult{}, err
		}
		if !ok2xx(res.StatusCode) {
			return res, nil
		}
		var done commitResult
		if err := json.Unmarshal(text, &done); err != nil {
			return PushResult{}, fmt.Errorf("federation: decode commit answer from %s: %w", opts.shown, err)
		}
		res.Removed += done.RemovedElements + done.RemovedRelationships
	}
	return res, nil
}

// call sends one push request and records its status on the result.
func (r *PushResult) call(ctx context.Context, opts Options, method, target string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("federation: build push request: %w", withoutURL(err))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	authHeaders(req, opts)
	req.Header.Set(HeaderEngineer, engineer(opts.Engineer))
	resp, err := client(opts.Client).Do(req)
	if err != nil {
		return nil, fmt.Errorf("federation: push to %s: %w", opts.shown, withoutURL(err))
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	// A push answer's body matters only on failure and for the two documents
	// the client decodes, which fail on their own when cut short.
	if err != nil && !ok2xx(resp.StatusCode) {
		return nil, fmt.Errorf("federation: read push response: %w", err)
	}
	r.StatusCode, r.Status, r.Body = resp.StatusCode, resp.Status, string(text)
	return text, nil
}

type oversizeRow struct{ file, row string }

// batch packs the rows of files into documents no larger than the receiver's
// request cap. A row that cannot fit in any document is returned instead.
func batch(head pushPayload, local map[string]*fileRows, files []string) ([]pushPayload, []oversizeRow, error) {
	empty, err := json.Marshal(head)
	if err != nil {
		return nil, nil, err
	}
	var out []pushPayload
	var oversize []oversizeRow
	cur, size := head, len(empty)
	// room reports whether the row may be added to cur, starting a new document
	// when the current one is full.
	room := func(file, name string, row any) (bool, error) {
		b, err := json.Marshal(row)
		if err != nil {
			return false, err
		}
		n := len(b) + 1 // the separating comma
		if len(empty)+n > httpx.MaxBodyBytes {
			oversize = append(oversize, oversizeRow{file, name})
			return false, nil
		}
		if size+n > httpx.MaxBodyBytes {
			out = append(out, cur)
			cur, size = head, len(empty)
		}
		size += n
		return true, nil
	}
	for _, file := range files {
		for _, e := range local[file].els {
			ok, err := room(file, e.QualifiedName, e)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				cur.Elements = append(cur.Elements, e)
			}
		}
		for _, r := range local[file].rels {
			ok, err := room(file, r.SourceQualified+" -["+r.RelType+"]-> "+r.TargetQualified, r)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				cur.Relationships = append(cur.Relationships, r)
			}
		}
	}
	if len(cur.Elements)+len(cur.Relationships) > 0 {
		out = append(out, cur)
	}
	return out, oversize, nil
}

// chunk splits the commit's file list so each request stays under the cap. Half
// the cap is left for the envelope and the JSON escaping of the paths.
func chunk(files []string) [][]string {
	var out [][]string
	size, start := 0, 0
	for i, f := range files {
		if size+len(f) > httpx.MaxBodyBytes/2 && i > start {
			out = append(out, files[start:i])
			start, size = i, 0
		}
		size += len(f) + 3
	}
	if start < len(files) {
		out = append(out, files[start:])
	}
	return out
}

// manifest answers a hash per file of the rows source last wrote here, computed
// from the rows themselves, so it cannot disagree with what the store holds.
func (h *receiver) manifest(w http.ResponseWriter, req *http.Request) {
	caller, ok := h.writer(w, req)
	if !ok {
		return
	}
	at := time.Now().UTC()
	elements, err := h.st.Elements(req.Context())
	if err != nil {
		httpx.WriteError(w, store.Fail("manifest", err))
		return
	}
	relationships, err := readRelationships(req.Context(), h.st)
	if err != nil {
		writeReadError(w, "manifest", err)
		return
	}
	source := sourceName(req.URL.Query().Get("service"))
	// Refused here as well, so a push that would be refused sends nothing.
	if !h.admit(w, req, caller, source, req.URL.Query().Get("identity"), false) {
		return
	}
	doc := manifestDocument{PushID: at.Format(pushIDLayout), Files: map[string]string{}}
	for file, rows := range groupByFile(wireElements(elements), wireRelationships(relationships)) {
		mine := rows.from(source)
		if len(mine.els)+len(mine.rels) == 0 {
			continue
		}
		doc.Files[file], err = mine.digest(func(meta map[string]any) string {
			env, _ := meta[MetaEnv].(string)
			return env
		})
		if err != nil {
			httpx.WriteError(w, store.Fail("manifest", err))
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, doc)
}

// commit removes, from the listed files, the rows of one source that the named
// push did not write. A file the hub indexed itself (it has a file record) is
// never touched, and neither is a shared row or a row from a newer push.
func (h *receiver) commit(w http.ResponseWriter, req *http.Request) {
	caller, ok := h.writer(w, req)
	if !ok {
		return
	}
	var in commitRequest
	if err := httpx.DecodeJSON(w, req, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if strings.TrimSpace(in.Service) == "" || in.PushID == "" {
		httpx.WriteMessage(w, http.StatusBadRequest, "federation: a commit needs service and push_id")
		return
	}
	unlock, ok := h.lockWrite(w, req)
	if !ok {
		return
	}
	defer unlock()
	if err := checkPushID(in.PushID, time.Now()); err != nil {
		httpx.WriteMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.admit(w, req, caller, sourceName(in.Service), in.Identity, true) {
		return
	}
	done, err := prune(req.Context(), h.st, in)
	if err != nil {
		writeReadError(w, "commit", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, done)
}

func prune(ctx context.Context, st receiverStore, in commitRequest) (commitResult, error) {
	elements, err := st.Elements(ctx)
	if err != nil {
		return commitResult{}, err
	}
	relationships, err := readRelationships(ctx, st)
	if err != nil {
		return commitResult{}, err
	}
	records, err := st.Files(ctx)
	if err != nil {
		return commitResult{}, err
	}
	listed := make(map[string]bool, len(in.Files))
	for _, f := range in.Files {
		listed[f] = true
	}
	for _, r := range records {
		delete(listed, r.Path)
	}
	source := sourceName(in.Service)
	stale := func(meta map[string]any) bool {
		written, _ := meta[MetaPush].(string)
		return meta[MetaSource] == source && meta[MetaShared] != true && written < in.PushID
	}
	files := fileIndex(wireElements(elements))
	var names []string
	for _, e := range elements {
		if listed[e.FilePath] && stale(e.Metadata) {
			names = append(names, e.QualifiedName)
		}
	}
	var edges []store.Relationship
	for _, r := range relationships {
		if listed[owningFile(files, r.Source)] && stale(r.Metadata) {
			edges = append(edges, r)
		}
	}
	if err := st.DeleteRows(ctx, names, edges); err != nil {
		return commitResult{}, err
	}
	return commitResult{RemovedElements: len(names), RemovedRelationships: len(edges)}, nil
}

// writeReadError answers a failed graph read or write: the publish cap keeps its
// own message, anything else is a masked store fault.
func writeReadError(w http.ResponseWriter, op string, err error) {
	var capped *publishCapError
	if errors.As(err, &capped) {
		httpx.WriteMessage(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteError(w, store.Fail(op, err))
}
