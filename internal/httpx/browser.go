package httpx

import (
	"context"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/FreePeak/LeanKG/internal/servebind"
)

// BrowserGuard keeps a web page from driving this server through its user's
// browser. Clients that are not browsers send neither Origin nor fetch metadata
// and pass through. It refuses:
//
//   - a Host that is not loopback on a loopback connection while open reports
//     that the server authenticates nobody (DNS rebinding makes a page
//     same-origin with this server, and only Host still names its site);
//   - a cross-origin state-changing request (http.CrossOriginProtection);
//   - a browser's body in a type a page may post without a preflight.
//
// A nil open means there is no gate at all. exempt is one path that carries its
// own credential and passes untouched.
func BrowserGuard(open func(context.Context) bool, exempt string, next http.Handler) http.Handler {
	crossOrigin := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == exempt {
			next.ServeHTTP(w, r)
			return
		}
		if reachedOnLoopback(r) && !loopbackHost(r.Host) && (open == nil || open(r.Context())) {
			WriteMessage(w, http.StatusForbidden, "forbidden: an open server answers on loopback only to a localhost or loopback-address Host; configure a token to serve other names")
			return
		}
		if err := crossOrigin.Check(r); err != nil {
			WriteMessage(w, http.StatusForbidden, "forbidden: "+err.Error())
			return
		}
		fromBrowser := r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != ""
		if fromBrowser && r.ContentLength != 0 && !protocolContentType(r.Header.Get("Content-Type")) {
			WriteMessage(w, http.StatusUnsupportedMediaType, "a browser request body must be application/json")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// reachedOnLoopback reports whether the connection's server side is loopback.
func reachedOnLoopback(r *http.Request) bool {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	return ok && servebind.IsLoopback(addr.String())
}

// loopbackHost reports whether a Host header names this machine.
func loopbackHost(host string) bool {
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(strings.Trim(host, "[]"), "0")
	}
	return servebind.IsLoopback(strings.ToLower(host))
}

// protocolContentType reports whether value is a body type the MCP, REST and
// ConnectRPC surfaces speak. None of them is a type a page may send to another
// origin without a preflight.
func protocolContentType(value string) bool {
	t, _, err := mime.ParseMediaType(value)
	if err != nil {
		return false
	}
	return t == "application/json" || t == "application/proto" ||
		strings.HasSuffix(t, "+json") || strings.HasSuffix(t, "+proto") ||
		strings.HasPrefix(t, "application/grpc")
}
