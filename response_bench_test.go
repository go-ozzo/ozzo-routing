package routing_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	routing "github.com/go-ozzo/ozzo-routing/v2"
	"github.com/go-ozzo/ozzo-routing/v2/fault"
)

type discardResponseWriter struct {
	header http.Header
}

func (w *discardResponseWriter) Header() http.Header         { return w.header }
func (w *discardResponseWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *discardResponseWriter) WriteHeader(int)             {}

func benchRouter(b *testing.B, useFault bool) {
	r := routing.New()
	if useFault {
		r.Use(fault.ErrorHandler(nil))
	}
	r.Get("/ping", func(c *routing.Context) error {
		_, err := c.Response.Write([]byte("ok"))
		return err
	})
	req := httptest.NewRequest("GET", "/ping", nil)
	w := &discardResponseWriter{header: make(http.Header)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.ServeHTTP(w, req)
	}
}

func BenchmarkRouterMinimal(b *testing.B) {
	benchRouter(b, false)
}

func BenchmarkRouterErrorHandler(b *testing.B) {
	benchRouter(b, true)
}
