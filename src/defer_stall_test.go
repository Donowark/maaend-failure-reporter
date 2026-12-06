package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeferOnlyWhenAllRoutesStallBeforeHeaders(t *testing.T) {
	for _, route := range []string{"all blocked", "/api/heartbeat", "/api/config", "/api/interface", "/api/maa/state"} {
		t.Run(route, func(t *testing.T) {
			var reads atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/maa/state" {
					reads.Add(1)
				}
				if r.URL.Path == route {
					http.NotFound(w, r)
					return
				}
				<-r.Context().Done()
			}))
			defer srv.Close()
			c := testClient(t)
			c.deferOnStall = true
			c.recoveryTimeout = 50 * time.Millisecond
			_, err := fetchWithClient(context.Background(), serverPort(t, srv), c)
			wantDefer := route == "all blocked"
			if err == nil || errors.Is(err, errDeferOnStall) != wantDefer {
				t.Fatal(err)
			}
			expected := int32(2)
			if wantDefer || route == "/api/maa/state" {
				expected = 1
			}
			if reads.Load() != expected {
				t.Fatal(reads.Load(), expected)
			}
		})
	}
}
