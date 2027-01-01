// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const importFixture = "Private-key-format: v1.2\nAlgorithm: 13\nPrivateKey: test-only-marker\n"

func newImportClient(t *testing.T, handler http.HandlerFunc, options ...Option) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	c, err := NewClient(append([]Option{WithBaseURL(srv.URL), WithAPIKey("test-token"), WithHTTPClient(srv.Client())}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c, srv
}

func TestDNSSECImportKey(t *testing.T) {
	for _, tc := range []struct {
		typ    DNSSECKeyType
		active bool
		sep    *bool
	}{
		{DNSSECKeyTypeCSK, true, new(true)},
		{DNSSECKeyTypeZSK, false, new(false)},
		{DNSSECKeyTypeKSK, false, nil},
	} {
		t.Run(string(tc.typ), func(t *testing.T) {
			c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.TLS == nil || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("expected authenticated TLS request")
				}
				if r.Method != "POST" || r.URL.Path != "/api/v2/zones/7/dnssec/keys/import" || r.URL.RawQuery != "" {
					t.Errorf("%s %s", r.Method, r.URL)
				}
				var body map[string]any
				decodeBody(t, r, &body)
				want := map[string]any{"type": string(tc.typ), "privatekey": importFixture}
				if tc.active {
					want["active"] = true
				}
				if !equalJSONMaps(body, want) {
					t.Error("wrong import payload")
				}
				key := dnssecKeyJSON(9, tc.active)
				key["type"] = string(tc.typ)
				key["sep"] = tc.sep
				writeEnvelope(t, w, 201, key)
			})
			key, resp, err := c.DNSSEC.ImportKey(t.Context(), 7, DNSSECKeyImportOpts{Type: tc.typ, PrivateKey: importFixture, Active: tc.active})
			if err != nil || resp.StatusCode != 201 || key.ID != 9 || key.Type != tc.typ || key.Active != tc.active || key.AlgorithmID != 13 || key.Algorithm != "ecdsa256" || key.Bits != 256 || key.DNSKey == nil || len(key.DS) != 1 || key.KeyTag != 46395 {
				t.Fatalf("key=%+v err=%v", key, err)
			}
			if (key.SEP == nil) != (tc.sep == nil) || key.SEP != nil && *key.SEP != *tc.sep {
				t.Errorf("SEP %v, want %v", key.SEP, tc.sep)
			}
			if len(resp.Request.Header) != 0 || resp.Request.GetBody != nil || resp.Request.Body != nil {
				t.Error("returned request retains private key")
			}
		})
	}
}

func TestDNSSECImportValidation(t *testing.T) {
	c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid input reached server") })
	for _, tc := range []struct {
		name string
		zone int
		typ  DNSSECKeyType
		key  string
	}{
		{"zero", 0, DNSSECKeyTypeCSK, importFixture},
		{"negative", -1, DNSSECKeyTypeCSK, importFixture},
		{"blank type", 1, " ", importFixture},
		{"unknown type", 1, "unknown", importFixture},
		{"missing type", 1, "", importFixture},
		{"empty", 1, DNSSECKeyTypeKSK, "  "},
		{"PEM", 1, DNSSECKeyTypeCSK, "-----BEGIN PRIVATE KEY-----"},
		{"missing algorithm", 1, DNSSECKeyTypeCSK, "Private-key-format: v1.2"},
		{"missing version", 1, DNSSECKeyTypeCSK, "Algorithm: 13"},
		{"oversize", 1, DNSSECKeyTypeCSK, importFixture + strings.Repeat("x", maxISCKeyBytes-len(importFixture)+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if key, resp, err := c.DNSSEC.ImportKey(t.Context(), tc.zone, DNSSECKeyImportOpts{Type: tc.typ, PrivateKey: tc.key}); key != nil || resp != nil || err == nil {
				t.Errorf("expected local error: %v", err)
			}
		})
	}
}

func TestDNSSECImportRedaction(t *testing.T) {
	opts := DNSSECKeyImportOpts{Type: DNSSECKeyTypeCSK, PrivateKey: importFixture}
	encoded, err := json.Marshal(opts)
	if err != nil || strings.Contains(fmt.Sprintf("%v %+v %#v %s", opts, opts, opts, encoded), "test-only-marker") {
		t.Fatal("private key visible in formatted options")
	}
	for _, code := range []int{200, 400, 401, 403, 404, 409, 429, 500, 502} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var calls atomic.Int32
			var debug bytes.Buffer
			c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if code == 502 {
					http.Error(w, importFixture, code)
					return
				}
				writeErrorWithData(t, w, code, importFixture, map[string]string{"echo": importFixture})
			}, WithDebugWriter(&debug), WithRetry(3))
			key, resp, err := c.DNSSEC.ImportKey(t.Context(), 7, opts)
			var api *APIError
			if key != nil || resp.StatusCode != code || !errors.As(err, &api) || api.StatusCode != code || calls.Load() != 1 {
				t.Fatalf("expected one HTTP %d failure", code)
			}
			if len(resp.Request.Header) != 0 || (code >= 400 && api.Message == "DNSSEC key import failed") || strings.Contains(api.Message, ": OK") || len(api.Data()) != 0 || api.Details != "" || strings.Contains(err.Error()+debug.String(), "test-only-marker") {
				t.Error("private key visible in error or debug output")
			}
		})
	}
}

func TestDNSSECImportRejectsRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("import followed redirect") }))
	defer target.Close()
	for _, code := range []int{301, 302, 303, 307, 308} {
		c, srv := newImportClient(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, code) })
		_, resp, err := c.DNSSEC.ImportKey(t.Context(), 7, DNSSECKeyImportOpts{Type: DNSSECKeyTypeKSK, PrivateKey: importFixture})
		if err == nil || resp == nil || resp.StatusCode != code || srv.Client().CheckRedirect != nil {
			t.Fatalf("redirect: %v %v", resp, err)
		}
	}
}

func TestDNSSECImportInvalidResponse(t *testing.T) {
	for _, body := range []string{"test-only-marker", `{"success":true,"data":{}}`} {
		c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
		key, resp, err := c.DNSSEC.ImportKey(t.Context(), 7, DNSSECKeyImportOpts{Type: DNSSECKeyTypeCSK, PrivateKey: importFixture})
		if err == nil || key != nil || resp == nil || strings.Contains(err.Error(), "test-only-marker") {
			t.Error("expected sanitized response error")
		}
	}
}

func TestDNSSECImportContext(t *testing.T) {
	opts := DNSSECKeyImportOpts{Type: DNSSECKeyTypeCSK, PrivateKey: importFixture}
	c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("canceled request reached server") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.DNSSEC.ImportKey(ctx, 7, opts); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(t.Context(), 0)
	defer cancel()
	if _, _, err := c.DNSSEC.ImportKey(ctx, 7, opts); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestDNSSECImportTransportError(t *testing.T) {
	var debug bytes.Buffer
	hc := &http.Client{Transport: metricsTransport(func(req *http.Request) (*http.Response, error) {
		_ = req.Body.Close()
		return nil, errors.New(importFixture)
	})}
	c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("test"), WithHTTPClient(hc), WithDebugWriter(&debug))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.DNSSEC.ImportKey(t.Context(), 7, DNSSECKeyImportOpts{Type: DNSSECKeyTypeZSK, PrivateKey: importFixture})
	if err == nil || strings.Contains(err.Error()+debug.String(), "test-only-marker") {
		t.Error("expected sanitized transport error")
	}
}

func TestDNSSECImportMetrics(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()
	c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) { writeEnvelope(t, w, 201, dnssecKeyJSON(9, false)) }, WithInstrumentation(reg))
	key, _, err := c.DNSSEC.ImportKey(t.Context(), 7, DNSSECKeyImportOpts{Type: DNSSECKeyTypeCSK, PrivateKey: importFixture})
	if err != nil || key.SEP != nil {
		t.Fatalf("expected omitted SEP: %v %v", key, err)
	}
	checkMetrics(t, reg, map[string]float64{
		"poweradmin_api_in_flight_requests":                                                              0,
		"poweradmin_api_request_duration_seconds method=post":                                            1,
		"poweradmin_api_requests_total api_endpoint=/zones/{id}/dnssec/keys/import code=201 method=post": 1,
	})
}

func TestDNSSECImportLocalHTTP(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeEnvelope(t, w, 201, dnssecKeyJSON(9, false))
	})
	opts := DNSSECKeyImportOpts{Type: DNSSECKeyTypeCSK, PrivateKey: importFixture}
	if _, resp, err := c.DNSSEC.ImportKey(t.Context(), 7, opts); err == nil || resp != nil || calls.Load() != 0 {
		t.Fatal("HTTP allowed by default")
	}
	opts.AllowInsecureLoopback = true
	if _, _, err := c.DNSSEC.ImportKey(t.Context(), 7, opts); err != nil || calls.Load() != 1 {
		t.Fatalf("loopback opt-in: %v", err)
	}
	for _, endpoint := range []string{"http://example.org", "http://127.0.0.1.example.org", "http://192.0.2.1", "http://127.0.0.1@example.org", "ftp://127.0.0.1", "https:///path"} {
		if err := opts.validate(7, endpoint); err == nil {
			t.Errorf("accepted %q", endpoint)
		}
	}
	if err := opts.validate(7, "http://[::1]:8080"); err != nil {
		t.Fatal(err)
	}
}

func TestDNSSECImportSizeLimit(t *testing.T) {
	key := strings.ReplaceAll(importFixture, "\n", "\r\n")
	opts := DNSSECKeyImportOpts{Type: DNSSECKeyTypeCSK, PrivateKey: key + strings.Repeat("x", maxISCKeyBytes-len(key))}
	if err := opts.validate(7, "https://example.org"); err != nil {
		t.Fatal(err)
	}
	opts.PrivateKey += "ü"
	if err := opts.validate(7, "https://example.org"); err == nil {
		t.Fatal("accepted oversized key")
	}
}

func TestDNSSECImportLeavesClientUnchanged(t *testing.T) {
	var imports, reads atomic.Int32
	c, _ := newImportClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			imports.Add(1)
			writeError(t, w, 429, "rate limited")
			return
		}
		if reads.Add(1) == 1 {
			writeError(t, w, 429, "rate limited")
			return
		}
		writeEnvelope(t, w, 200, dnssecKeyJSON(9, false))
	}, WithRetry(2), WithRetryBackoff(func(int) time.Duration { return 0 }))
	_, resp, err := c.DNSSEC.ImportKey(t.Context(), 7, DNSSECKeyImportOpts{Type: DNSSECKeyTypeZSK, PrivateKey: importFixture})
	if err == nil || resp == nil || resp.StatusCode != 429 || imports.Load() != 1 || resp.Request.Header.Get("Authorization") != "" {
		t.Fatal("unexpected import retry or retained credentials")
	}
	_, readResp, err := c.DNSSEC.GetKey(t.Context(), 7, 9)
	if err != nil || reads.Load() != 2 || readResp.Request.Header.Get("Authorization") == "" {
		t.Fatalf("regular request behavior changed: %v", err)
	}
}
