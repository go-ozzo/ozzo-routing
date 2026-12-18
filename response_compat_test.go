package routing

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// capRecorder is an http.ResponseWriter that records every call it receives.
type capRecorder struct {
	header http.Header
	calls  []string
}

func (r *capRecorder) Header() http.Header { return r.header }

func (r *capRecorder) Write(p []byte) (int, error) {
	r.calls = append(r.calls, "Write:"+string(p))
	return len(p), nil
}

func (r *capRecorder) WriteHeader(status int) {
	r.calls = append(r.calls, "WriteHeader:"+strconv.Itoa(status))
}

// unwrapOnly delegates to base and exposes it only through Unwrap.
type unwrapOnly struct {
	base http.ResponseWriter
}

func (w *unwrapOnly) Header() http.Header         { return w.base.Header() }
func (w *unwrapOnly) Write(p []byte) (int, error) { return w.base.Write(p) }
func (w *unwrapOnly) WriteHeader(status int)      { w.base.WriteHeader(status) }
func (w *unwrapOnly) Unwrap() http.ResponseWriter { return w.base }

// newCapWriter returns a fake writer implementing the optional interfaces
// selected by mask: 1 http.Flusher, 2 http.Hijacker, 4 http.Pusher,
// 8 http.CloseNotifier, 16 io.ReaderFrom.
func newCapWriter(mask int, rec *capRecorder) http.ResponseWriter {
	switch mask {
	case 0:
		return capW{rec}
	case 1:
		return capWF{rec}
	case 2:
		return capWH{rec}
	case 3:
		return capWFH{rec}
	case 4:
		return capWP{rec}
	case 5:
		return capWFP{rec}
	case 6:
		return capWHP{rec}
	case 7:
		return capWFHP{rec}
	case 8:
		return capWC{rec}
	case 9:
		return capWFC{rec}
	case 10:
		return capWHC{rec}
	case 11:
		return capWFHC{rec}
	case 12:
		return capWPC{rec}
	case 13:
		return capWFPC{rec}
	case 14:
		return capWHPC{rec}
	case 15:
		return capWFHPC{rec}
	case 16:
		return capWR{rec}
	case 17:
		return capWFR{rec}
	case 18:
		return capWHR{rec}
	case 19:
		return capWFHR{rec}
	case 20:
		return capWPR{rec}
	case 21:
		return capWFPR{rec}
	case 22:
		return capWHPR{rec}
	case 23:
		return capWFHPR{rec}
	case 24:
		return capWCR{rec}
	case 25:
		return capWFCR{rec}
	case 26:
		return capWHCR{rec}
	case 27:
		return capWFHCR{rec}
	case 28:
		return capWPCR{rec}
	case 29:
		return capWFPCR{rec}
	case 30:
		return capWHPCR{rec}
	case 31:
		return capWFHPCR{rec}
	default:
		return nil
	}
}

type capW struct{ *capRecorder }

type capWF struct{ *capRecorder }

func (w capWF) Flush() { w.calls = append(w.calls, "Flush") }

type capWH struct{ *capRecorder }

func (w capWH) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}

type capWFH struct{ *capRecorder }

func (w capWFH) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFH) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}

type capWP struct{ *capRecorder }

func (w capWP) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}

type capWFP struct{ *capRecorder }

func (w capWFP) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFP) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}

type capWHP struct{ *capRecorder }

func (w capWHP) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHP) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}

type capWFHP struct{ *capRecorder }

func (w capWFHP) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHP) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHP) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}

type capWC struct{ *capRecorder }

func (w capWC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWFC struct{ *capRecorder }

func (w capWFC) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWHC struct{ *capRecorder }

func (w capWHC) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWFHC struct{ *capRecorder }

func (w capWFHC) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHC) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWPC struct{ *capRecorder }

func (w capWPC) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWPC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWFPC struct{ *capRecorder }

func (w capWFPC) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFPC) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWFPC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWHPC struct{ *capRecorder }

func (w capWHPC) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHPC) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWHPC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWFHPC struct{ *capRecorder }

func (w capWFHPC) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHPC) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHPC) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWFHPC) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}

type capWR struct{ *capRecorder }

func (w capWR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFR struct{ *capRecorder }

func (w capWFR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWHR struct{ *capRecorder }

func (w capWHR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFHR struct{ *capRecorder }

func (w capWFHR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWPR struct{ *capRecorder }

func (w capWPR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWPR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFPR struct{ *capRecorder }

func (w capWFPR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFPR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWFPR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWHPR struct{ *capRecorder }

func (w capWHPR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHPR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWHPR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFHPR struct{ *capRecorder }

func (w capWFHPR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHPR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHPR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWFHPR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWCR struct{ *capRecorder }

func (w capWCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFCR struct{ *capRecorder }

func (w capWFCR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWFCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWHCR struct{ *capRecorder }

func (w capWHCR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWHCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFHCR struct{ *capRecorder }

func (w capWFHCR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHCR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWFHCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWPCR struct{ *capRecorder }

func (w capWPCR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWPCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWPCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFPCR struct{ *capRecorder }

func (w capWFPCR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFPCR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWFPCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWFPCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWHPCR struct{ *capRecorder }

func (w capWHPCR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWHPCR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWHPCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWHPCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

type capWFHPCR struct{ *capRecorder }

func (w capWFHPCR) Flush() { w.calls = append(w.calls, "Flush") }
func (w capWFHPCR) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.calls = append(w.calls, "Hijack")
	return nil, nil, nil
}
func (w capWFHPCR) Push(target string, opts *http.PushOptions) error {
	w.calls = append(w.calls, "Push")
	return nil
}
func (w capWFHPCR) CloseNotify() <-chan bool {
	w.calls = append(w.calls, "CloseNotify")
	return nil
}
func (w capWFHPCR) ReadFrom(r io.Reader) (int64, error) {
	w.calls = append(w.calls, "ReadFrom")
	return 0, nil
}

func TestResponseWriterCapabilityMatrix(t *testing.T) {
	for mask := 0; mask < 32; mask++ {
		t.Run(fmt.Sprintf("mask_%02d", mask), func(t *testing.T) {
			rec := &capRecorder{header: make(http.Header)}
			underlying := newCapWriter(mask, rec)
			c := NewContext(underlying, httptest.NewRequest("GET", "/", nil))
			got := c.Response

			_, hasFlusher := got.(http.Flusher)
			_, hasHijacker := got.(http.Hijacker)
			_, hasPusher := got.(http.Pusher)
			_, hasCloseNotifier := got.(http.CloseNotifier) //nolint:staticcheck // asserting a preserved deprecated interface
			_, hasReaderFrom := got.(io.ReaderFrom)
			assert.Equal(t, mask&1 != 0, hasFlusher, "http.Flusher")
			assert.Equal(t, mask&2 != 0, hasHijacker, "http.Hijacker")
			assert.Equal(t, mask&4 != 0, hasPusher, "http.Pusher")
			assert.Equal(t, mask&8 != 0, hasCloseNotifier, "http.CloseNotifier")
			assert.Equal(t, mask&16 != 0, hasReaderFrom, "io.ReaderFrom")

			_, hasStringWriter := got.(io.StringWriter)
			assert.True(t, hasStringWriter, "io.StringWriter")
			_, hasFlushError := got.(interface{ FlushError() error })
			assert.True(t, hasFlushError, "FlushError")
			unwrapper, hasUnwrap := got.(interface{ Unwrap() http.ResponseWriter })
			if assert.True(t, hasUnwrap, "Unwrap") {
				assert.Equal(t, underlying, unwrapper.Unwrap(), "Unwrap target")
			}

			rec.calls = nil
			var want []string
			if mask&1 != 0 {
				got.(http.Flusher).Flush()
				want = append(want, "Flush")
			}
			if mask&2 != 0 {
				_, _, err := got.(http.Hijacker).Hijack()
				assert.NoError(t, err)
				want = append(want, "Hijack")
			}
			if mask&4 != 0 {
				assert.NoError(t, got.(http.Pusher).Push("/p", nil))
				want = append(want, "Push")
			}
			if mask&8 != 0 {
				got.(http.CloseNotifier).CloseNotify() //nolint:staticcheck // asserting a preserved deprecated interface
				want = append(want, "CloseNotify")
			}
			if mask&16 != 0 {
				_, err := got.(io.ReaderFrom).ReadFrom(strings.NewReader("abc"))
				assert.NoError(t, err)
				want = append(want, "ReadFrom")
			}
			assert.Equal(t, want, rec.calls, "forwarded calls")

			rec.calls = nil
			assert.NotNil(t, got.Header())
			_, err := got.Write([]byte("x"))
			assert.NoError(t, err)
			got.WriteHeader(http.StatusCreated)
			_, err = io.WriteString(got, "y")
			assert.NoError(t, err)
			assert.Equal(t, []string{"Write:x", "WriteHeader:201", "Write:y"}, rec.calls, "basic forwarding")
		})
	}
}

type stringWriterRecorder struct {
	capRecorder
}

func (r *stringWriterRecorder) WriteString(s string) (int, error) {
	r.calls = append(r.calls, "WriteString:"+s)
	return len(s), nil
}

func TestResponseWriterStringWriterForwarding(t *testing.T) {
	rec := &stringWriterRecorder{capRecorder{header: make(http.Header)}}
	c := NewContext(rec, httptest.NewRequest("GET", "/", nil))
	n, err := io.WriteString(c.Response, "hi")
	assert.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, []string{"WriteString:hi"}, rec.calls)
}

type flushErrorRecorder struct {
	capRecorder
	err error
}

func (r *flushErrorRecorder) FlushError() error {
	r.calls = append(r.calls, "FlushError")
	return r.err
}

func TestResponseWriterFlushErrorResolution(t *testing.T) {
	t.Run("flusher", func(t *testing.T) {
		rec := &capRecorder{header: make(http.Header)}
		c := NewContext(capWF{rec}, httptest.NewRequest("GET", "/", nil))
		assert.NoError(t, http.NewResponseController(c.Response).Flush())
		assert.Equal(t, []string{"Flush"}, rec.calls)
	})

	t.Run("flush error", func(t *testing.T) {
		sentinel := errors.New("write failed")
		rec := &flushErrorRecorder{capRecorder: capRecorder{header: make(http.Header)}, err: sentinel}
		c := NewContext(rec, httptest.NewRequest("GET", "/", nil))
		assert.ErrorIs(t, http.NewResponseController(c.Response).Flush(), sentinel)
		assert.Equal(t, []string{"FlushError"}, rec.calls)
	})

	t.Run("unsupported", func(t *testing.T) {
		rec := &capRecorder{header: make(http.Header)}
		c := NewContext(capW{rec}, httptest.NewRequest("GET", "/", nil))
		err := http.NewResponseController(c.Response).Flush()
		assert.ErrorIs(t, err, http.ErrNotSupported)
		assert.Empty(t, rec.calls)
	})
}

type controlRecorder struct {
	capRecorder
	controls []string
}

func (r *controlRecorder) SetReadDeadline(time.Time) error {
	r.controls = append(r.controls, "read")
	return nil
}

func (r *controlRecorder) SetWriteDeadline(time.Time) error {
	r.controls = append(r.controls, "write")
	return nil
}

func (r *controlRecorder) EnableFullDuplex() error {
	r.controls = append(r.controls, "duplex")
	return nil
}

func TestResponseWriterControllerControlsThroughUnwrap(t *testing.T) {
	rec := &controlRecorder{capRecorder: capRecorder{header: make(http.Header)}}
	c := NewContext(&unwrapOnly{base: rec}, httptest.NewRequest("GET", "/", nil))
	rc := http.NewResponseController(c.Response)
	assert.NoError(t, rc.SetReadDeadline(time.Unix(1, 0)))
	assert.NoError(t, rc.SetWriteDeadline(time.Unix(1, 0)))
	assert.NoError(t, rc.EnableFullDuplex())
	assert.Equal(t, []string{"read", "write", "duplex"}, rec.controls)
}

type selfUnwrapWriter struct{}

func (w *selfUnwrapWriter) Header() http.Header         { return http.Header{} }
func (w *selfUnwrapWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *selfUnwrapWriter) WriteHeader(int)             {}
func (w *selfUnwrapWriter) Unwrap() http.ResponseWriter { return w }

type cycleWriter struct {
	next http.ResponseWriter
}

func (w *cycleWriter) Header() http.Header         { return http.Header{} }
func (w *cycleWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *cycleWriter) WriteHeader(int)             {}
func (w *cycleWriter) Unwrap() http.ResponseWriter { return w.next }

func TestResponseWriterCyclicUnwrapDoesNotHang(t *testing.T) {
	a := &cycleWriter{}
	b := &cycleWriter{next: a}
	a.next = b
	for name, w := range map[string]http.ResponseWriter{
		"self":        &selfUnwrapWriter{},
		"two writers": a,
	} {
		t.Run(name, func(t *testing.T) {
			done := make(chan *Context, 1)
			go func() {
				done <- NewContext(w, httptest.NewRequest("GET", "/", nil))
			}()
			select {
			case c := <-done:
				_, ok := c.Response.(http.Hijacker)
				assert.False(t, ok)
			case <-time.After(2 * time.Second):
				t.Fatal("NewContext hung on a cyclic Unwrap chain")
			}
		})
	}
}

type dualFlushWriter struct {
	*capRecorder
}

func (w *dualFlushWriter) Flush() {
	w.calls = append(w.calls, "Flush")
}

func (w *dualFlushWriter) FlushError() error {
	w.calls = append(w.calls, "FlushError")
	return nil
}

func TestResponseWriterDirectFlushCallsFlush(t *testing.T) {
	rec := &capRecorder{header: make(http.Header)}
	c := NewContext(&dualFlushWriter{capRecorder: rec}, httptest.NewRequest("GET", "/", nil))
	flusher, ok := c.Response.(http.Flusher)
	if assert.True(t, ok) {
		flusher.Flush()
	}
	assert.Equal(t, []string{"Flush"}, rec.calls)

	assert.NoError(t, http.NewResponseController(c.Response).Flush())
	assert.Equal(t, []string{"Flush", "FlushError"}, rec.calls)
}

func TestResponseWriterHijackerThroughUnwrapChain(t *testing.T) {
	rec := &capRecorder{header: make(http.Header)}
	underlying := &unwrapOnly{base: capWH{rec}}
	c := NewContext(underlying, httptest.NewRequest("GET", "/", nil))
	hijacker, ok := c.Response.(http.Hijacker)
	if assert.True(t, ok) {
		_, _, err := hijacker.Hijack()
		assert.NoError(t, err)
	}
	assert.Equal(t, []string{"Hijack"}, rec.calls)

	_, _, err := http.NewResponseController(c.Response).Hijack()
	assert.NoError(t, err)
	assert.Equal(t, []string{"Hijack", "Hijack"}, rec.calls)
}

type readFromRecorder struct {
	capRecorder
}

func (r *readFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	b, err := io.ReadAll(src)
	r.calls = append(r.calls, "ReadFrom:"+string(b))
	return int64(len(b)), err
}

type writeToReader struct {
	text string
}

func (r *writeToReader) Read([]byte) (int, error) { return 0, io.EOF }

func (r *writeToReader) WriteTo(w io.Writer) (int64, error) {
	n, err := w.Write([]byte(r.text))
	return int64(n), err
}

func TestResponseWriterCopyPaths(t *testing.T) {
	t.Run("ReaderFrom fast path", func(t *testing.T) {
		rec := &readFromRecorder{capRecorder{header: make(http.Header)}}
		c := NewContext(rec, httptest.NewRequest("GET", "/", nil))
		n, err := io.Copy(c.Response, struct{ io.Reader }{strings.NewReader("data")})
		assert.NoError(t, err)
		assert.Equal(t, int64(4), n)
		assert.Equal(t, []string{"ReadFrom:data"}, rec.calls)
	})

	t.Run("WriterTo source uses Write", func(t *testing.T) {
		rec := &readFromRecorder{capRecorder{header: make(http.Header)}}
		c := NewContext(rec, httptest.NewRequest("GET", "/", nil))
		n, err := io.Copy(c.Response, &writeToReader{text: "wt"})
		assert.NoError(t, err)
		assert.Equal(t, int64(2), n)
		assert.Equal(t, []string{"Write:wt"}, rec.calls)
	})
}
