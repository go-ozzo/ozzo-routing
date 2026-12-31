# Changelog

All notable changes to this project are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Releases before v2.4.1 are described on the [GitHub releases page](https://github.com/go-ozzo/ozzo-routing/releases).

## [Unreleased]

### Fixed

- `ReadFormData` now returns a range error when a number overflows its destination field or slice element.

## [2.6.1] - 2026-12-18

### Changed

- deps: github.com/golang-jwt/jwt/v5 v5.3.1 → v5.4.0. The new version validates more strictly: tokens with CR or LF
  in a header, claims or signature segment are rejected as malformed, and `exp: 0` is treated as expired (a
  NumericDate of 0 is 1970-01-01), not as a missing claim, so a token carrying `exp: 0` now gets 401. The expired
  token error now says how long ago the token expired (`token is expired by 1h0m0s`), which appears in the 401
  message. `MapClaims.GetAudience` now returns `jwt.ErrInvalidType` for an invalid `aud` type instead of ignoring
  it; that is an upstream accessor change, and `auth.JWT`, which performs no audience validation, still accepts
  such a token.

## [2.6.0] - 2026-12-18

### Added

- `Context.ResponseStarted()` reports whether a final response has started, the response has been flushed, or the
  connection has been hijacked. Informational responses (100-199 other than 101) do not count. Error middleware can
  use it to avoid writing a second status or an error body after the response is already on the wire.
- `access.LogResponseWriter.Unwrap()` returns the wrapped `http.ResponseWriter` so `http.ResponseController` and
  middleware that look for optional interfaces can reach it.

### Fixed

- `fault.ErrorHandler` and `fault.Recovery` no longer write a status and an error body after the response has already
  started: the error is still logged, the converter is skipped, and the response stays as written. A converter that
  writes the response and returns nil is no longer followed by a second status. `Router.handleError` returns without
  rendering in the same case. This removes net/http's `superfluous response.WriteHeader call` warning and stops error
  text from being appended to a partially written body. (#48)

### Changed

- `Context.Response` is now a wrapper around the writer passed to `NewContext` or `ServeHTTP` that tracks whether the
  response has started. It keeps the optional interfaces of the wrapped writer (`http.Flusher`, `http.Hijacker`,
  `http.Pusher`, `http.CloseNotifier`, `io.ReaderFrom`, plus `Unwrap`, `io.StringWriter` and `FlushError`), but its
  dynamic type is private: a concrete-type assertion on `Context.Response` (for example
  `c.Response.(*httptest.ResponseRecorder)` in handler tests) no longer succeeds. Use `Context.ResponseStarted()` for
  the started state. (#48)

## [2.5.1] - 2026-12-17

### Security

- `slash.Remover` no longer redirects the browser to another host. A request path that decoded to `//host` (for
  example `/%2fhost/`) or `/\host` (`/%5chost/`) was passed to `http.Redirect` as is, and the browser read the
  `Location: //host` header as a network-path reference to the attacker's host; a tab before the second slash
  (`/%09/host/`), which browsers drop, did the same. Leading slashes and backslashes now collapse to one and the
  target is sent as an escaped path, so `//host` is redirected to `/host` and `%09` stays `%09`. The redirect
  status is per request as well: a non-GET request no longer switches the status of later GET requests from the
  configured one to 307.
  ([GHSA-qwv5-gg8q-448h](https://github.com/go-ozzo/ozzo-routing/security/advisories/GHSA-qwv5-gg8q-448h))

## [2.5.0] - 2026-10-27

### BREAKING

- **`auth` uses `github.com/golang-jwt/jwt/v5`** instead of `github.com/golang-jwt/jwt` (v3, unmaintained, advisory
  GO-2025-3553 / CVE-2025-30204 without a fixed version). `JWTTokenHandler`, `DefaultJWTTokenHandler` and `NewJWT`
  take jwt/v5 types, and the token stored under `"JWT"` is a jwt/v5 `*jwt.Token`. Change the import to
  `github.com/golang-jwt/jwt/v5` wherever you handle these tokens. Left on v3, custom token handlers and `NewJWT`
  calls fail to compile, and **`c.Get("JWT").(*jwt.Token)` compiles but panics at runtime**. Validation keeps the
  same rules (signing method pinned; `exp`, `nbf` and `iat` checked); jwt/v5 is stricter at the `exp` second, on
  fractional `exp` values and on trailing data in the claims, and words the 401 messages differently. A v3
  `jwt.TimeFunc` used for clock skew is silently ignored now: use `JWTOptions.Leeway`. See [UPGRADE.md](UPGRADE.md).

### Added

- `file.ServerOptions.FS`: serve files from an `fs.FS`, such as an `embed.FS`, instead of `RootPath`. Names are
  cleaned the same way `http.Dir` cleans them, and the `PathMap` target bounds requests as it does for `RootPath`.
  (#68, @zekroTJA)
- `auth.JWTOptions.Leeway`: the clock skew allowed when checking `exp`, `nbf` and `iat`.

### Changed

- **Go 1.21 or newer is required** (was 1.13). It is the minimum of jwt/v5 and of the `io/fs` support in this
  release, and the oldest Go the CI tests.
- deps: github.com/golang-jwt/jwt v3.2.2 → github.com/golang-jwt/jwt/v5 v5.3.1 (see BREAKING). The v2.4.1
  pre-check for bearer tokens without exactly two periods is removed: jwt/v5 splits tokens without the per-period
  allocation, and a test keeps such headers cheap.
- deps: github.com/stretchr/testify v1.4.0 → v1.12.1.
- deps: github.com/golang/gddo is removed. The repository is archived; `content.LanguageNegotiator` now parses
  `Accept-Language` with a copy of its `ParseAccept` in an internal package, with gddo's tests. Behaviour is unchanged.

### Fixed

- `cors.Handler` answers a preflight with only the requested headers that `AllowHeaders` allows. It used to echo the
  whole `Access-Control-Request-Headers` value as soon as one name was allowed, approving the others too. With an
  explicit `AllowHeaders` list the allowed names now come back comma-joined without the original spacing
  (`X-Ping,X-Pong`); with `AllowHeaders: "*"` the request value is echoed as before. (#72, @bensynapse)

### Internal

- CI on GitHub Actions: tests with the race detector on Linux (oldstable, stable), Windows and macOS (stable) and on
  the minimum Go from `go.mod`, a linux/386 build, golangci-lint v2.15.0, gofmt and `go mod tidy` checks,
  govulncheck, and coverage on Codecov. Travis CI is removed.
- golangci-lint configuration and fixes for its findings; no behaviour changes.
- SECURITY.md, CONTRIBUTING.md, CODEOWNERS, Dependabot for GitHub Actions, `.gitattributes` keeping LF line endings.

## [2.4.1] - 2026-10-27

### Security

- `file.Server` no longer serves files outside the directory a `PathMap` entry maps to. Dot segments in the
  request path, plain or percent-encoded, reached any file under `RootPath`, and a prefix without a trailing slash
  mapped to a target with one (`"/static": "/ui/"`) let `/static../name` reach the directory above the mapped one.
  Such requests now get 404; every other request is resolved exactly as before. ([GHSA-g7pf-jc4r-mx95](https://github.com/go-ozzo/ozzo-routing/security/advisories/GHSA-g7pf-jc4r-mx95))
- `file.Server` and `file.Content` no longer put the server's file path into 404 messages, which the router and
  `fault.ErrorHandler` send to the client. The message is now `Not Found`.
- `auth.JWT` rejects a bearer token that does not contain exactly two periods before handing it to golang-jwt v3,
  whose parser allocates about 16 bytes per byte of such a header
  ([GO-2025-3553](https://pkg.go.dev/vuln/GO-2025-3553), CVE-2025-30204). Valid tokens and the 401 response are
  unchanged. golang-jwt v3 is replaced with jwt/v5 in v2.5.0.

### Fixed

- `file.Server` serves `IndexFile` for directory requests on Windows, where it answered 404 because the index path
  was joined with backslashes.

[Unreleased]: https://github.com/go-ozzo/ozzo-routing/compare/v2.6.1...HEAD
[2.6.1]: https://github.com/go-ozzo/ozzo-routing/compare/v2.6.0...v2.6.1
[2.6.0]: https://github.com/go-ozzo/ozzo-routing/compare/v2.5.1...v2.6.0
[2.5.1]: https://github.com/go-ozzo/ozzo-routing/compare/v2.5.0...v2.5.1
[2.5.0]: https://github.com/go-ozzo/ozzo-routing/compare/v2.4.1...v2.5.0
[2.4.1]: https://github.com/go-ozzo/ozzo-routing/compare/v2.4.0...v2.4.1
