package internal

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// TestRetry_ConnectionReset: a GET whose connection the server resets (the
// API restarting after a reload) is retried; a POST is not.
func TestRetry_ConnectionReset(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			raw := conn
			if tc, ok := conn.(*tls.Conn); ok {
				raw = tc.NetConn()
			}
			_ = raw.(*net.TCPConn).SetLinger(0)
			_ = raw.Close()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	rt := &retryTransport{next: srv.Client().Transport, maxRetries: 3}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, http.NoBody)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("GET not retried: %v (calls %d)", err, calls.Load())
	}
	_ = resp.Body.Close()

	calls.Store(0)
	req, _ = http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL, http.NoBody)
	resp, err = rt.RoundTrip(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	if err == nil || calls.Load() != 1 {
		t.Fatalf("POST after a reset: err=%v calls=%d, want an error after one call", err, calls.Load())
	}
}
