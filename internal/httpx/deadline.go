package httpx

import (
	"context"
	"net/http"
	"time"
)

type liftKey struct{}

// BodyDeadline gives a request body timeout to arrive, so a client that stalls
// cannot hold a connection for ever. A gate that has authenticated the caller
// removes the limit with LiftBodyDeadline. Responses are not bounded, and a body
// read to its end ends the limit by itself (net/http then resets the read
// deadline), so long streams are unaffected.
func BodyDeadline(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Without a body net/http is already reading ahead to notice a client
		// that leaves, and a deadline would cancel the request.
		if r.ContentLength != 0 {
			conn := http.NewResponseController(w)
			if conn.SetReadDeadline(time.Now().Add(timeout)) == nil {
				lift := func() { _ = conn.SetReadDeadline(time.Time{}) }
				r = r.WithContext(context.WithValue(r.Context(), liftKey{}, lift))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// LiftBodyDeadline removes the BodyDeadline limit of the request ctx belongs to,
// if it has one. Call it before reading the body.
func LiftBodyDeadline(ctx context.Context) {
	if lift, ok := ctx.Value(liftKey{}).(func()); ok {
		lift()
	}
}
