package httpx

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// UIOriginsEnv names the comma-separated origins allowed to call the UI
// listeners from a browser page hosted elsewhere.
const UIOriginsEnv = "LEANKG_UI_ORIGINS"

// ParseOrigins parses a comma-separated allowlist of exact origins: scheme
// http or https, a host, an optional port, and nothing else. Empty entries are
// skipped. A wildcard, a path, a query, a fragment, userinfo or a missing
// scheme is an error, so a typo fails at startup instead of silently widening
// or narrowing the allowlist.
func ParseOrigins(raw string) ([]string, error) {
	var out []string
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		u, err := url.Parse(entry)
		if err != nil || strings.Contains(entry, "*") ||
			(u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
			u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return nil, fmt.Errorf("%s: %q is not an exact origin (want scheme://host[:port], http or https, no path, query, fragment or wildcard)", UIOriginsEnv, entry)
		}
		out = append(out, strings.ToLower(u.Scheme+"://"+u.Host))
	}
	return out, nil
}

// CORS lets a browser page served from one of origins call next. A request
// whose Origin is exactly in the list gets that origin echoed in
// Access-Control-Allow-Origin (with Vary: Origin); a preflight from it is
// answered here with 204 and never reaches next, so it needs no token. It
// never sends Access-Control-Allow-Credentials and never sends *: the caller
// authenticates with an Authorization header the page sets itself, not with
// ambient cookies. Any other request, and every request when origins is
// empty, passes through unchanged.
func CORS(origins []string, next http.Handler) http.Handler {
	if len(origins) == 0 {
		return next
	}
	allowed := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		allowed[o] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if _, ok := allowed[origin]; !ok {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Add("Vary", "Origin")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET, POST")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF-Token")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
