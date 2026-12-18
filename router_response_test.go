package routing

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

// lockedBuffer receives server log lines written by net/http while the test reads them.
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

func serveRouterCase(t *testing.T, r http.Handler, path string) (statusCode int, body, serverLog string) {
	t.Helper()
	var buf lockedBuffer
	srv := httptest.NewUnstartedServer(r)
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

func TestRouterHandleErrorAfterWriteStarted(t *testing.T) {
	r := New()
	r.Get("/partial", func(c *Context) error {
		_ = c.Write("partial")
		return errors.New("boom")
	})

	code, body, serverLog := serveRouterCase(t, r, "/partial")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "partial", body)
	assert.NotContains(t, serverLog, "superfluous")
	assert.NotContains(t, serverLog, "WriteHeader")
}

func TestRouterHandleErrorAfterWriteHeaderAndError(t *testing.T) {
	r := New()
	r.Get("/no-content", func(c *Context) error {
		c.Response.WriteHeader(http.StatusNoContent)
		return errors.New("boom")
	})

	code, body, serverLog := serveRouterCase(t, r, "/no-content")
	assert.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, "", body)
	assert.NotContains(t, serverLog, "superfluous")
	assert.NotContains(t, serverLog, "WriteHeader")
}

func TestRouterHandleErrorKeepsWriteHeaderDiagnostics(t *testing.T) {
	r := New()
	r.Get("/duplicate", func(c *Context) error {
		c.Response.WriteHeader(http.StatusCreated)
		c.Response.WriteHeader(http.StatusInternalServerError)
		return nil
	})

	code, _, serverLog := serveRouterCase(t, r, "/duplicate")
	assert.Equal(t, http.StatusCreated, code)
	assert.Contains(t, serverLog, "superfluous response.WriteHeader call")
}

func TestRouterHandleErrorBeforeWrite(t *testing.T) {
	r := New()
	r.Get("/err", func(c *Context) error {
		return NewHTTPError(http.StatusNotFound, "missing")
	})

	code, body, serverLog := serveRouterCase(t, r, "/err")
	assert.Equal(t, http.StatusNotFound, code)
	assert.Equal(t, "missing\n", body)
	assert.NotContains(t, serverLog, "superfluous")
}
