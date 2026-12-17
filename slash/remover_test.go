// Copyright 2016 Qiang Xue. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package slash

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/go-ozzo/ozzo-routing/v2"
	"github.com/stretchr/testify/assert"
)

func TestRemover(t *testing.T) {
	h := Remover(http.StatusMovedPermanently)
	res := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/users/", nil)
	c := routing.NewContext(res, req)
	err := h(c)
	assert.Nil(t, err, "return value is nil")
	assert.Equal(t, http.StatusMovedPermanently, res.Code)
	assert.Equal(t, "/users", res.Header().Get("Location"))

	res = httptest.NewRecorder()
	req, _ = http.NewRequest("GET", "/", nil)
	c = routing.NewContext(res, req)
	err = h(c)
	assert.Nil(t, err, "return value is nil")
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "", res.Header().Get("Location"))

	res = httptest.NewRecorder()
	req, _ = http.NewRequest("GET", "/users", nil)
	c = routing.NewContext(res, req)
	err = h(c)
	assert.Nil(t, err, "return value is nil")
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "", res.Header().Get("Location"))

	res = httptest.NewRecorder()
	req, _ = http.NewRequest("POST", "/users/", nil)
	c = routing.NewContext(res, req)
	err = h(c)
	assert.Nil(t, err, "return value is nil")
	assert.Equal(t, http.StatusTemporaryRedirect, res.Code)
	assert.Equal(t, "/users", res.Header().Get("Location"))
}

// TestRemoverTargets checks that the Location is always a path on the same host and carries
// no raw control characters. A value starting with "//" is a network-path reference:
// http.Redirect writes it to Location unchanged, and browsers resolve it against another host.
// Browsers also read "/\" as "//" and drop tab and newline characters before parsing
// (GHSA-qwv5-gg8q-448h).
func TestRemoverTargets(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		code   int
		loc    string
	}{
		{"plain", "GET", "/users/", http.StatusMovedPermanently, "/users"},
		{"repeated trailing slashes", "GET", "/users//", http.StatusMovedPermanently, "/users"},
		{"inner double slash", "GET", "/a//b/", http.StatusMovedPermanently, "/a/b"},
		{"dot segments", "GET", "/a/../b/", http.StatusMovedPermanently, "/b"},
		{"only slashes", "GET", "//", http.StatusMovedPermanently, "/"},
		{"three slashes only", "GET", "///", http.StatusMovedPermanently, "/"},
		{"double leading slash", "GET", "//attacker.example/", http.StatusMovedPermanently, "/attacker.example"},
		{"triple leading slash", "GET", "///attacker.example/", http.StatusMovedPermanently, "/attacker.example"},
		{"double slash and trailing", "GET", "//attacker.example//", http.StatusMovedPermanently, "/attacker.example"},
		{"backslash after slash", "GET", `/\attacker.example/`, http.StatusMovedPermanently, "/attacker.example"},
		{"two backslashes after slash", "GET", `/\\attacker.example/`, http.StatusMovedPermanently, "/attacker.example"},
		{"slash backslash after slash", "GET", `//\attacker.example/`, http.StatusMovedPermanently, "/attacker.example"},
		{"tab before slash", "GET", "/\t/attacker.example/", http.StatusMovedPermanently, "/%09/attacker.example"},
		{"tab before backslash", "GET", "/\t\\attacker.example/", http.StatusMovedPermanently, "/%09%5Cattacker.example"},
		{"repeated tabs", "GET", "/\t\t/attacker.example/", http.StatusMovedPermanently, "/%09%09/attacker.example"},
		{"newline before slash", "GET", "/\n/attacker.example/", http.StatusMovedPermanently, "/%0A/attacker.example"},
		{"carriage return before slash", "GET", "/\r/attacker.example/", http.StatusMovedPermanently, "/%0D/attacker.example"},
		{"space and non-ASCII", "GET", "/a b/café/", http.StatusMovedPermanently, "/a%20b/caf%C3%A9"},
		{"query delimiter in path", "GET", "/a?b/", http.StatusMovedPermanently, "/a%3Fb"},
		{"double leading slash POST", "POST", "//attacker.example/", http.StatusTemporaryRedirect, "/attacker.example"},
		{"POST", "POST", "/users/", http.StatusTemporaryRedirect, "/users"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := Remover(http.StatusMovedPermanently)
			res := httptest.NewRecorder()
			req, _ := http.NewRequest(tt.method, "/", nil)
			req.URL = &url.URL{Path: tt.path}
			c := routing.NewContext(res, req)
			err := h(c)
			assert.Nil(t, err)
			assert.Equal(t, tt.code, res.Code)
			loc := res.Header().Get("Location")
			assert.Equal(t, tt.loc, loc)
			for i := 0; i < len(loc); i++ {
				if loc[i] < 0x20 || loc[i] == 0x7f {
					t.Fatalf("Location %q contains a raw control character at %d", loc, i)
				}
			}
		})
	}
}

// TestRemoverEncodedPath runs the handler behind a real server, which decodes %2f, %5c and
// %09 in the request path before the handler sees it.
func TestRemoverEncodedPath(t *testing.T) {
	r := routing.New()
	r.Use(Remover(http.StatusMovedPermanently))
	r.Get("/users", func(c *routing.Context) error { return c.Write("ok") })
	server := httptest.NewServer(r)
	defer server.Close()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	tests := []struct {
		path string
		loc  string
	}{
		{"/%2fattacker.example/", "/attacker.example"},
		{"//attacker.example/", "/attacker.example"},
		{"/%5cattacker.example/", "/attacker.example"},
		{"/%2f%2fattacker.example/", "/attacker.example"},
		{"/%09/attacker.example/", "/%09/attacker.example"},
		{"/%09%5cattacker.example/", "/%09%5Cattacker.example"},
		{"/%09%09/attacker.example/", "/%09%09/attacker.example"},
		{"/users/", "/users"},
	}
	for _, tt := range tests {
		resp, err := client.Get(server.URL + tt.path)
		if !assert.Nil(t, err, tt.path) {
			continue
		}
		resp.Body.Close()
		assert.Equal(t, http.StatusMovedPermanently, resp.StatusCode, tt.path)
		assert.Equal(t, tt.loc, resp.Header.Get("Location"), tt.path)
	}
}

// TestRemoverStatusPerRequest checks that one non-GET request does not change the status
// code of later GET requests.
func TestRemoverStatusPerRequest(t *testing.T) {
	h := Remover(http.StatusMovedPermanently)

	res := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/users/", nil)
	err := h(routing.NewContext(res, req))
	assert.Nil(t, err)
	assert.Equal(t, http.StatusTemporaryRedirect, res.Code)

	res = httptest.NewRecorder()
	req, _ = http.NewRequest("GET", "/users/", nil)
	err = h(routing.NewContext(res, req))
	assert.Nil(t, err)
	assert.Equal(t, http.StatusMovedPermanently, res.Code, "a non-GET request must not change the status of later GET requests")
}

// TestRemoverConcurrent runs GET and non-GET requests on one handler at the same time;
// run with -race it also checks that the configured status is never written.
func TestRemoverConcurrent(t *testing.T) {
	h := Remover(http.StatusMovedPermanently)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				res := httptest.NewRecorder()
				req, _ := http.NewRequest("GET", "/users/", nil)
				_ = h(routing.NewContext(res, req))
				assert.Equal(t, http.StatusMovedPermanently, res.Code)
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				res := httptest.NewRecorder()
				req, _ := http.NewRequest("POST", "/users/", nil)
				_ = h(routing.NewContext(res, req))
				assert.Equal(t, http.StatusTemporaryRedirect, res.Code)
			}
		}()
	}
	wg.Wait()
}
