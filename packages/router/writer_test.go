package router

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type capabilityWriter struct {
	http.ResponseWriter
	flushed  bool
	hijacked bool
	pushed   bool
	copied   int64
}

func (w *capabilityWriter) Flush() { w.flushed = true }

func (w *capabilityWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, nil
}

func (w *capabilityWriter) Push(string, *http.PushOptions) error {
	w.pushed = true
	return nil
}

func (w *capabilityWriter) ReadFrom(r io.Reader) (int64, error) {
	n, err := io.Copy(io.Discard, r)
	w.copied = n
	return n, err
}

func TestWriterPreservesCapabilities(t *testing.T) {
	base := &capabilityWriter{ResponseWriter: httptest.NewRecorder()}
	w := Wrap(base)

	w.Flush()
	if !base.flushed {
		t.Fatal("Flush did not reach the underlying writer")
	}
	if _, _, err := w.Hijack(); err != nil || !base.hijacked {
		t.Fatalf("Hijack = %v, hijacked=%v", err, base.hijacked)
	}
	if err := w.Push("/asset.js", nil); err != nil || !base.pushed {
		t.Fatalf("Push = %v, pushed=%v", err, base.pushed)
	}
	n, err := w.ReadFrom(strings.NewReader("hello"))
	if err != nil || n != 5 || base.copied != 5 {
		t.Fatalf("ReadFrom = %d, %v (copied %d)", n, err, base.copied)
	}
	if w.Unwrap() != base {
		t.Fatal("Unwrap did not expose the underlying writer")
	}
}

func TestWriterUnsupportedReturnsErrNotSupported(t *testing.T) {
	rec := httptest.NewRecorder()
	w := Wrap(rec)

	if _, _, err := w.Hijack(); !errors.Is(err, http.ErrNotSupported) {
		t.Fatalf("Hijack error = %v, want ErrNotSupported", err)
	}
	if err := w.Push("/x", nil); !errors.Is(err, http.ErrNotSupported) {
		t.Fatalf("Push error = %v, want ErrNotSupported", err)
	}
	if n, err := w.ReadFrom(strings.NewReader("body")); err != nil || n != 4 {
		t.Fatalf("ReadFrom = %d, %v", n, err)
	}
	if rec.Body.String() != "body" {
		t.Fatalf("fallback ReadFrom wrote %q", rec.Body.String())
	}
}

type requestKey struct{}

func TestContextSetRequestRefreshesHelpers(t *testing.T) {
	c := NewContext(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/old?q=1", nil))
	if got := c.Query("q"); got != "1" {
		t.Fatalf("Query before SetRequest = %q", got)
	}

	r := httptest.NewRequest(http.MethodGet, "/new?q=2", nil)
	r = r.WithContext(context.WithValue(r.Context(), requestKey{}, "v"))
	c.SetRequest(r)

	if c.Request() != r {
		t.Fatal("SetRequest did not replace the request")
	}
	if got := c.Query("q"); got != "2" {
		t.Fatalf("Query after SetRequest = %q, want 2", got)
	}
	if got, _ := c.Request().Context().Value(requestKey{}).(string); got != "v" {
		t.Fatalf("request context value = %q", got)
	}
}
