package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/store"
)

// hubFixture is a gated hub with one low-privilege account that owns its own
// bootstrap org, and a second account whose org the first does not belong to.
type hubFixture struct {
	st                 store.Backend
	h                  http.Handler
	low, other         store.Account
	lowOrg, foreignOrg string
}

func newHubFixture(t *testing.T) hubFixture {
	t.Helper()
	clearTokenEnv(t)
	ctx := context.Background()
	st := openAuthStore(t)
	f := hubFixture{st: st, h: newAuthServer(t, st)}
	for _, a := range []struct {
		email   string
		account *store.Account
		org     *string
	}{{"low@example.com", &f.low, &f.lowOrg}, {"other@example.com", &f.other, &f.foreignOrg}} {
		account, err := Register(ctx, st, a.email, "password123", "x")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		orgs, err := st.OrgsByOwner(ctx, account.ID)
		if err != nil || len(orgs) != 1 {
			t.Fatalf("orgs = %+v, %v", orgs, err)
		}
		*a.account, *a.org = account, orgs[0].ID
	}
	return f
}

func (f hubFixture) mint(t *testing.T, req MintRequest) string {
	t.Helper()
	secret, _, err := Mint(context.Background(), f.st, req)
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	return secret
}

// issue posts to the token endpoint and returns the status and, on success,
// the new token's resolved identity.
func (f hubFixture) issue(t *testing.T, bearer string, body map[string]any) (int, AuthContext) {
	t.Helper()
	code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/token", bearer, body)
	if code != http.StatusOK {
		return code, AuthContext{}
	}
	secret, _ := dataMap(t, resp)["access_token"].(string)
	ac, err := Resolve(f.st, reqWith(secret))
	if err != nil {
		t.Fatalf("resolve issued token: %v", err)
	}
	return code, ac
}

// An org is something any account can create and own, so owning one must not
// raise a token above the role it was minted with.
func TestOrgRoleNeverRaisesTheTokenRole(t *testing.T) {
	f := newHubFixture(t)
	viewer := f.mint(t, MintRequest{Name: "v", Role: "viewer", AccountID: f.low.ID, OrgID: f.lowOrg})
	ac, err := Resolve(f.st, reqWith(viewer))
	if err != nil || ac.Role != Viewer {
		t.Fatalf("own-org viewer token = %v, %v; want viewer", ac.Role, err)
	}
	if _, child := f.issue(t, viewer, map[string]any{"account_id": f.low.ID, "role": "admin"}); child.Role != Viewer {
		t.Fatalf("viewer minted %v; want viewer", child.Role)
	}
}

func TestMintForAnOrgNeedsMembership(t *testing.T) {
	f := newHubFixture(t)
	tok := f.mint(t, MintRequest{Name: "v", Role: "viewer", AccountID: f.low.ID})
	if code, _ := f.issue(t, tok, map[string]any{"account_id": f.low.ID, "org_id": f.foreignOrg}); code != http.StatusForbidden {
		t.Fatalf("mint for a foreign org = %d; want 403", code)
	}
	code, ac := f.issue(t, tok, map[string]any{"account_id": f.low.ID, "org_id": f.lowOrg})
	if code != http.StatusOK || ac.OrgID != f.lowOrg {
		t.Fatalf("mint for own org = %d org %q; want 200 and %q", code, ac.OrgID, f.lowOrg)
	}
}

func TestOrgScopedTokenCannotWidenItsOrg(t *testing.T) {
	f := newHubFixture(t)
	scoped := f.mint(t, MintRequest{Name: "s", Role: "viewer", AccountID: f.low.ID, OrgID: f.lowOrg})
	code, ac := f.issue(t, scoped, map[string]any{"account_id": f.low.ID})
	if code != http.StatusOK || ac.OrgID != f.lowOrg {
		t.Fatalf("child without org_id = %d org %q; want inherited %q", code, ac.OrgID, f.lowOrg)
	}
	// Membership in the other org does not let an org-scoped token leave its own.
	if _, err := AddOrgMember(context.Background(), f.st, f.foreignOrg, f.low.ID, OrgRoleViewer); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.issue(t, scoped, map[string]any{"account_id": f.low.ID, "org_id": f.foreignOrg}); code != http.StatusForbidden {
		t.Fatalf("org-scoped mint for another org = %d; want 403", code)
	}
}

// A claim decides which org sees a project, so it is a server admin's call.
func TestOnlyAServerAdminClaimsResources(t *testing.T) {
	f := newHubFixture(t)
	claim := map[string]any{"resource_type": ResourceProject, "resource_id": "/srv/other-repo", "org_id": f.lowOrg}
	for name, req := range map[string]MintRequest{
		"viewer":           {Name: "v", Role: "viewer", AccountID: f.low.ID},
		"contributor":      {Name: "c", Role: "contributor", AccountID: f.low.ID},
		"org-scoped admin": {Name: "o", Role: "admin", AccountID: f.low.ID, OrgID: f.lowOrg},
	} {
		if code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/resource/claim", f.mint(t, req), claim); code != http.StatusForbidden {
			t.Fatalf("%s claim = %d %v; want 403", name, code, resp)
		}
	}
	admin := f.mint(t, MintRequest{Name: "a", Role: "admin", AccountID: f.other.ID})
	if code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/resource/claim", admin, claim); code != http.StatusOK {
		t.Fatalf("admin claim = %d %v; want 200", code, resp)
	}
}

// A token minted by a token may not outlive it: it expires no later, and
// revoking the minter, at any level above, disables it.
func TestMintedTokenDiesWithItsParent(t *testing.T) {
	f := newHubFixture(t)
	ctx := context.Background()
	parent, row, err := Mint(ctx, f.st, MintRequest{Name: "p", Role: "contributor", AccountID: f.low.ID, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	f.mint(t, MintRequest{Name: "bystander", Role: "admin"}) // keeps the gate on
	issue := func(bearer string, body map[string]any) string {
		t.Helper()
		body["account_id"], body["role"] = f.low.ID, "contributor"
		code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/token", bearer, body)
		if code != http.StatusOK {
			t.Fatalf("issue = %d %v", code, resp)
		}
		data := dataMap(t, resp)
		if exp, _ := data["expires_at"].(float64); int64(exp) == 0 || int64(exp) > row.ExpiresAt {
			t.Fatalf("child expires_at = %v; want at most the parent's %d", data["expires_at"], row.ExpiresAt)
		}
		secret, _ := data["access_token"].(string)
		return secret
	}
	child := issue(parent, map[string]any{})
	grandchild := issue(child, map[string]any{"ttl_secs": 86400})
	for name, secret := range map[string]string{"child": child, "grandchild": grandchild} {
		ac, err := Resolve(f.st, reqWith(secret))
		if err != nil || ac.Role != Contributor || len(ac.Scopes) != 0 {
			t.Fatalf("live %s = %+v, %v; want an unrestricted contributor", name, ac, err)
		}
	}
	if err := f.st.TokenRevoke(ctx, row.ID, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]string{"child": child, "grandchild": grandchild} {
		if _, err := Resolve(f.st, reqWith(secret)); !errors.Is(err, store.ErrTokenRevoked) {
			t.Fatalf("%s after the parent was revoked = %v; want ErrTokenRevoked", name, err)
		}
	}
}

// On a gated hub accounts are made by a server admin. The open local default
// still registers without a token.
func TestRegisterOnAGatedHubNeedsAServerAdmin(t *testing.T) {
	clearTokenEnv(t)
	st := openAuthStore(t)
	h := newAuthServer(t, st)
	register := func(email, bearer string) int {
		t.Helper()
		code, _ := doJSON(t, h, "POST", "/api/v1/auth/register", bearer, map[string]string{
			"email": email, "password": "password123", "name": "n",
		})
		return code
	}
	if code := register("open@example.com", ""); code != http.StatusOK {
		t.Fatalf("open-mode register = %d; want 200", code)
	}
	if _, err := CreateSiteAdmin(context.Background(), st, "root@example.com", "password123"); err != nil {
		t.Fatal(err)
	}
	if code := register("anon@example.com", ""); code != http.StatusBadRequest {
		t.Fatalf("anonymous register on a gated hub = %d; want the missing-bearer refusal", code)
	}
	viewer, _, err := Mint(context.Background(), st, MintRequest{Name: "v", Role: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	if code := register("viewer@example.com", viewer); code != http.StatusForbidden {
		t.Fatalf("viewer register = %d; want 403", code)
	}
	admin, _, err := Mint(context.Background(), st, MintRequest{Name: "a", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if code := register("by-admin@example.com", admin); code != http.StatusOK {
		t.Fatalf("admin register = %d; want 200", code)
	}
}

// A scoped admin manages only what is inside its own scope; a server admin keeps
// full rights.
func TestScopedAdminManagesOnlyItsOwnScope(t *testing.T) {
	f := newHubFixture(t)
	ctx := context.Background()
	// The account also administers the other org, through membership.
	if _, err := AddOrgMember(ctx, f.st, f.foreignOrg, f.low.ID, OrgRoleAdmin); err != nil {
		t.Fatal(err)
	}
	mint := func(req MintRequest) (string, string) {
		t.Helper()
		secret, row, err := Mint(ctx, f.st, req)
		if err != nil {
			t.Fatal(err)
		}
		return secret, row.ID
	}
	_, server := mint(MintRequest{Name: "server", Role: "admin"})
	_, unscopedOwn := mint(MintRequest{Name: "unscoped-own", Role: "admin", AccountID: f.low.ID})
	_, foreign := mint(MintRequest{Name: "foreign", Role: "viewer", OrgID: f.foreignOrg})
	_, inside := mint(MintRequest{Name: "inside", Role: "viewer", OrgID: f.lowOrg})
	callers := map[string]MintRequest{
		"org admin":            {Name: "oa", Role: "admin", OrgID: f.lowOrg},
		"org admin of account": {Name: "oaa", Role: "admin", AccountID: f.low.ID, OrgID: f.lowOrg},
		"project admin":        {Name: "pa", Role: "admin", Scopes: []string{"project:alpha"}},
	}
	revoked := func(id string) bool {
		t.Helper()
		rows, err := f.st.TokenList(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == id {
				return row.RevokedAt != 0
			}
		}
		t.Fatalf("token %s is gone", id)
		return false
	}
	outside := map[string]string{"server": server, "unscoped own": unscopedOwn, "foreign org": foreign}
	for name, req := range callers {
		bearer, _ := mint(req)
		for target, id := range outside {
			code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/token/revoke", bearer, map[string]string{"token_id": id})
			if code == http.StatusOK && resp["data"] != false || revoked(id) {
				t.Fatalf("%s revoked the %s token: %d %v", name, target, code, resp)
			}
		}
		_, resp := doJSON(t, f.h, "GET", "/api/v1/auth/token", bearer, nil)
		rows, _ := resp["data"].([]any)
		for _, row := range rows {
			id, _ := row.(map[string]any)["id"].(string)
			for target, out := range outside {
				if id == out {
					t.Fatalf("%s lists the %s token", name, target)
				}
			}
		}
	}

	scoped, _ := mint(callers["org admin of account"])
	member := map[string]string{"account_id": f.other.ID, "role": "viewer"}
	for _, c := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"POST", "/api/v1/auth/org/" + f.foreignOrg + "/member", member, http.StatusForbidden},
		{"GET", "/api/v1/auth/org/" + f.foreignOrg + "/members", nil, http.StatusForbidden},
		{"POST", "/api/v1/auth/org/" + f.lowOrg + "/member", member, http.StatusOK},
		{"GET", "/api/v1/auth/org/" + f.lowOrg + "/members", nil, http.StatusOK},
	} {
		if code, resp := doJSON(t, f.h, c.method, c.path, scoped, c.body); code != c.want {
			t.Fatalf("org-scoped %s %s = %d %v; want %d", c.method, c.path, code, resp, c.want)
		}
	}

	// Inside its org the scoped admin revokes; the server admin reaches anything.
	orgAdmin, _ := mint(callers["org admin"])
	serverAdmin, _ := mint(MintRequest{Name: "server-2", Role: "admin"})
	for bearer, id := range map[string]string{orgAdmin: inside, serverAdmin: foreign} {
		if _, resp := doJSON(t, f.h, "POST", "/api/v1/auth/token/revoke", bearer, map[string]string{"token_id": id}); resp["data"] != true || !revoked(id) {
			t.Fatalf("revoke inside the caller's rights = %v", resp)
		}
	}
}

// A scoped token could not manage an org it created, so it may not create one.
func TestScopedTokenCannotCreateAnOrg(t *testing.T) {
	f := newHubFixture(t)
	for name, req := range map[string]MintRequest{
		"org-scoped":     {Name: "o", Role: "admin", AccountID: f.low.ID, OrgID: f.lowOrg},
		"project-scoped": {Name: "p", Role: "admin", AccountID: f.low.ID, Scopes: []string{"project:alpha"}},
	} {
		if code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/org", f.mint(t, req), "New org"); code != http.StatusForbidden {
			t.Errorf("%s create org = %d %v; want 403", name, code, resp)
		}
	}
	unscoped := f.mint(t, MintRequest{Name: "u", Role: "viewer", AccountID: f.low.ID})
	if code, resp := doJSON(t, f.h, "POST", "/api/v1/auth/org", unscoped, "New org"); code != http.StatusOK {
		t.Fatalf("unscoped create org = %d %v; want 200", code, resp)
	}
}

// A token minted by an environment token has no row to revoke, so it ends when
// that environment token is rotated, and so does everything it minted.
func TestEnvTokenChildrenDieWithTheEnvToken(t *testing.T) {
	clearTokenEnv(t)
	st := openAuthStore(t)
	h := newAuthServer(t, st)
	t.Setenv("LEANKG_TOKEN_CONTRIBUTOR", "env-before")
	issue := func(bearer string) string {
		t.Helper()
		code, resp := doJSON(t, h, "POST", "/api/v1/auth/token", bearer, map[string]any{"role": "contributor", "name": "n"})
		if code != http.StatusOK {
			t.Fatalf("issue = %d %v", code, resp)
		}
		secret, _ := dataMap(t, resp)["access_token"].(string)
		return secret
	}
	child := issue("env-before")
	grandchild := issue(child)
	both := map[string]string{"child": child, "grandchild": grandchild}
	for name, secret := range both {
		ac, err := Resolve(st, reqWith(secret))
		if err != nil || ac.Role != Contributor || len(ac.Scopes) != 0 {
			t.Fatalf("live %s = %+v, %v; want an unrestricted contributor", name, ac, err)
		}
	}
	rows, err := st.TokenList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if got := summarizeToken(row).Scopes; strings.Contains(strings.Join(got, " "), "env") {
			t.Errorf("the listing shows the environment token's hash: %v", got)
		}
	}
	for what, env := range map[string][2]string{
		"rotated": {"env-after", ""},
		"demoted": {"", "env-before"},
	} {
		t.Setenv("LEANKG_TOKEN_CONTRIBUTOR", env[0])
		t.Setenv("LEANKG_TOKEN_VIEWER", env[1])
		for name, secret := range both {
			if _, err := Resolve(st, reqWith(secret)); !errors.Is(err, store.ErrTokenRevoked) {
				t.Errorf("%s with the environment token %s = %v; want ErrTokenRevoked", name, what, err)
			}
		}
	}
}
