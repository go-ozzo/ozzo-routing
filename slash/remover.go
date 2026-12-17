// Copyright 2016 Qiang Xue. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package slash provides a trailing slash remover handler for the ozzo routing package.
package slash

import (
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/go-ozzo/ozzo-routing/v2"
)

// Remover returns a handler that removes the trailing slash (if any) from the requested URL.
// The handler will redirect the browser to the new URL without the trailing slash.
// The status parameter should be either http.StatusMovedPermanently (301) or http.StatusFound (302), which is to
// be used for redirecting GET requests. For other requests, the status code will be http.StatusTemporaryRedirect (307).
// If the original URL has no trailing slash, the handler will do nothing. For example,
//
//	import (
//	    "net/http"
//	    "github.com/go-ozzo/ozzo-routing/v2"
//	    "github.com/go-ozzo/ozzo-routing/v2/slash"
//	)
//
//	r := routing.New()
//	r.Use(slash.Remover(http.StatusMovedPermanently))
//
// The redirect target is cleaned the way http.Redirect cleans a path and always stays on the same host:
// leading slashes and backslashes collapse to one, so "//example.com/" redirects to "/example.com".
// It is sent as an escaped path, so spaces and control characters are percent-encoded in the Location header.
//
// Note that Remover relies on HTTP redirection to remove the trailing slashes.
// If you do not want redirection, please set `Router.IgnoreTrailingSlash` to be true without using Remover.
func Remover(status int) routing.Handler {
	return func(c *routing.Context) error {
		if p := c.Request.URL.Path; p != "/" && strings.HasSuffix(p, "/") {
			code := status
			if c.Request.Method != "GET" {
				code = http.StatusTemporaryRedirect
			}
			http.Redirect(c.Response, c.Request, redirectTarget(p), code)
			c.Abort()
		}
		return nil
	}
}

// redirectTarget returns the request path without its trailing slashes as an escaped path on
// the same host. http.Redirect leaves a value that starts with "//" in Location unchanged, and
// browsers resolve "//host" — and "/\host", as browsers treat "\" as "/" in http(s) URLs — as
// a reference to another host (GHSA-qwv5-gg8q-448h). Browsers also drop tab and newline
// characters before parsing, so the result is percent-encoded and leaves as "/%09/host" rather
// than as a raw tab that would turn into "//host".
func redirectTarget(p string) string {
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/"
	}
	p = path.Clean(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 && (p[1] == '/' || p[1] == '\\') {
		p = "/" + strings.TrimLeft(p[1:], `/\`)
	}
	return (&url.URL{Path: p}).EscapedPath()
}
