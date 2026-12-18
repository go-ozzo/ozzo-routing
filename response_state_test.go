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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// stateWriter models net/http's response state: 1xx responses other than 101
// are informational and do not commit the response; invalid codes panic;
// Write and Flush commit an implicit 200.
type stateWriter struct {
	header  http.Header
	codes   []int
	wrote   bool
	writes  int
	flushes int
}

func newStateWriter() *stateWriter {
	return &stateWriter{header: make(http.Header)}
}

func (w *stateWriter) Header() http.Header { return w.header }

func (w *stateWriter) WriteHeader(code int) {
	if code < 100 || code > 999 {
		panic(fmt.Sprintf("invalid WriteHeader code %d", code))
	}
	w.codes = append(w.codes, code)
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		return
	}
	w.wrote = true
}

func (w *stateWriter) Write(p []byte) (int, error) {
	w.writes++
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return len(p), nil
}

func (w *stateWriter) Flush() {
	w.flushes++
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
}

// noFlushWriter supports neither http.Flusher nor FlushError.
type noFlushWriter struct {
	header http.Header
	wrote  bool
}

func (w *noFlushWriter) Header() http.Header { return w.header }
func (w *noFlushWriter) WriteHeader(code int) {
	w.wrote = true
}
func (w *noFlushWriter) Write(p []byte) (int, error) {
	w.wrote = true
	return len(p), nil
}

type flushErrorStateWriter struct {
	*stateWriter
	err error
}

func (w *flushErrorStateWriter) FlushError() error { return w.err }

type hijackOKWriter struct {
	*stateWriter
}

func (w *hijackOKWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, nil
}

type hijackFailWriter struct {
	*stateWriter
	err error
}

func (w *hijackFailWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, w.err
}

type readFromStateWriter struct {
	*stateWriter
	n     int64
	err   error
	calls int
}

func (w *readFromStateWriter) ReadFrom(r io.Reader) (int64, error) {
	w.calls++
	return w.n, w.err
}

type pushNotifyStateWriter struct {
	*stateWriter
	pushed bool
}

func (w *pushNotifyStateWriter) Push(target string, opts *http.PushOptions) error {
	w.pushed = true
	return nil
}

func (w *pushNotifyStateWriter) CloseNotify() <-chan bool { return nil }

type stringWriterState struct {
	*stateWriter
	strings []string
}

func (w *stringWriterState) WriteString(s string) (int, error) {
	w.strings = append(w.strings, s)
	return len(s), nil
}

type deadlineStateWriter struct {
	*stateWriter
	deadlines []string
}

func (w *deadlineStateWriter) SetReadDeadline(time.Time) error {
	w.deadlines = append(w.deadlines, "read")
	return nil
}

func (w *deadlineStateWriter) SetWriteDeadline(time.Time) error {
	w.deadlines = append(w.deadlines, "write")
	return nil
}

func (w *deadlineStateWriter) EnableFullDuplex() error {
	w.deadlines = append(w.deadlines, "duplex")
	return nil
}

func stateContext(w http.ResponseWriter) *Context {
	return NewContext(w, httptest.NewRequest("GET", "/", nil))
}

func TestResponseStartedDefaults(t *testing.T) {
	assert.False(t, (&Context{}).ResponseStarted())
	assert.False(t, NewContext(nil, nil).ResponseStarted())
	c := stateContext(newStateWriter())
	assert.False(t, c.ResponseStarted())
	c.Response.Header().Set("X-Test", "1")
	assert.False(t, c.ResponseStarted())
}

func TestResponseStartedFinalStatus(t *testing.T) {
	sw := newStateWriter()
	c := stateContext(sw)
	c.Response.WriteHeader(http.StatusCreated)
	assert.True(t, c.ResponseStarted())
	assert.Equal(t, []int{http.StatusCreated}, sw.codes)
	assert.True(t, sw.wrote)
}

func TestResponseStartedSwitchingProtocols(t *testing.T) {
	sw := newStateWriter()
	c := stateContext(sw)
	c.Response.WriteHeader(http.StatusSwitchingProtocols)
	assert.True(t, c.ResponseStarted())
	assert.Equal(t, []int{http.StatusSwitchingProtocols}, sw.codes)
}

func TestResponseStartedInformationalResponse(t *testing.T) {
	sw := newStateWriter()
	c := stateContext(sw)
	c.Response.WriteHeader(http.StatusEarlyHints)
	c.Response.WriteHeader(http.StatusContinue)
	assert.False(t, c.ResponseStarted())
	assert.Equal(t, []int{http.StatusEarlyHints, http.StatusContinue}, sw.codes)
	assert.False(t, sw.wrote)

	c.Response.WriteHeader(http.StatusInternalServerError)
	assert.True(t, c.ResponseStarted())
	assert.Equal(t, []int{http.StatusEarlyHints, http.StatusContinue, http.StatusInternalServerError}, sw.codes)
}

func TestResponseStartedInvalidStatusPanics(t *testing.T) {
	for _, code := range []int{99, 1000} {
		t.Run(fmt.Sprintf("code_%d", code), func(t *testing.T) {
			sw := newStateWriter()
			c := stateContext(sw)
			assert.Panics(t, func() {
				c.Response.WriteHeader(code)
			})
			assert.False(t, c.ResponseStarted())
			assert.False(t, sw.wrote)
		})
	}
}

func TestResponseStartedWrite(t *testing.T) {
	t.Run("nil body", func(t *testing.T) {
		sw := newStateWriter()
		c := stateContext(sw)
		n, err := c.Response.Write(nil)
		assert.NoError(t, err)
		assert.Equal(t, 0, n)
		assert.True(t, c.ResponseStarted())
		assert.Equal(t, 1, sw.writes)
		assert.True(t, sw.wrote)
	})

	t.Run("empty body", func(t *testing.T) {
		c := stateContext(newStateWriter())
		_, err := c.Response.Write([]byte{})
		assert.NoError(t, err)
		assert.True(t, c.ResponseStarted())
	})
}

func TestResponseStartedWriteString(t *testing.T) {
	t.Run("write fallback", func(t *testing.T) {
		sw := newStateWriter()
		c := stateContext(sw)
		n, err := io.WriteString(c.Response, "")
		assert.NoError(t, err)
		assert.Equal(t, 0, n)
		assert.True(t, c.ResponseStarted())
		assert.Equal(t, 1, sw.writes)
		assert.True(t, sw.wrote)
	})

	t.Run("underlying string writer", func(t *testing.T) {
		sw := &stringWriterState{stateWriter: newStateWriter()}
		c := stateContext(sw)
		n, err := io.WriteString(c.Response, "abc")
		assert.NoError(t, err)
		assert.Equal(t, 3, n)
		assert.True(t, c.ResponseStarted())
		assert.Equal(t, []string{"abc"}, sw.strings)
	})
}

func TestResponseStartedFlush(t *testing.T) {
	t.Run("supported", func(t *testing.T) {
		sw := newStateWriter()
		c := stateContext(sw)
		flusher, ok := c.Response.(http.Flusher)
		if !assert.True(t, ok) {
			return
		}
		flusher.Flush()
		assert.True(t, c.ResponseStarted())
		assert.Equal(t, 1, sw.flushes)
		assert.True(t, sw.wrote)
	})

	t.Run("flush error still started", func(t *testing.T) {
		sentinel := errors.New("connection reset")
		sw := &flushErrorStateWriter{stateWriter: newStateWriter(), err: sentinel}
		c := stateContext(sw)
		assert.ErrorIs(t, http.NewResponseController(c.Response).Flush(), sentinel)
		assert.True(t, c.ResponseStarted())
	})

	t.Run("unsupported", func(t *testing.T) {
		sw := &noFlushWriter{header: make(http.Header)}
		c := stateContext(sw)
		_, ok := c.Response.(http.Flusher)
		assert.False(t, ok)
		err := http.NewResponseController(c.Response).Flush()
		assert.ErrorIs(t, err, http.ErrNotSupported)
		assert.False(t, c.ResponseStarted())
		_, ok = c.Response.(interface{ FlushError() error })
		assert.True(t, ok)
		assert.False(t, sw.wrote)
	})

	t.Run("through unwrap chain", func(t *testing.T) {
		sw := newStateWriter()
		c := stateContext(&unwrapOnly{base: sw})
		_, ok := c.Response.(http.Flusher)
		assert.False(t, ok)
		assert.NoError(t, http.NewResponseController(c.Response).Flush())
		assert.True(t, c.ResponseStarted())
		assert.Equal(t, 1, sw.flushes)
	})
}

func TestResponseStartedUnsupportedNestedFacade(t *testing.T) {
	inner := stateContext(&noFlushWriter{header: make(http.Header)})
	outer := stateContext(inner.Response)
	assert.ErrorIs(t, http.NewResponseController(outer.Response).Flush(), http.ErrNotSupported)
	assert.False(t, outer.ResponseStarted())
}

func TestResponseStartedHijack(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		sw := &hijackOKWriter{stateWriter: newStateWriter()}
		c := stateContext(sw)
		hijacker, ok := c.Response.(http.Hijacker)
		if !assert.True(t, ok) {
			return
		}
		_, _, err := hijacker.Hijack()
		assert.NoError(t, err)
		assert.True(t, c.ResponseStarted())
	})

	t.Run("failure", func(t *testing.T) {
		sentinel := errors.New("hijack failed")
		sw := &hijackFailWriter{stateWriter: newStateWriter(), err: sentinel}
		c := stateContext(sw)
		hijacker, ok := c.Response.(http.Hijacker)
		if !assert.True(t, ok) {
			return
		}
		_, _, err := hijacker.Hijack()
		assert.ErrorIs(t, err, sentinel)
		assert.False(t, c.ResponseStarted())
	})

	t.Run("through unwrap chain", func(t *testing.T) {
		sw := &hijackOKWriter{stateWriter: newStateWriter()}
		c := stateContext(&unwrapOnly{base: sw})
		hijacker, ok := c.Response.(http.Hijacker)
		if !assert.True(t, ok) {
			return
		}
		_, _, err := hijacker.Hijack()
		assert.NoError(t, err)
		assert.True(t, c.ResponseStarted())
	})

	t.Run("through ResponseController", func(t *testing.T) {
		sw := &hijackOKWriter{stateWriter: newStateWriter()}
		c := stateContext(&unwrapOnly{base: sw})
		_, _, err := http.NewResponseController(c.Response).Hijack()
		assert.NoError(t, err)
		assert.True(t, c.ResponseStarted())
	})
}

func TestResponseStartedReadFrom(t *testing.T) {
	sentinel := errors.New("source failed")
	for _, tc := range []struct {
		name      string
		n         int64
		err       error
		wantStart bool
	}{
		{name: "empty", n: 0, err: nil, wantStart: false},
		{name: "bytes", n: 4, err: nil, wantStart: true},
		{name: "bytes with error", n: 2, err: sentinel, wantStart: true},
		{name: "error before bytes", n: 0, err: sentinel, wantStart: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sw := &readFromStateWriter{stateWriter: newStateWriter(), n: tc.n, err: tc.err}
			c := stateContext(sw)
			rf, ok := c.Response.(io.ReaderFrom)
			if !assert.True(t, ok) {
				return
			}
			n, err := rf.ReadFrom(strings.NewReader("data"))
			assert.Equal(t, tc.n, n)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, 1, sw.calls)
			assert.Equal(t, tc.wantStart, c.ResponseStarted())
		})
	}
}

func TestResponseStartedPushAndCloseNotify(t *testing.T) {
	sw := &pushNotifyStateWriter{stateWriter: newStateWriter()}
	c := stateContext(sw)
	pusher, ok := c.Response.(http.Pusher)
	if assert.True(t, ok) {
		assert.NoError(t, pusher.Push("/x", nil))
	}
	notifier, ok := c.Response.(http.CloseNotifier) //nolint:staticcheck // asserting a preserved deprecated interface
	if assert.True(t, ok) {
		notifier.CloseNotify()
	}
	assert.True(t, sw.pushed)
	assert.False(t, c.ResponseStarted())
}

func TestResponseStartedRepeatedWriteHeaderForwarded(t *testing.T) {
	sw := newStateWriter()
	c := stateContext(sw)
	c.Response.WriteHeader(http.StatusCreated)
	c.Response.WriteHeader(http.StatusInternalServerError)
	assert.Equal(t, []int{http.StatusCreated, http.StatusInternalServerError}, sw.codes)
	assert.True(t, c.ResponseStarted())
}

func TestResponseStartedControllerControls(t *testing.T) {
	sw := &deadlineStateWriter{stateWriter: newStateWriter()}
	c := stateContext(sw)
	rc := http.NewResponseController(c.Response)
	assert.NoError(t, rc.SetReadDeadline(time.Unix(1, 0)))
	assert.NoError(t, rc.SetWriteDeadline(time.Unix(1, 0)))
	assert.NoError(t, rc.EnableFullDuplex())
	assert.Equal(t, []string{"read", "write", "duplex"}, sw.deadlines)
	assert.False(t, c.ResponseStarted())
}

func TestResponseStartedInitResets(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	first := httptest.NewRecorder()
	c := NewContext(first, req)
	c.Response.WriteHeader(http.StatusOK)
	assert.True(t, c.ResponseStarted())

	second := httptest.NewRecorder()
	c.init(second, req)
	assert.False(t, c.ResponseStarted())
	c.Response.WriteHeader(http.StatusCreated)
	assert.True(t, c.ResponseStarted())
	assert.Equal(t, http.StatusCreated, second.Code)

	c.init(nil, nil)
	assert.False(t, c.ResponseStarted())
	assert.Nil(t, c.Response)
}

// httptest.ResponseRecorder treats the first 1xx status as final, unlike
// net/http. The state tests above use stateWriter (which follows net/http) for
// informational responses; this test pins the Recorder limitation that makes
// that necessary.
func TestResponseStartedResponseRecorderInformationalLimitation(t *testing.T) {
	res := httptest.NewRecorder()
	c := NewContext(res, httptest.NewRequest("GET", "/", nil))
	c.Response.WriteHeader(http.StatusEarlyHints)
	assert.False(t, c.ResponseStarted())
	assert.Equal(t, http.StatusEarlyHints, res.Code)

	c.Response.WriteHeader(http.StatusInternalServerError)
	assert.True(t, c.ResponseStarted())
	assert.Equal(t, http.StatusEarlyHints, res.Code)
}

func TestResponseStartedConcurrentRequests(t *testing.T) {
	r := New()
	r.Get("/", func(c *Context) error {
		if c.ResponseStarted() {
			return errors.New("response already started at handler entry")
		}
		return c.Write(c.Query("id"))
	})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			res := httptest.NewRecorder()
			r.ServeHTTP(res, httptest.NewRequest("GET", "/?id="+id, nil))
			assert.Equal(t, http.StatusOK, res.Code, "request %s", id)
			assert.Equal(t, id, res.Body.String(), "request %s", id)
		}(strconv.Itoa(i))
	}
	wg.Wait()
}

func TestResponseStartedResetBetweenRequests(t *testing.T) {
	var seen []bool
	r := New()
	r.Get("/", func(c *Context) error {
		seen = append(seen, c.ResponseStarted())
		return c.Write("ok")
	})
	for i := 0; i < 20; i++ {
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest("GET", "/", nil))
		assert.Equal(t, http.StatusOK, res.Code, "request %d", i)
		assert.Equal(t, "ok", res.Body.String(), "request %d", i)
	}
	if assert.Len(t, seen, 20) {
		for i, started := range seen {
			assert.False(t, started, "request %d started at handler entry", i)
		}
	}
}
