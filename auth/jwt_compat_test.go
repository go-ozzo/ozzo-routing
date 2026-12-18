// Copyright 2016 Qiang Xue. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-ozzo/ozzo-routing/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
)

// JWTOptions.Leeway allows clock skew on exp, nbf and iat; without it there is none.
func TestJWTLeeway(t *testing.T) {
	now := time.Now().Unix()
	tokens := map[string]string{
		"expired 30s ago":         mustNewJWT(t, jwt.MapClaims{"exp": now - 30}),
		"valid from 30s from now": mustNewJWT(t, jwt.MapClaims{"nbf": now + 30}),
		"issued 30s from now":     mustNewJWT(t, jwt.MapClaims{"iat": now + 30}),
	}
	expired := mustNewJWT(t, jwt.MapClaims{"exp": now - 120})
	for _, test := range []struct {
		id     string
		leeway time.Duration
		token  string
		ok     bool
	}{
		{"expired, no leeway", 0, tokens["expired 30s ago"], false},
		{"expired, within leeway", time.Minute, tokens["expired 30s ago"], true},
		{"expired, beyond leeway", time.Minute, expired, false},
		{"nbf, no leeway", 0, tokens["valid from 30s from now"], false},
		{"nbf, within leeway", time.Minute, tokens["valid from 30s from now"], true},
		{"iat, no leeway", 0, tokens["issued 30s from now"], false},
		{"iat, within leeway", time.Minute, tokens["issued 30s from now"], true},
	} {
		h := JWT(leewaySecret, JWTOptions{Leeway: test.leeway})
		req, _ := http.NewRequest("GET", "/users/", nil)
		req.Header.Set("Authorization", "Bearer "+test.token)
		err := h(routing.NewContext(httptest.NewRecorder(), req))
		if test.ok {
			assert.Nil(t, err, test.id)
		} else {
			assert.NotNil(t, err, test.id)
		}
	}
}

const leewaySecret = "secret-key"

// mustNewJWT signs claims with leewaySecret.
func mustNewJWT(t *testing.T, claims jwt.MapClaims) string {
	s, err := NewJWT(claims, leewaySecret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// unsignedToken builds a token with the given header and claims JSON and no valid signature.
func unsignedToken(header, claims, signature string) string {
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(header)) + "." + enc.EncodeToString([]byte(claims)) + "." + signature
}

// signHMAC signs a raw signing input (base64url header + "." + base64url claims) with
// HMAC-SHA256, so a test can build a token whose segments contain characters the
// base64 decoder ignores, such as CR and LF.
func signHMAC(secret, signingInput string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// insertMiddle inserts s in the middle of seg.
func insertMiddle(seg, s string) string {
	mid := len(seg) / 2
	return seg[:mid] + s + seg[mid:]
}

// TestJWTValidation pins which tokens auth.JWT accepts. These are the rules of the
// golang-jwt v3 era (exp, nbf and iat are all checked; the signing method is pinned),
// and they must hold whichever JWT library the handler uses. jwt/v5 v5.4.0 tightened
// two of them deliberately: exp=0 is expired (RFC 7519 NumericDate 0 is 1970-01-01),
// not unset, and a segment with CR or LF is rejected as malformed.
func TestJWTValidation(t *testing.T) {
	const secret = "secret-key"
	now := time.Now().Unix()
	sign := func(claims jwt.MapClaims, key string, method ...jwt.SigningMethod) string {
		s, err := NewJWT(claims, key, method...)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	valid := sign(jwt.MapClaims{"id": "100"}, secret)
	dot := strings.LastIndex(valid, ".")
	first := strings.Index(valid, ".")
	headerSeg, claimsSeg := valid[:first], valid[first+1:dot]

	tests := []struct {
		id    string
		token string
		ok    bool
	}{
		{"no time claims", valid, true},
		{"exp in the future", sign(jwt.MapClaims{"exp": now + 3600}, secret), true},
		{"exp in the past", sign(jwt.MapClaims{"exp": now - 3600}, secret), false},
		{"exp not a number", sign(jwt.MapClaims{"exp": "tomorrow"}, secret), false},
		{"exp zero is expired", sign(jwt.MapClaims{"exp": 0}, secret), false},
		{"nbf in the past", sign(jwt.MapClaims{"nbf": now - 3600}, secret), true},
		{"nbf in the future", sign(jwt.MapClaims{"nbf": now + 3600}, secret), false},
		{"iat in the past", sign(jwt.MapClaims{"iat": now - 3600}, secret), true},
		{"iat in the future", sign(jwt.MapClaims{"iat": now + 3600}, secret), false},
		{"wrong key", sign(jwt.MapClaims{"id": "100"}, "other-key"), false},
		{"other HMAC method", sign(jwt.MapClaims{"id": "100"}, secret, jwt.SigningMethodHS512), false},
		{"alg none", unsignedToken(`{"alg":"none","typ":"JWT"}`, `{"id":"100"}`, ""), false},
		{"tampered claims", unsignedToken(`{"alg":"HS256","typ":"JWT"}`, `{"id":"1"}`, valid[dot+1:]), false},
		{"signature cut", valid[:dot+1], false},
		{"line feed in header segment", signHMAC(secret, insertMiddle(headerSeg, "\n")+"."+claimsSeg), false},
		{"carriage return in claims segment", signHMAC(secret, headerSeg+"."+insertMiddle(claimsSeg, "\r")), false},
		{"line feed in signature segment", valid + "\n", false},
		{"garbage segments", "a.b.c", false},
		{"two segments", "a.b", false},
		{"empty", "", false},
	}
	for _, test := range tests {
		h := JWT(secret)
		res := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/users/", nil)
		req.Header.Set("Authorization", "Bearer "+test.token)
		c := routing.NewContext(res, req)
		err := h(c)
		if test.ok {
			assert.Nil(t, err, test.id)
			assert.NotNil(t, c.Get("JWT"), test.id)
			continue
		}
		if assert.NotNil(t, err, test.id) {
			assert.Equal(t, http.StatusUnauthorized, err.(routing.HTTPError).StatusCode(), test.id)
		}
		assert.Equal(t, `Bearer realm="API"`, res.Header().Get("WWW-Authenticate"), test.id)
		assert.Nil(t, c.Get("JWT"), test.id)
	}
}
