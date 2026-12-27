package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/webhook"
)

// halfRequest sends a POST's headers and the first send bytes of body.
func halfRequest(t *testing.T, addr, path, bearer, body string, send int) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	// A bound on the test itself, far above the injected server limit.
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	head := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: %d\r\n", path, len(body))
	if bearer != "" {
		head += "Authorization: Bearer " + bearer + "\r\n"
	}
	if _, err := io.WriteString(conn, head+"\r\n"+body[:send]); err != nil {
		t.Fatal(err)
	}
	return conn
}

// A body that stalls on a route nobody has authenticated for is cut off; an
// authenticated upload and a long response are not.
func TestServeBoundsUnauthenticatedBodies(t *testing.T) {
	st := hubStore(t)
	token := hubMint(t, st, auth.MintRequest{Name: "c", Role: "contributor"})
	release, streamErr := make(chan struct{}), make(chan error, 1)
	api := auth.Require(auth.Contributor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/stream" {
			<-release
			streamErr <- r.Context().Err()
		}
	}))
	hook := webhook.Handler(webhook.Config{Secret: "s3cret", Resolve: func(string) (string, bool) { return "", false },
		Go: func(func(context.Context)) {}, Logf: t.Logf})
	addr := hubServe(t, endpoint{h: restRoot(st, false, nil, hook, api), open: openGate(st), bodyTimeout: 300 * time.Millisecond})

	const body = `{"email":"a@example.com","password":"password123"}`
	// Both start before the stalled ones, so their limit would have passed too.
	upload := halfRequest(t, addr, "/push", token, body, 5)
	stream := halfRequest(t, addr, "/stream", token, body, len(body))
	for name, path := range map[string]string{
		"webhook": webhook.Path, "login": "/api/v1/auth/login", "gated route without a token": "/push",
	} {
		conn := halfRequest(t, addr, path, "", body, 5)
		var timeout net.Error
		if _, err := io.ReadAll(conn); errors.As(err, &timeout) && timeout.Timeout() {
			t.Fatalf("%s: the stalled body still holds the connection", name)
		}
	}

	status := func(conn net.Conn) int {
		t.Helper()
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if _, err := io.WriteString(upload, body[5:]); err != nil {
		t.Fatal(err)
	}
	if code := status(upload); code != http.StatusOK {
		t.Fatalf("slow authenticated upload = %d; want 200", code)
	}
	close(release)
	if err := <-streamErr; err != nil {
		t.Fatalf("long response was cancelled: %v", err)
	}
	if code := status(stream); code != http.StatusOK {
		t.Fatalf("long response = %d; want 200", code)
	}
}
