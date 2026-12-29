// The server side of #372: the routes the client half of this package
// pushes to and pulls from. Rust shipped that client against a shared server no
// LeanKG codebase ever implemented, so the contract here is derived from the
// client's own payload (pushPayload) plus the apply policy a partial sync
// needs — see the package comment for the full set of rules.
//
//	GET  /api/v2/graph/manifest  Contributor+  hash per file of a source's rows
//	POST /api/v2/graph/push      Contributor+  upsert the received graph
//	POST /api/v2/graph/commit    Contributor+  remove a source's stale rows
//	GET  /api/v2/graph           any valid role  publish the local graph
//
// Auth is self-contained. The process-wide gate in internal/auth classifies
// writes from a prefix list that does not name these paths, so a Viewer bearer
// would pass straight through to a write; the receiver resolves the caller
// itself and requires Contributor+ to mutate. Bearer comes first, and Rust's
// X-LeanKG-Token header is accepted as a fallback for pre-bearer clients.

package federation

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Provenance metadata keys stamped on every row a push or pull applies.
const (
	MetaSource   = "federation_source"
	MetaEnv      = "federation_env"
	MetaPushedAt = "federation_pushed_at"
)

// GraphPath is the read route a pull consumes: the mirror of PushPath, same
// envelope in the opposite direction.
const GraphPath = "/api/v2/graph"

// badPayload marks a rejection caused by the caller's own document, so the
// handler can answer 400 while a store or transport fault answers 500.
type badPayload struct{ err error }

func (b *badPayload) Error() string { return b.err.Error() }
func (b *badPayload) Unwrap() error { return b.err }

// Register mounts the federation routes on a mux, so a server adds one line
// instead of re-deriving the method/path pairing the receiver serves.
// Patterns are exact: /api/v2/graph/push and /api/v2/graph are different
// documents, and a Go mux matches a bare pattern literally.
func Register(mux *http.ServeMux, fed http.Handler) {
	mux.Handle("POST "+PushPath, auth.Require(auth.Contributor, fed))
	mux.Handle("GET "+ManifestPath, auth.Require(auth.Contributor, fed))
	mux.Handle("POST "+CommitPath, auth.Require(auth.Contributor, fed))
	mux.Handle("GET "+GraphPath, auth.Require(auth.Viewer, fed))
}

// receiverStore is what a receiver needs: the graph surface plus the token and
// identity tables the caller's role resolves against. The commit also needs the
// hub's own file records and row deletion, and the mode decides whether this
// server writes the project at all.
type receiverStore interface {
	graphStore
	auth.Store
	store.RowDeleter
	store.KV
	Files(ctx context.Context) ([]store.FileRecord, error)
	Mode() store.Mode
}

// Option configures Receiver.
type Option func(*receiver)

// LockWrites makes a push and its commit hold lock while they write, so neither
// overlaps an index run of the project.
func LockWrites(lock func(context.Context) (func(), error)) Option {
	return func(r *receiver) { r.lock = lock }
}

// Receiver serves one project's graph over the federation protocol.
func Receiver(st receiverStore, projectDir string, opts ...Option) http.Handler {
	r := &receiver{st: st, service: serviceName(projectDir)}
	for _, o := range opts {
		o(r)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodPost && req.URL.Path == PushPath:
			r.push(w, req)
		case req.Method == http.MethodGet && req.URL.Path == GraphPath:
			r.publish(w, req)
		case req.Method == http.MethodGet && req.URL.Path == ManifestPath:
			r.manifest(w, req)
		case req.Method == http.MethodPost && req.URL.Path == CommitPath:
			r.commit(w, req)
		default:
			httpx.WriteMessage(w, http.StatusMethodNotAllowed, fmt.Sprintf(
				"federation: %s %s is not a graph route (expected POST %s, GET %s or a push step)",
				req.Method, req.URL.Path, PushPath, GraphPath))
		}
	})
}

type receiver struct {
	st      receiverStore
	service string
	lock    func(context.Context) (func(), error)
}

// lockWrite takes the write lock, when one is wired. It answers the refusal
// itself.
func (h *receiver) lockWrite(w http.ResponseWriter, req *http.Request) (func(), bool) {
	if h.lock == nil {
		return func() {}, true
	}
	unlock, err := h.lock(req.Context())
	if err != nil {
		httpx.WriteMessage(w, http.StatusServiceUnavailable,
			"federation: another index of this project is still running, retry when it finishes")
		return nil, false
	}
	return unlock, true
}

// writer admits a push step: a Contributor+ caller, on a project this server
// may write. It answers the refusal itself.
func (h *receiver) writer(w http.ResponseWriter, req *http.Request) (auth.AuthContext, bool) {
	caller, err := h.caller(req)
	if err != nil {
		httpx.WriteMessage(w, http.StatusUnauthorized, err.Error())
		return caller, false
	}
	if role := caller.Role; role < auth.Contributor {
		httpx.WriteMessage(w, http.StatusForbidden, fmt.Sprintf(
			"federation: pushing needs a Contributor token, this caller is %s", role))
		return caller, false
	}
	// A hosted server's routed projects, and --read-only serving, stay
	// read-only: a push does not get a writer of its own.
	if h.st.Mode() == store.RO {
		httpx.WriteMessage(w, http.StatusForbidden, readOnlyRefusal)
		return caller, false
	}
	return caller, true
}

const readOnlyRefusal = "federation: this server serves the project read-only (hosted or --read-only), " +
	"so it cannot take a push; have the server update the project from git instead " +
	"(POST /api/v1/webhook/git?project=NAME, see docs/deployment.md), or run its writer (`leankg index DIR`)"

// push applies the received graph and answers with the envelope plus the
// transfer's own counts.
func (h *receiver) push(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	caller, ok := h.writer(w, req)
	if !ok {
		return
	}

	var payload pushPayload
	if err := httpx.DecodeJSON(w, req, &payload); err != nil {
		// A client from before batching sends the whole graph in one request.
		if httpx.CodeOf(err) == errs.RequestTooLarge.Code {
			err = errs.NewError(errs.RequestTooLarge, errs.RequestTooLarge.Cause,
				"upgrade the leankg client, which pushes a large graph in batches")
		}
		httpx.WriteError(w, err)
		return
	}
	// A client from before batching sends no id, and its rows carry none.
	if payload.PushID != "" {
		if err := checkPushID(payload.PushID, time.Now()); err != nil {
			httpx.WriteMessage(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	unlock, ok := h.lockWrite(w, req)
	if !ok {
		return
	}
	defer unlock()
	if !h.admit(w, req, caller, sourceName(payload.Service), payload.Identity, true) {
		return
	}
	now := time.Now().UTC()
	counts, err := applyGraph(ctx, h.st, payload, now, true)
	if err != nil {
		var bad *badPayload
		if errors.As(err, &bad) {
			httpx.WriteMessage(w, http.StatusBadRequest, err.Error())
		} else {
			httpx.WriteError(w, store.Fail("push", err))
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, graphDocument{
		pushPayload: pushPayload{
			Env:           payload.Env,
			Service:       payload.Service,
			Elements:      wireElements(nil),
			Relationships: wireRelationships(nil),
		},
		AppliedElements:      counts.Elements,
		AppliedRelationships: counts.Relationships,
		SkippedElements:      counts.SkippedElements,
		SkippedRelationships: counts.SkippedRelationships,
		PushedAt:             now.Format(time.RFC3339),
	})
}

// publish serves the local graph for a pull. Reads need no role floor: any
// caller the token store resolves (including the open local default) may read
// a graph it could already query through /api/v1/query.
func (h *receiver) publish(w http.ResponseWriter, req *http.Request) {
	if _, err := h.caller(req); err != nil {
		httpx.WriteMessage(w, http.StatusUnauthorized, err.Error())
		return
	}
	elements, err := h.st.Elements(req.Context())
	if err != nil {
		httpx.WriteError(w, store.Fail("publish", err))
		return
	}
	relationships, err := readRelationships(req.Context(), h.st)
	if err != nil {
		writeReadError(w, "publish", err)
		return
	}
	now := time.Now().UTC()
	httpx.WriteJSON(w, http.StatusOK, graphDocument{
		pushPayload: pushPayload{
			// The store has no env column, so the published envelope reports the
			// environment the caller asked about, falling back to "local".
			Env:           firstNonEmpty(req.URL.Query().Get("env"), req.Header.Get(HeaderEnv), localEnv),
			Service:       h.service,
			Elements:      wireElements(elements),
			Relationships: wireRelationships(relationships),
		},
		AppliedElements:      len(elements),
		AppliedRelationships: len(relationships),
		PushedAt:             now.Format(time.RFC3339),
	})
}

// caller is the identity the listener's gate resolved. A routed project's
// receiver holds the project store, where a token minted in the home store is
// unknown, so the gate's answer comes first. Without one, the request resolves
// against this store: a bearer is preferred, and Rust-era clients that only
// send X-LeanKG-Token are lifted into one so the same token table decides them.
func (h *receiver) caller(req *http.Request) (auth.AuthContext, error) {
	if ac, ok := auth.AuthFrom(req.Context()); ok {
		return ac, nil
	}
	if role, ok := auth.RoleFrom(req.Context()); ok {
		return auth.AuthContext{Role: role}, nil
	}
	if req.Header.Get("Authorization") == "" {
		if token := strings.TrimSpace(req.Header.Get(HeaderToken)); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	return auth.Resolve(h.st, req)
}

// graphDocument is the federation response: the graph itself, plus what this
// exchange moved and when. The extra keys are additive, so a client decoding
// pushPayload ignores them and one decoder handles every reply.
type graphDocument struct {
	pushPayload
	AppliedElements      int    `json:"applied_elements"`
	AppliedRelationships int    `json:"applied_relationships"`
	PushedAt             string `json:"pushed_at"`
	// The rows a push did not write because someone else holds them.
	SkippedElements      int `json:"skipped_elements,omitempty"`
	SkippedRelationships int `json:"skipped_relationships,omitempty"`
}

// applied is what one applyGraph did with a document's rows.
type applied struct {
	Elements, Relationships               int
	SkippedElements, SkippedRelationships int
}

// applyGraph upserts a received graph and reports the rows that landed. Push
// and pull both apply through here, so neither direction can disagree about
// what "synced" means.
//
// Applying never deletes: removal is the push's commit step (sync.go).
//
// Two store transactions (elements, then relationships) rather than one: the
// store contract exposes no cross-table transaction, and both writes are
// idempotent upserts, so re-running a sync that failed between them converges.
// With ownOnly a row someone else holds (the receiver's own index or another
// source) is left as it is, and so are the edges of a skipped element: qualified
// names are not namespaced by source, so two repositories may state the same one.
func applyGraph(ctx context.Context, st graphStore, payload pushPayload, at time.Time, ownOnly bool) (applied, error) {
	var out applied
	if err := validateGraph(payload); err != nil {
		return out, err
	}
	source := sourceName(payload.Service)
	foreign := func(prior map[string]any) bool { return ownOnly && prior[MetaSource] != source }
	var local map[string]store.Element
	if len(payload.Elements) > 0 || ownOnly && len(payload.Relationships) > 0 {
		var err error
		if local, err = localElements(ctx, st); err != nil {
			return out, err
		}
	}

	if len(payload.Elements) > 0 {
		// Content is not on the wire (wireElement has no content slot, mirroring
		// Rust's CodeElement), so carry forward whatever the local store holds
		// per qualified name: a sync updates structure without erasing the text
		// the FTS index reads. Qualified names the document introduces land
		// contentless, which is what an index rebuild fills in.
		//
		// ponytail: reads the whole local graph per sync that carries elements.
		// Upgrade path is a qualified-name-batched read, or a content-preserving
		// upsert in internal/store — both outside this package's ownership.
		elements := make([]store.Element, 0, len(payload.Elements))
		for _, in := range payload.Elements {
			prior, exists := local[in.QualifiedName]
			if exists && foreign(prior.Metadata) {
				out.SkippedElements++
				continue
			}
			element := store.Element{
				QualifiedName: in.QualifiedName,
				ElementType:   in.ElementType,
				Name:          in.Name,
				FilePath:      in.FilePath,
				LineStart:     in.LineStart,
				LineEnd:       in.LineEnd,
				Language:      in.Language,
				Content:       prior.Content,
				Metadata:      provenance(in.Metadata, payload, at, prior.Metadata, exists),
			}
			if in.ParentQualified != nil {
				element.ParentQualified = *in.ParentQualified
			}
			elements = append(elements, element)
		}
		if err := st.UpsertElements(ctx, elements); err != nil {
			return out, fmt.Errorf("federation: apply elements: %w", err)
		}
	}

	if len(payload.Relationships) > 0 {
		edges, err := localEdges(ctx, st)
		if err != nil {
			return out, err
		}
		relationships := make([]store.Relationship, 0, len(payload.Relationships))
		for _, in := range payload.Relationships {
			prior, exists := edges[edgeKey{in.SourceQualified, in.TargetQualified, in.RelType}]
			from, known := local[in.SourceQualified]
			if exists && foreign(prior) || known && foreign(from.Metadata) {
				out.SkippedRelationships++
				continue
			}
			relationships = append(relationships, store.Relationship{
				Source:     in.SourceQualified,
				Target:     in.TargetQualified,
				RelType:    in.RelType,
				Confidence: in.Confidence,
				Metadata:   provenance(in.Metadata, payload, at, prior, exists),
			})
		}
		if err := st.UpsertRelationships(ctx, relationships); err != nil {
			return out, fmt.Errorf("federation: apply relationships: %w", err)
		}
	}

	// The counts describe the document, not the receiver's total: a partial
	// sync cannot claim to know the whole graph.
	out.Elements = len(payload.Elements) - out.SkippedElements
	out.Relationships = len(payload.Relationships) - out.SkippedRelationships
	return out, nil
}

// validateGraph rejects rows the store could not address afterwards. It runs
// over the whole document before any write, so one malformed relationship
// cannot leave a push half-applied.
func validateGraph(payload pushPayload) error {
	for _, in := range payload.Elements {
		if strings.TrimSpace(in.QualifiedName) == "" {
			return &badPayload{errors.New("federation: pushed element has no qualified_name")}
		}
	}
	for _, in := range payload.Relationships {
		if strings.TrimSpace(in.SourceQualified) == "" || strings.TrimSpace(in.TargetQualified) == "" ||
			strings.TrimSpace(in.RelType) == "" {
			return &badPayload{errors.New("federation: pushed relationship is missing source, target or type")}
		}
	}
	return nil
}

// localElements maps every qualified name in the store to its element.
func localElements(ctx context.Context, st graphStore) (map[string]store.Element, error) {
	existing, err := st.Elements(ctx)
	if err != nil {
		return nil, fmt.Errorf("federation: read local elements: %w", err)
	}
	out := make(map[string]store.Element, len(existing))
	for _, e := range existing {
		out[e.QualifiedName] = e
	}
	return out, nil
}

// edgeKey is a relationship's identity, the store's upsert key.
type edgeKey struct{ source, target, relType string }

// localEdges maps every edge in the store to its metadata.
func localEdges(ctx context.Context, st graphStore) (map[edgeKey]map[string]any, error) {
	existing, err := readRelationships(ctx, st)
	if err != nil {
		return nil, err
	}
	out := make(map[edgeKey]map[string]any, len(existing))
	for _, r := range existing {
		out[edgeKey{r.Source, r.Target, r.RelType}] = r.Metadata
	}
	return out, nil
}

// provenance merges the transfer's identity into a row's metadata. The arriving
// push owns the provenance keys — recording which service wrote the row last is
// the whole point — and everything else the row carried survives. A row that was
// already here from anywhere else (the hub's own index, another source) is
// marked shared, which keeps every later commit from removing it.
func provenance(meta map[string]any, payload pushPayload, at time.Time, prior map[string]any, exists bool) map[string]any {
	out := withoutProvenance(meta)
	out[MetaSource] = sourceName(payload.Service)
	out[MetaEnv] = envName(payload.Env)
	out[MetaPushedAt] = at.Format(time.RFC3339)
	if payload.PushID != "" {
		out[MetaPush] = payload.PushID
	}
	if exists && (prior[MetaSource] != out[MetaSource] || prior[MetaShared] == true) {
		out[MetaShared] = true
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
