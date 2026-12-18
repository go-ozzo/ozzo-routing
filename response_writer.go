package routing

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
)

// responseTracker records whether the response of one request has started and
// forwards writes to the ResponseWriter supplied by the HTTP server. Context
// keeps a pointer to the tracker for the whole request, so the state stays
// reachable when middleware replaces Context.Response with a delegating
// wrapper such as access.LogResponseWriter.
type responseTracker struct {
	http.ResponseWriter
	started bool
}

// WriteHeader forwards the status code to the underlying writer. Informational
// responses (100-199 except 101 Switching Protocols) do not start the response,
// matching net/http. A valid final status marks the response as started before
// it is delegated; invalid codes are left to the underlying writer to reject,
// so a panic from a bad code does not leave the tracker in a false state.
// Repeated final statuses are still forwarded: application bugs keep producing
// net/http's own diagnostics.
func (t *responseTracker) WriteHeader(code int) {
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		t.ResponseWriter.WriteHeader(code)
		return
	}
	if code >= 100 && code <= 999 {
		t.started = true
	}
	t.ResponseWriter.WriteHeader(code)
}

// Write starts the response even for a zero-length body, as net/http does.
func (t *responseTracker) Write(p []byte) (int, error) {
	t.started = true
	return t.ResponseWriter.Write(p)
}

// WriteString makes the wrapper behave as the underlying writer for
// io.WriteString and other io.StringWriter users, with the same commitment
// rule as Write.
func (t *responseTracker) WriteString(s string) (int, error) {
	t.started = true
	if sw, ok := t.ResponseWriter.(io.StringWriter); ok {
		return sw.WriteString(s)
	}
	return t.ResponseWriter.Write([]byte(s))
}

// FlushError flushes the response and marks it as started when flushing is
// supported. It resolves the underlying writer with the same rules as
// http.ResponseController.Flush (FlushError, then Flusher, then Unwrap), so a
// flush reached through an Unwrap chain cannot bypass the tracker. A writer
// commits the status line (200 if none was set) before flushing and may fail or
// panic afterwards, so the flag is set before delegation and rolled back only
// when the writer reports http.ErrNotSupported and the response had not started
// before.
func (t *responseTracker) FlushError() error {
	rw := t.ResponseWriter
	for {
		switch r := rw.(type) {
		case interface{ FlushError() error }:
			wasStarted := t.started
			t.started = true
			err := r.FlushError()
			if errors.Is(err, http.ErrNotSupported) && !wasStarted {
				t.started = false
			}
			return err
		case http.Flusher:
			t.started = true
			r.Flush()
			return nil
		case interface{ Unwrap() http.ResponseWriter }:
			rw = r.Unwrap()
			if rw == nil {
				return errNotSupported()
			}
		default:
			return errNotSupported()
		}
	}
}

// flush implements a direct http.Flusher.Flush call: it marks the response as
// started and invokes the underlying Flusher method itself, so a writer that
// implements both Flush and FlushError observes the method the handler called.
func (t *responseTracker) flush() {
	t.started = true
	t.ResponseWriter.(http.Flusher).Flush()
}

// Unwrap returns the immediate underlying writer for http.ResponseController
// and middleware that look for optional interfaces.
func (t *responseTracker) Unwrap() http.ResponseWriter {
	return t.ResponseWriter
}

// hijack takes over the connection through the underlying writer, or through a
// writer in its Unwrap chain. The response counts as started only when the
// hijack succeeds.
func (t *responseTracker) hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(t.ResponseWriter).Hijack()
	if err == nil {
		t.started = true
	}
	return conn, rw, err
}

// readFrom uses the underlying ReaderFrom fast path and starts the response
// only when at least one byte was copied: an empty source need not commit a
// response.
func (t *responseTracker) readFrom(r io.Reader) (int64, error) {
	n, err := t.ResponseWriter.(io.ReaderFrom).ReadFrom(r)
	if n > 0 {
		t.started = true
	}
	return n, err
}

func (t *responseTracker) push(target string, opts *http.PushOptions) error {
	return t.ResponseWriter.(http.Pusher).Push(target, opts)
}

func (t *responseTracker) closeNotify() <-chan bool {
	return t.ResponseWriter.(http.CloseNotifier).CloseNotify() //nolint:staticcheck // CloseNotifier is deprecated, but existing code still asserts it on Context.Response.
}

func errNotSupported() error {
	return fmt.Errorf("%w", http.ErrNotSupported)
}

const (
	capFlusher uint8 = 1 << iota
	capHijacker
	capPusher
	capCloseNotifier
	capReaderFrom
)

// newResponseWriter returns the facade for the writer wrapped by t. The facade
// exposes exactly the optional interfaces of the underlying writer:
// http.Flusher, http.Hijacker, http.Pusher, http.CloseNotifier and io.ReaderFrom,
// so existing type assertions on Context.Response keep working. http.Hijacker is
// also exposed when hijacking is reachable through an Unwrap chain, so
// http.ResponseController.Hijack cannot reach the underlying writer past the
// tracker. Unwrap, io.StringWriter and FlushError are always present.
func newResponseWriter(t *responseTracker) http.ResponseWriter {
	w := t.ResponseWriter
	var caps uint8
	if _, ok := w.(http.Flusher); ok {
		caps |= capFlusher
	}
	if canHijack(w) {
		caps |= capHijacker
	}
	if _, ok := w.(http.Pusher); ok {
		caps |= capPusher
	}
	if _, ok := w.(http.CloseNotifier); ok { //nolint:staticcheck // CloseNotifier is deprecated, but existing code still asserts it on Context.Response.
		caps |= capCloseNotifier
	}
	if _, ok := w.(io.ReaderFrom); ok {
		caps |= capReaderFrom
	}
	return responseWriters[caps](t)
}

// maxUnwrapDepth bounds capability discovery along an Unwrap chain so a
// malformed writer whose Unwrap forms a cycle cannot hang Context.init.
const maxUnwrapDepth = 32

// canHijack reports whether w or a writer it unwraps to implements http.Hijacker.
func canHijack(w http.ResponseWriter) bool {
	for i := 0; w != nil && i < maxUnwrapDepth; i++ {
		switch r := w.(type) {
		case http.Hijacker:
			return true
		case interface{ Unwrap() http.ResponseWriter }:
			w = r.Unwrap()
		default:
			return false
		}
	}
	return false
}

// responseWriters is the 2^5 matrix of the optional interfaces, indexed by the
// cap* bit set of the underlying writer: 1 http.Flusher, 2 http.Hijacker,
// 4 http.Pusher, 8 http.CloseNotifier, 16 io.ReaderFrom.
var responseWriters = [32]func(*responseTracker) http.ResponseWriter{
	func(t *responseTracker) http.ResponseWriter { return responseWriter{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterF{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterH{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFH{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterP{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFP{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHP{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHP{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterPC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFPC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHPC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHPC{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterPR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFPR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHPR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHPR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterPCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFPCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterHPCR{t} },
	func(t *responseTracker) http.ResponseWriter { return responseWriterFHPCR{t} },
}

type responseWriter struct{ *responseTracker }

type responseWriterF struct{ *responseTracker }

func (w responseWriterF) Flush() { w.flush() }

type responseWriterH struct{ *responseTracker }

func (w responseWriterH) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }

type responseWriterFH struct{ *responseTracker }

func (w responseWriterFH) Flush()                                       { w.flush() }
func (w responseWriterFH) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }

type responseWriterP struct{ *responseTracker }

func (w responseWriterP) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}

type responseWriterFP struct{ *responseTracker }

func (w responseWriterFP) Flush() { w.flush() }
func (w responseWriterFP) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}

type responseWriterHP struct{ *responseTracker }

func (w responseWriterHP) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHP) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}

type responseWriterFHP struct{ *responseTracker }

func (w responseWriterFHP) Flush()                                       { w.flush() }
func (w responseWriterFHP) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHP) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}

type responseWriterC struct{ *responseTracker }

func (w responseWriterC) CloseNotify() <-chan bool { return w.closeNotify() }

type responseWriterFC struct{ *responseTracker }

func (w responseWriterFC) Flush()                   { w.flush() }
func (w responseWriterFC) CloseNotify() <-chan bool { return w.closeNotify() }

type responseWriterHC struct{ *responseTracker }

func (w responseWriterHC) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHC) CloseNotify() <-chan bool                     { return w.closeNotify() }

type responseWriterFHC struct{ *responseTracker }

func (w responseWriterFHC) Flush()                                       { w.flush() }
func (w responseWriterFHC) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHC) CloseNotify() <-chan bool                     { return w.closeNotify() }

type responseWriterPC struct{ *responseTracker }

func (w responseWriterPC) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterPC) CloseNotify() <-chan bool { return w.closeNotify() }

type responseWriterFPC struct{ *responseTracker }

func (w responseWriterFPC) Flush() { w.flush() }
func (w responseWriterFPC) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterFPC) CloseNotify() <-chan bool { return w.closeNotify() }

type responseWriterHPC struct{ *responseTracker }

func (w responseWriterHPC) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHPC) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterHPC) CloseNotify() <-chan bool { return w.closeNotify() }

type responseWriterFHPC struct{ *responseTracker }

func (w responseWriterFHPC) Flush()                                       { w.flush() }
func (w responseWriterFHPC) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHPC) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterFHPC) CloseNotify() <-chan bool { return w.closeNotify() }

type responseWriterR struct{ *responseTracker }

func (w responseWriterR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterFR struct{ *responseTracker }

func (w responseWriterFR) Flush()                              { w.flush() }
func (w responseWriterFR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterHR struct{ *responseTracker }

func (w responseWriterHR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHR) ReadFrom(r io.Reader) (int64, error)          { return w.readFrom(r) }

type responseWriterFHR struct{ *responseTracker }

func (w responseWriterFHR) Flush()                                       { w.flush() }
func (w responseWriterFHR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHR) ReadFrom(r io.Reader) (int64, error)          { return w.readFrom(r) }

type responseWriterPR struct{ *responseTracker }

func (w responseWriterPR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterPR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterFPR struct{ *responseTracker }

func (w responseWriterFPR) Flush() { w.flush() }
func (w responseWriterFPR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterFPR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterHPR struct{ *responseTracker }

func (w responseWriterHPR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHPR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterHPR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterFHPR struct{ *responseTracker }

func (w responseWriterFHPR) Flush()                                       { w.flush() }
func (w responseWriterFHPR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHPR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterFHPR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterCR struct{ *responseTracker }

func (w responseWriterCR) CloseNotify() <-chan bool            { return w.closeNotify() }
func (w responseWriterCR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterFCR struct{ *responseTracker }

func (w responseWriterFCR) Flush()                              { w.flush() }
func (w responseWriterFCR) CloseNotify() <-chan bool            { return w.closeNotify() }
func (w responseWriterFCR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterHCR struct{ *responseTracker }

func (w responseWriterHCR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHCR) CloseNotify() <-chan bool                     { return w.closeNotify() }
func (w responseWriterHCR) ReadFrom(r io.Reader) (int64, error)          { return w.readFrom(r) }

type responseWriterFHCR struct{ *responseTracker }

func (w responseWriterFHCR) Flush()                                       { w.flush() }
func (w responseWriterFHCR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHCR) CloseNotify() <-chan bool                     { return w.closeNotify() }
func (w responseWriterFHCR) ReadFrom(r io.Reader) (int64, error)          { return w.readFrom(r) }

type responseWriterPCR struct{ *responseTracker }

func (w responseWriterPCR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterPCR) CloseNotify() <-chan bool            { return w.closeNotify() }
func (w responseWriterPCR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterFPCR struct{ *responseTracker }

func (w responseWriterFPCR) Flush() { w.flush() }
func (w responseWriterFPCR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterFPCR) CloseNotify() <-chan bool            { return w.closeNotify() }
func (w responseWriterFPCR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterHPCR struct{ *responseTracker }

func (w responseWriterHPCR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterHPCR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterHPCR) CloseNotify() <-chan bool            { return w.closeNotify() }
func (w responseWriterHPCR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }

type responseWriterFHPCR struct{ *responseTracker }

func (w responseWriterFHPCR) Flush()                                       { w.flush() }
func (w responseWriterFHPCR) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }
func (w responseWriterFHPCR) Push(target string, opts *http.PushOptions) error {
	return w.push(target, opts)
}
func (w responseWriterFHPCR) CloseNotify() <-chan bool            { return w.closeNotify() }
func (w responseWriterFHPCR) ReadFrom(r io.Reader) (int64, error) { return w.readFrom(r) }
