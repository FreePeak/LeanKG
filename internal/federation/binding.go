// Who may write a source name: the first write binds it.

package federation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// ConfiguredName is the source name dir's leankg.yaml gives its pushes
// (federation.name), or "" when it gives none.
func ConfiguredName(dir string) (string, error) {
	data, err := setupcfg.ReadRepoFile(dir, filepath.Join(dir, projectcfg.ConfigFileName))
	if os.IsNotExist(err) {
		return "", nil
	}
	var doc struct {
		Federation struct {
			Name string `yaml:"name"`
		} `yaml:"federation"`
	}
	if err == nil {
		err = yaml.Unmarshal(data, &doc)
	}
	if err != nil {
		return "", fmt.Errorf("federation: read the source name from %s: %w", projectcfg.ConfigFileName, err)
	}
	return strings.TrimSpace(doc.Federation.Name), nil
}

// bindingNamespace holds one binding per source name.
const bindingNamespace = "federation_source"

// binding is what the first write of a source name fixed about it.
type binding struct {
	// Identity is the repository's (sources.RepositoryID). A client that sends
	// none, from before identities or without an origin, is not checked.
	Identity string `json:"identity,omitempty"`
	// Owner is the account or token that created the source. Admins write any.
	Owner string `json:"owner,omitempty"`
}

// principal names the account or token behind a caller, "" on a server with no
// gate. The LEANKG_TOKEN_* environment tokens are one owner per role.
func principal(c auth.AuthContext) string {
	switch {
	case c.AccountID != "":
		return "account:" + c.AccountID
	case c.TokenID != "":
		return "token:" + c.TokenID
	case c.Via == auth.ViaEnv:
		return "env:" + c.Role.String()
	}
	return ""
}

// admit checks a caller against the binding of source, and with bind records
// what the binding does not hold yet (the caller then holds the write lock). It
// answers the refusal itself.
func (h *receiver) admit(w http.ResponseWriter, req *http.Request, caller auth.AuthContext, source, identity string, bind bool) bool {
	status, msg, err := h.claim(req.Context(), caller, source, identity, bind)
	if err != nil {
		httpx.WriteError(w, store.Fail("source binding", err))
		return false
	}
	if msg != "" {
		httpx.WriteMessage(w, status, msg)
		return false
	}
	return true
}

func (h *receiver) claim(ctx context.Context, caller auth.AuthContext, source, identity string, bind bool) (int, string, error) {
	raw, found, err := h.st.KVGet(ctx, bindingNamespace, source)
	if err != nil {
		return 0, "", err
	}
	var held binding
	if found {
		if err := json.Unmarshal([]byte(raw), &held); err != nil {
			return 0, "", err
		}
	}
	if identity != "" && held.Identity != "" && identity != held.Identity {
		return http.StatusConflict, fmt.Sprintf("federation: the source name %q already belongs to another "+
			"repository; push this one under its own name (leankg push --name NAME, or federation.name in %s)",
			source, projectcfg.ConfigFileName), nil
	}
	who := principal(caller)
	if held.Owner != "" && who != held.Owner && caller.Role < auth.Admin {
		return http.StatusForbidden, fmt.Sprintf("federation: the source name %q belongs to another account or "+
			"token; push under your own name (--name), or have an admin push it", source), nil
	}
	next := held
	if next.Owner == "" {
		next.Owner = who
	}
	if next.Identity == "" {
		next.Identity = identity
	}
	if !bind || next == held {
		return 0, "", nil
	}
	b, err := json.Marshal(next)
	if err != nil {
		return 0, "", err
	}
	return 0, "", h.st.KVSet(ctx, bindingNamespace, source, string(b))
}
