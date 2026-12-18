package fault

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-ozzo/ozzo-routing/v2"
	"github.com/go-ozzo/ozzo-routing/v2/access"
	"github.com/stretchr/testify/assert"
)

// lockedBuffer receives logs written by the real-server goroutines while the
// test reads them.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func lockedLogger(b *lockedBuffer) LogFunc {
	return func(format string, a ...interface{}) {
		fmt.Fprintf(b, format, a...)
	}
}

// serveErrorCase runs h behind a real net/http server so that net/http's own
// diagnostics (for example "superfluous response.WriteHeader call") are
// captured instead of going to the test log.
func serveErrorCase(t *testing.T, h http.Handler, path string) (statusCode int, body, serverLog string) {
	t.Helper()
	var buf lockedBuffer
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(&buf, "", 0)
	srv.Start()
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return res.StatusCode, string(b), buf.String()
}

func partialThenError(c *routing.Context) error {
	_ = c.Write("partial")
	return errors.New("boom")
}

func handlerConstructors() map[string]func(LogFunc, ...ConvertErrorFunc) routing.Handler {
	return map[string]func(LogFunc, ...ConvertErrorFunc) routing.Handler{
		"ErrorHandler": ErrorHandler,
		"Recovery":     Recovery,
	}
}

func TestErrorHandlerConverterWritesResponse(t *testing.T) {
	for name, handler := range handlerConstructors() {
		t.Run(name, func(t *testing.T) {
			var logs lockedBuffer
			r := routing.New()
			r.Use(handler(lockedLogger(&logs), func(c *routing.Context, err error) error {
				_ = c.Write(err)
				return nil
			}))
			r.Get("/err", func(c *routing.Context) error {
				return routing.NewHTTPError(http.StatusNotFound, "Not Found")
			})

			code, body, serverLog := serveErrorCase(t, r, "/err")
			assert.Equal(t, http.StatusOK, code)
			assert.Equal(t, "Not Found", body)
			assert.Equal(t, "Not Found", logs.String())
			assert.NotContains(t, serverLog, "superfluous")
			assert.NotContains(t, serverLog, "WriteHeader")
		})
	}
}

func TestErrorHandlerHandlerWritesThenErrors(t *testing.T) {
	for name, handler := range handlerConstructors() {
		t.Run(name, func(t *testing.T) {
			var logs lockedBuffer
			r := routing.New()
			r.Use(handler(lockedLogger(&logs)))
			r.Get("/partial", partialThenError)

			code, body, serverLog := serveErrorCase(t, r, "/partial")
			assert.Equal(t, http.StatusOK, code)
			assert.Equal(t, "partial", body)
			assert.Equal(t, "boom", logs.String())
			assert.NotContains(t, serverLog, "superfluous")
			assert.NotContains(t, serverLog, "WriteHeader")
		})
	}
}

func TestErrorHandlerHandlerWritesThenPanics(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(Recovery(lockedLogger(&logs)))
	r.Get("/panic", func(c *routing.Context) error {
		_ = c.Write("partial")
		panic("kaboom")
	})

	code, body, serverLog := serveErrorCase(t, r, "/panic")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "partial", body)
	assert.Contains(t, logs.String(), "kaboom")
	assert.NotContains(t, serverLog, "superfluous")
	assert.NotContains(t, serverLog, "WriteHeader")
}

func TestErrorHandlerOuterMiddlewareWritesBeforeFault(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(func(c *routing.Context) error {
		_ = c.Write("outer")
		return c.Next()
	}, Recovery(lockedLogger(&logs)))
	r.Get("/partial", func(c *routing.Context) error {
		return errors.New("boom")
	})

	code, body, serverLog := serveErrorCase(t, r, "/partial")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "outer", body)
	assert.Equal(t, "boom", logs.String())
	assert.NotContains(t, serverLog, "superfluous")
	assert.NotContains(t, serverLog, "WriteHeader")
}

func TestErrorHandlerSkipsConverterWhenResponseStarted(t *testing.T) {
	for name, handler := range handlerConstructors() {
		t.Run(name, func(t *testing.T) {
			var logs lockedBuffer
			calls := 0
			converter := func(c *routing.Context, err error) error {
				calls++
				return err
			}
			mw := handler(lockedLogger(&logs), converter)

			res := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", "/partial", nil)
			c := routing.NewContext(res, req, mw, partialThenError)
			assert.Nil(t, c.Next())
			assert.Equal(t, 0, calls)
			assert.Equal(t, http.StatusOK, res.Code)
			assert.Equal(t, "partial", res.Body.String())
			assert.Equal(t, "boom", logs.String())
		})
	}
}

func TestErrorHandlerConverterWritesAndReturnsError(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(ErrorHandler(lockedLogger(&logs), func(c *routing.Context, err error) error {
		c.Response.WriteHeader(http.StatusTeapot)
		_ = c.Write("teapot")
		return errors.New("ignored")
	}))
	r.Get("/err", func(c *routing.Context) error {
		return errors.New("boom")
	})

	code, body, serverLog := serveErrorCase(t, r, "/err")
	assert.Equal(t, http.StatusTeapot, code)
	assert.Equal(t, "teapot", body)
	assert.Equal(t, "boom", logs.String())
	assert.NotContains(t, serverLog, "superfluous")
}

func TestErrorHandlerConverterReturnsNilWithoutWriting(t *testing.T) {
	var logs lockedBuffer
	mw := ErrorHandler(lockedLogger(&logs), func(c *routing.Context, err error) error {
		return nil
	})

	res := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/err", nil)
	c := routing.NewContext(res, req, mw, func(c *routing.Context) error {
		return errors.New("boom")
	})
	assert.Nil(t, c.Next())
	assert.Equal(t, http.StatusInternalServerError, res.Code)
	assert.Equal(t, "", res.Body.String())
	assert.Equal(t, "boom", logs.String())
}

func TestErrorHandlerFlushThenError(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(ErrorHandler(lockedLogger(&logs)))
	r.Get("/flush", func(c *routing.Context) error {
		flusher, ok := c.Response.(http.Flusher)
		if !ok {
			return errors.New("response is not an http.Flusher")
		}
		flusher.Flush()
		return errors.New("boom")
	})

	code, body, serverLog := serveErrorCase(t, r, "/flush")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "", body)
	assert.Equal(t, "boom", logs.String())
	assert.NotContains(t, serverLog, "superfluous")
}

func TestErrorHandlerHijackThenError(t *testing.T) {
	var logs lockedBuffer
	done := make(chan struct{})
	r := routing.New()
	r.Use(func(c *routing.Context) error {
		defer close(done)
		return c.Next()
	}, ErrorHandler(lockedLogger(&logs)))
	r.Get("/hijack", func(c *routing.Context) error {
		hijacker, ok := c.Response.(http.Hijacker)
		if !ok {
			return errors.New("response is not an http.Hijacker")
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return err
		}
		defer conn.Close()
		if _, err := rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"); err != nil {
			return err
		}
		if err := rw.Flush(); err != nil {
			return err
		}
		return errors.New("after hijack")
	})

	code, body, serverLog := serveErrorCase(t, r, "/hijack")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler chain did not finish")
	}
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "ok", body)
	assert.Equal(t, "after hijack", logs.String())
	assert.NotContains(t, serverLog, "hijacked connection")
	assert.NotContains(t, serverLog, "superfluous")
}

func TestErrorHandlerErrorBeforeWrite(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(ErrorHandler(lockedLogger(&logs)))
	r.Get("/err", func(c *routing.Context) error {
		return errors.New("boom")
	})

	code, body, serverLog := serveErrorCase(t, r, "/err")
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Equal(t, "boom", body)
	assert.Equal(t, "boom", logs.String())
	assert.NotContains(t, serverLog, "superfluous")
}

type readFromResponseWriter struct {
	*httptest.ResponseRecorder
}

func (w *readFromResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	b, err := io.ReadAll(r)
	if len(b) > 0 {
		_, _ = w.Write(b)
	}
	return int64(len(b)), err
}

func TestErrorHandlerReadFromThenError(t *testing.T) {
	handler := func(c *routing.Context) error {
		rf, ok := c.Response.(io.ReaderFrom)
		if !ok {
			return errors.New("response is not an io.ReaderFrom")
		}
		_, err := rf.ReadFrom(strings.NewReader(c.Query("data")))
		if err != nil {
			return err
		}
		return errors.New("boom")
	}

	t.Run("empty read does not start", func(t *testing.T) {
		var logs lockedBuffer
		mw := ErrorHandler(lockedLogger(&logs))
		res := &readFromResponseWriter{ResponseRecorder: httptest.NewRecorder()}
		c := routing.NewContext(res, httptest.NewRequest("GET", "/", nil), mw, handler)
		assert.Nil(t, c.Next())
		assert.Equal(t, http.StatusInternalServerError, res.Code)
		assert.Equal(t, "boom", res.Body.String())
	})

	t.Run("non-empty read starts", func(t *testing.T) {
		var logs lockedBuffer
		mw := ErrorHandler(lockedLogger(&logs))
		res := &readFromResponseWriter{ResponseRecorder: httptest.NewRecorder()}
		c := routing.NewContext(res, httptest.NewRequest("GET", "/?data=data", nil), mw, handler)
		assert.Nil(t, c.Next())
		assert.Equal(t, http.StatusOK, res.Code)
		assert.Equal(t, "data", res.Body.String())
		assert.Equal(t, "boom", logs.String())
	})
}

type panicFlushWriter struct {
	header http.Header
	codes  []int
	body   strings.Builder
}

func (w *panicFlushWriter) Header() http.Header { return w.header }

func (w *panicFlushWriter) WriteHeader(code int) {
	w.codes = append(w.codes, code)
}

func (w *panicFlushWriter) Write(p []byte) (int, error) {
	_, _ = w.body.Write(p)
	return len(p), nil
}

func (w *panicFlushWriter) FlushError() error {
	w.WriteHeader(http.StatusOK)
	panic("flush panicked")
}

func TestErrorHandlerFlushPanicAfterCommit(t *testing.T) {
	var logs lockedBuffer
	sw := &panicFlushWriter{header: make(http.Header)}
	handler := func(c *routing.Context) error {
		return http.NewResponseController(c.Response).Flush()
	}
	c := routing.NewContext(sw, httptest.NewRequest("GET", "/", nil), Recovery(lockedLogger(&logs)), handler)
	assert.Nil(t, c.Next())
	assert.Equal(t, []int{http.StatusOK}, sw.codes)
	assert.Equal(t, "", sw.body.String())
	assert.Contains(t, logs.String(), "flush panicked")
}

// commitThenPanicFlusher commits a 200 status on the real server response and
// panics from FlushError.
type commitThenPanicFlusher struct {
	http.ResponseWriter
}

func (w *commitThenPanicFlusher) FlushError() error {
	w.WriteHeader(http.StatusOK)
	panic("flush panicked")
}

func TestErrorHandlerFlushPanicAfterCommitRealServer(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(Recovery(lockedLogger(&logs)))
	r.Get("/flush", func(c *routing.Context) error {
		return http.NewResponseController(c.Response).Flush()
	})
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeHTTP(&commitThenPanicFlusher{ResponseWriter: w}, req)
	})

	code, body, serverLog := serveErrorCase(t, h, "/flush")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "", body)
	assert.Contains(t, logs.String(), "flush panicked")
	assert.NotContains(t, serverLog, "superfluous")
	assert.NotContains(t, serverLog, "WriteHeader")
}

func TestErrorHandlerInformationalResponseThenError(t *testing.T) {
	var logs lockedBuffer
	r := routing.New()
	r.Use(ErrorHandler(lockedLogger(&logs)))
	r.Get("/hints", func(c *routing.Context) error {
		c.Response.WriteHeader(http.StatusEarlyHints)
		return errors.New("boom")
	})

	code, body, serverLog := serveErrorCase(t, r, "/hints")
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Equal(t, "boom", body)
	assert.Equal(t, "boom", logs.String())
	assert.NotContains(t, serverLog, "superfluous")
}

func TestErrorHandlerWithAccessLogger(t *testing.T) {
	for name, accessOutside := range map[string]bool{
		"access outside fault": true,
		"access inside fault":  false,
	} {
		t.Run(name, func(t *testing.T) {
			var logs lockedBuffer
			var accessLog lockedBuffer
			r := routing.New()
			logger := access.Logger(access.LogFunc(lockedLogger(&accessLog)))
			errorHandler := ErrorHandler(lockedLogger(&logs))
			if accessOutside {
				r.Use(logger, errorHandler)
			} else {
				r.Use(errorHandler, logger)
			}
			r.Get("/partial", partialThenError)

			code, body, serverLog := serveErrorCase(t, r, "/partial")
			assert.Equal(t, http.StatusOK, code)
			assert.Equal(t, "partial", body)
			assert.Equal(t, "boom", logs.String())
			assert.Contains(t, accessLog.String(), "GET /partial HTTP/1.1 200 7")
			assert.NotContains(t, serverLog, "superfluous")
		})
	}
}
