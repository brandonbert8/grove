package router

import (
	"bufio"
	"io"
	"net"
	"net/http"
)

// Writer is a capability-preserving http.ResponseWriter wrapper for
// middleware. Embed it (or use Wrap) so Flush, Hijack, Push, ReadFrom,
// and Unwrap keep working through logging, compression, mapping, timeout,
// and metrics wrappers instead of silently degrading the connection.
//
// Unsupported optional interfaces return http.ErrNotSupported rather than
// panicking; http.ResponseController also traverses Unwrap.
type Writer struct {
	http.ResponseWriter
}

// Wrap returns w as a *Writer, reusing an existing wrapper.
func Wrap(w http.ResponseWriter) *Writer {
	if w == nil {
		return nil
	}
	if ww, ok := w.(*Writer); ok {
		return ww
	}
	return &Writer{ResponseWriter: w}
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (w *Writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush implements http.Flusher when the underlying writer does.
func (w *Writer) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack implements http.Hijacker when the underlying writer does.
func (w *Writer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// Push implements http.Pusher when the underlying writer does.
func (w *Writer) Push(target string, opts *http.PushOptions) error {
	if p, ok := w.ResponseWriter.(http.Pusher); ok {
		return p.Push(target, opts)
	}
	return http.ErrNotSupported
}

// ReadFrom implements io.ReaderFrom. It copies through Write when the
// underlying writer has no ReaderFrom, so buffering wrappers still see
// the bytes.
func (w *Writer) ReadFrom(r io.Reader) (int64, error) {
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(struct{ io.Writer }{w}, r)
}
