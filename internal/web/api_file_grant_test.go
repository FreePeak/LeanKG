package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
)

// The sibling-mount probe over LEANKG_PROJECT_DIRS ignores grants, so a caller
// limited to some projects reads only below the root it was routed to.
func TestFileSiblingMountsNeedAnUnlimitedCaller(t *testing.T) {
	other := fileProject(t, map[string]string{"private.go": "package canary\n"})
	mine := fileProject(t, map[string]string{"own.go": "package mine\n"})
	t.Setenv("LEANKG_PROJECT_DIRS", mine+","+other)
	h := APIHandler(nil, nil, WithProjectDir(mine))
	limited := &auth.AuthContext{Via: auth.ViaAnonymous}
	org := &auth.AuthContext{OrgID: "org-a"}
	for _, ac := range []*auth.AuthContext{limited, org} {
		for _, path := range []string{"private.go", other + "/private.go"} {
			if code, body := getFileAs(h, path, ac); code == http.StatusOK || strings.Contains(body, "canary") {
				t.Errorf("limited caller read %q of another project: %d %s", path, code, body)
			}
		}
		if code, body := getFileAs(h, "own.go", ac); code != http.StatusOK {
			t.Errorf("limited caller, own file: %d %s", code, body)
		}
	}
	if code, body := getFileAs(h, "private.go", nil); code != http.StatusOK {
		t.Fatalf("an unlimited caller keeps the sibling mounts: %d %s", code, body)
	}
}
