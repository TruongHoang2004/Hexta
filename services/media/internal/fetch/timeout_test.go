package fetch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIdleTimeoutWithinLongerTransferBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher := w.(http.Flusher)
		switch r.URL.Path {
		case "/steady": // 10 chunks, 30ms apart: longer than the idle timeout in total, but never idle
			for i := 0; i < 10; i++ {
				w.Write([]byte("0123456789"))
				flusher.Flush()
				time.Sleep(30 * time.Millisecond)
			}
		case "/stall":
			w.Write([]byte("start"))
			flusher.Flush()
			time.Sleep(500 * time.Millisecond)
		case "/no-response":
			time.Sleep(500 * time.Millisecond)
		}
	}))
	defer srv.Close()
	f := NewWithTransport(testPolicy(), srv.Client().Transport)
	f.Idle, f.Transfer = 100*time.Millisecond, 5*time.Second
	var buf bytes.Buffer
	if n, err := f.Fetch(context.Background(), srv.URL+"/steady", 1000, &buf); err != nil || n != 100 {
		t.Fatal("a slow but steady transfer must finish", n, err)
	}
	var fe *Error
	for _, path := range []string{"/stall", "/no-response"} {
		if _, err := f.Fetch(context.Background(), srv.URL+path, 1000, io.Discard); !errors.As(err, &fe) || fe.Code != "idle_timeout" || !fe.Retry {
			t.Fatal(path, err)
		}
	}
	f.Idle, f.Transfer = time.Second, 150*time.Millisecond
	if _, err := f.Fetch(context.Background(), srv.URL+"/steady", 1000, io.Discard); !errors.As(err, &fe) || fe.Code != "timeout" {
		t.Fatal("the transfer budget still bounds the whole download", err)
	}
}
