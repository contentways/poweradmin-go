// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newAPIKeyClient(t *testing.T, h http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	c, err := NewClient(append([]Option{WithBaseURL(s.URL), WithHTTPClient(s.Client()), WithAPIKey("calling-key")}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func apiKeyMetadata() map[string]any {
	return map[string]any{
		"id": 3, "name": "batch", "owner_id": 5,
		"created_at": "2025-01-01T01:00:00+01:00", "last_used_at": nil, "expires_at": nil,
		"disabled": false, "read_only": false, "allowed_operations": nil, "zone_ids": []int{},
		"permission_template_id": nil, "status": "active",
	}
}

func TestAPIKeyLifecycle(t *testing.T) {
	const secret = "one-time-secret"
	var debug bytes.Buffer
	c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer calling-key" || r.TLS == nil {
			t.Error("expected authenticated TLS request")
		}
		m := apiKeyMetadata()
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /api/v2/api-keys":
			writeEnvelope(t, w, 200, []any{m})
		case "GET /api/v2/api-keys/3":
			m["owner_id"] = nil
			m["last_used_at"] = "2031-02-01T04:05:06Z"
			m["status"] = "expired"
			m["expires_at"] = "2031-02-02T00:00:00Z"
			writeEnvelope(t, w, 200, m)
		case "POST /api/v2/api-keys":
			var got map[string]any
			decodeBody(t, r, &got)
			want := map[string]any{"name": "batch", "read_only": false, "owner_id": float64(5), "zone_ids": []any{float64(42)}, "allowed_operations": []any{"view", "create"}, "expires_at": "2090-01-01T00:00:00Z", "permission_template_id": float64(8)}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("create: %v", got)
			}
			maps.Copy(m, want)
			m["secret_key"] = secret
			w.Header().Set("X-Reflected", secret)
			writeEnvelope(t, w, 201, m)
		case "PATCH /api/v2/api-keys/3":
			var got map[string]any
			decodeBody(t, r, &got)
			want := map[string]any{"disabled": true, "read_only": false}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("update: %v", got)
			}
			m["disabled"], m["status"] = true, "disabled"
			writeEnvelope(t, w, 200, m)
		case "DELETE /api/v2/api-keys/3":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	}, WithDebugWriter(&debug))
	ctx := t.Context()
	keys, _, err := c.APIKey.List(ctx)
	if err != nil || len(keys) != 1 || keys[0].ID != 3 || keys[0].AllowedOperations != nil || keys[0].ZoneIDs == nil || keys[0].LastUsedAt != nil || keys[0].CreatedAt.UTC().Hour() != 0 {
		t.Fatalf("list: %+v %v", keys, err)
	}
	key, _, err := c.APIKey.GetByID(ctx, 3)
	if err != nil || key == nil || key.Status != "expired" || key.LastUsedAt == nil || key.OwnerID != nil {
		t.Fatalf("get: %+v %v", key, err)
	}
	expiry := time.Date(2090, 1, 1, 1, 0, 0, 123, time.FixedZone("test", 3600))
	issued, resp, err := c.APIKey.Create(ctx, APIKeyCreateOpts{
		Name: "batch", OwnerID: new(5), PermissionTemplateID: new(8), ZoneIDs: []int{42},
		AllowedOperations: []string{"view", "create"}, ReadOnly: new(false), ExpiresAt: &expiry,
	})
	if err != nil || issued == nil || issued.ID != 3 || issued.SecretKey.Reveal() != secret || issued.OwnerID == nil || *issued.OwnerID != 5 || issued.PermissionTemplateID == nil || *issued.PermissionTemplateID != 8 || issued.ExpiresAt == nil || !issued.ExpiresAt.Equal(expiry.Truncate(time.Second)) || !reflect.DeepEqual(issued.ZoneIDs, []int{42}) || !reflect.DeepEqual(issued.AllowedOperations, []string{"view", "create"}) {
		t.Fatalf("create: %v", err)
	}
	if resp == nil || resp.StatusCode != 201 || resp.Request != nil || resp.Body != http.NoBody {
		t.Fatal("request or response retained credentials")
	}
	data, err := json.Marshal(issued)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{string(data), fmt.Sprint(issued), fmt.Sprintf("%+v %#v %q %#v", issued, issued, issued.SecretKey, resp), debug.String()} {
		if strings.Contains(text, secret) || strings.Contains(text, "calling-key") || strings.Contains(text, "secret_key") {
			t.Error("credential disclosed")
		}
	}
	updated, _, err := c.APIKey.Update(ctx, 3, APIKeyUpdateOpts{Disabled: new(true), ReadOnly: new(false)})
	if err != nil || updated == nil || !updated.Disabled || updated.Status != "disabled" {
		t.Fatalf("update: %+v %v", updated, err)
	}
	if resp, err = c.APIKey.Revoke(ctx, 3); err != nil || resp == nil || resp.StatusCode != 204 {
		t.Fatalf("revoke: %v", err)
	}
}

func TestAPIKeyScopes(t *testing.T) {
	minimal, err := (APIKeyCreateOpts{Name: "inherit"}).request()
	if err != nil || !reflect.DeepEqual(minimal, map[string]any{"name": "inherit"}) {
		t.Fatal("omitted fields must inherit restrictions")
	}
	explicit, err := (APIKeyCreateOpts{Name: "all", AllOperations: true, AllZones: true, NoExpiry: true, NoPermissionTemplate: true}).request()
	if err != nil || !reflect.DeepEqual(explicit, map[string]any{"name": "all", "zone_ids": []int{}, "allowed_operations": nil, "expires_at": nil, "permission_template_id": nil}) {
		t.Fatalf("explicit restrictions: %v %v", explicit, err)
	}
	patch, err := (APIKeyUpdateOpts{Name: new("new")}).request()
	if err != nil || !reflect.DeepEqual(patch, map[string]any{"name": "new"}) {
		t.Fatal("patch reset restrictions")
	}
}

func TestAPIKeyValidation(t *testing.T) {
	c := newAPIKeyClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	ctx := t.Context()
	for _, o := range []APIKeyCreateOpts{
		{}, {Name: " "}, {Name: "a\nb"}, {Name: "bad\xff"}, {Name: strings.Repeat("ü", 256)},
		{Name: "n", OwnerID: new(0)}, {Name: "n", ZoneIDs: []int{}}, {Name: "n", ZoneIDs: []int{-1}},
		{Name: "n", AllowedOperations: []string{}}, {Name: "n", AllowedOperations: []string{"read"}},
		{Name: "n", PermissionTemplateID: new(-1)}, {Name: "n", ExpiresAt: new(time.Time{})},
		{Name: "n", AllOperations: true, AllowedOperations: []string{"view"}},
		{Name: "n", AllZones: true, ZoneIDs: []int{1}},
		{Name: "n", NoExpiry: true, ExpiresAt: new(time.Now())},
		{Name: "n", NoPermissionTemplate: true, PermissionTemplateID: new(1)},
	} {
		if key, resp, err := c.APIKey.Create(ctx, o); err == nil || key != nil || resp != nil {
			t.Errorf("invalid options accepted: %+v", o)
		}
	}
	if _, _, err := c.APIKey.Update(ctx, 1, APIKeyUpdateOpts{}); err == nil {
		t.Error("empty patch")
	}
	if _, _, err := c.APIKey.Update(ctx, 0, APIKeyUpdateOpts{Name: new("n")}); err == nil {
		t.Error("bad update ID")
	}
	if _, _, err := c.APIKey.GetByID(ctx, 0); err == nil {
		t.Error("bad get ID")
	}
	if _, err := c.APIKey.Revoke(ctx, -1); err == nil {
		t.Error("bad revoke ID")
	}
}

func TestAPIKeyRequiresHTTPS(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("insecure request") })
	ctx := t.Context()
	if _, _, err := c.APIKey.List(ctx); err == nil {
		t.Error("list")
	}
	if _, _, err := c.APIKey.GetByID(ctx, 1); err == nil {
		t.Error("get")
	}
	if _, _, err := c.APIKey.Create(ctx, APIKeyCreateOpts{Name: "new"}); err == nil {
		t.Error("create")
	}
	if _, _, err := c.APIKey.Update(ctx, 1, APIKeyUpdateOpts{Name: new("n")}); err == nil {
		t.Error("update")
	}
	if _, err := c.APIKey.Revoke(ctx, 1); err == nil {
		t.Error("revoke")
	}
}

func TestAPIKeyErrors(t *testing.T) {
	const secret = "reflected-token"
	for _, status := range []int{307, 308, 400, 403, 404, 409, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			var debug bytes.Buffer
			c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", "/"+secret)
				writeErrorWithData(t, w, status, secret, map[string]any{"secret_key": secret})
			}, WithRetry(3), WithDebugWriter(&debug))
			got, resp, err := c.APIKey.Create(t.Context(), APIKeyCreateOpts{Name: "new"})
			api, ok := errors.AsType[*APIError](err)
			if !ok || api.StatusCode != status || got != nil || resp == nil || resp.StatusCode != status || calls.Load() != 1 {
				t.Fatalf("status %d calls %d", status, calls.Load())
			}
			if api.Data() != nil || strings.Contains(fmt.Sprint(err, resp, debug.String()), secret) || resp.Request != nil || resp.Header.Get("Location") != "" {
				t.Error("exposed server response")
			}
		})
	}
}

func TestAPIKeyMalformedResponse(t *testing.T) {
	for _, field := range []string{"id", "owner_id", "disabled", "secret_key", "zone_ids"} {
		t.Run(field, func(t *testing.T) {
			c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
				m := apiKeyMetadata()
				m["secret_key"] = "test"
				delete(m, field)
				writeEnvelope(t, w, 201, m)
			})
			if key, resp, err := c.APIKey.Create(t.Context(), APIKeyCreateOpts{Name: "batch"}); key != nil || err == nil || resp == nil {
				t.Errorf("missing %s", field)
			}
		})
	}
	c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			writeEnvelope(t, w, 200, nil)
			return
		}
		if r.URL.Path == "/api/v2/api-keys" {
			writeEnvelope(t, w, 200, []any{nil})
			return
		}
		writeEnvelope(t, w, 200, apiKeyMetadata())
	})
	if _, _, err := c.APIKey.GetByID(t.Context(), 2); err == nil {
		t.Error("wrong ID")
	}
	if _, _, err := c.APIKey.List(t.Context()); err == nil {
		t.Error("null list entry")
	}
	if _, err := c.APIKey.Revoke(t.Context(), 3); err == nil {
		t.Error("wrong status")
	}
}

func TestAPIKeyTransportErrors(t *testing.T) {
	var debug bytes.Buffer
	c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("caller"), WithDebugWriter(&debug), WithHTTPClient(&http.Client{
		Transport: metricsTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret") }),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.APIKey.List(t.Context()); err == nil || strings.Contains(fmt.Sprint(err, debug.String()), "secret") {
		t.Error("transport error leaked")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.APIKey.GetByID(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Error("lost cancellation")
	}
	expired, done := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer done()
	if _, _, err := c.APIKey.Update(expired, 1, APIKeyUpdateOpts{Disabled: new(true)}); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("lost deadline")
	}
}

func TestAPIKeyInvalidScopeMetadata(t *testing.T) {
	if _, err := decodeAPIKey(json.RawMessage("[]"), 0); err == nil {
		t.Error("accepted a JSON array as metadata")
	}
	for _, tc := range []struct {
		field string
		value any
	}{
		{"disabled", true}, {"status", "unexpected"}, {"status", "disabled"}, {"status", "expired"}, {"owner_id", 0}, {"permission_template_id", -1}, {"zone_ids", []any{nil}},
		{"zone_ids", []int{0}}, {"allowed_operations", []any{nil}}, {"allowed_operations", []string{"write"}},
	} {
		m := apiKeyMetadata()
		m[tc.field] = tc.value
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeAPIKey(raw, 3); err == nil {
			t.Errorf("accepted malformed %s", tc.field)
		}
	}
}

func TestAPIKeyMissingList(t *testing.T) {
	c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) { writeEnvelope(t, w, 200, nil) })
	if items, _, err := c.APIKey.List(t.Context()); err == nil || items != nil {
		t.Fatal("missing collection")
	}
}

func TestAPIKeyMismatch(t *testing.T) {
	const secret = "unverified-credential"
	c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
		m := apiKeyMetadata()
		if r.Method == "POST" {
			m["secret_key"] = secret
			writeEnvelope(t, w, 201, m)
			return
		}
		writeEnvelope(t, w, 200, m)
	})
	for _, o := range []APIKeyCreateOpts{
		{ReadOnly: new(true)}, {ZoneIDs: []int{42}}, {AllowedOperations: []string{"view"}},
		{OwnerID: new(7)}, {PermissionTemplateID: new(9)}, {ExpiresAt: new(time.Now().Add(time.Hour))},
	} {
		o.Name = "batch"
		issued, resp, err := c.APIKey.Create(t.Context(), o)
		mismatch, ok := errors.AsType[*APIKeyMismatchError](err)
		if !ok || mismatch.ID != 3 || issued != nil || resp == nil || strings.Contains(fmt.Sprint(err, resp), secret) {
			t.Errorf("unexpected create result for %+v", o)
		}
	}
	for _, o := range []APIKeyUpdateOpts{{Disabled: new(true)}, {ReadOnly: new(true)}, {Name: new("other")}, {ZoneIDs: []int{1}}} {
		key, _, err := c.APIKey.Update(t.Context(), 3, o)
		mismatch, ok := errors.AsType[*APIKeyMismatchError](err)
		if !ok || mismatch.ID != 3 || key != nil {
			t.Errorf("accepted ignored update %+v", o)
		}
	}
}

func TestAPIKeyNormalizedRestrictions(t *testing.T) {
	if (&APIKey{}).matchesRequest(map[string]any{"future_scope": true}) {
		t.Fatal("unverified restriction")
	}
	k := APIKey{Name: "batch", ZoneIDs: []int{2, 1}, AllowedOperations: []string{"update", "view"}, ExpiresAt: new(time.Unix(2000000000, 0)), PermissionTemplateID: new(7)}
	req, err := (APIKeyCreateOpts{Name: " batch ", ZoneIDs: []int{1, 2, 1}, AllowedOperations: []string{"view", "update"}, ExpiresAt: new(k.ExpiresAt.Add(500 * time.Millisecond)), PermissionTemplateID: new(7)}).request()
	if err != nil || !k.matchesRequest(req) {
		t.Fatal("equivalent scopes rejected")
	}
	for _, opts := range []APIKeyUpdateOpts{{AllZones: true}, {AllOperations: true}, {NoExpiry: true}, {NoPermissionTemplate: true}} {
		req, err := opts.request()
		if err != nil || k.matchesRequest(req) || !(&APIKey{}).matchesRequest(req) {
			t.Errorf("explicit unrestricted %+v", opts)
		}
	}
}

func TestAPIKeyAmbiguousEnvelope(t *testing.T) {
	c := newAPIKeyClient(t, func(w http.ResponseWriter, _ *http.Request) {
		m := apiKeyMetadata()
		m["secret_key"] = "unverified-credential"
		raw, _ := json.Marshal(m)
		w.WriteHeader(201)
		_, _ = fmt.Fprintf(w, `{"success":false,"success":true,"data":%s}`, raw)
	})
	issued, _, err := c.APIKey.Create(t.Context(), APIKeyCreateOpts{Name: "batch"})
	if issued != nil || err == nil || strings.Contains(err.Error(), "unverified-credential") {
		t.Fatal("ambiguous response accepted or leaked")
	}
}

func TestAPIKeyScopeUnknown(t *testing.T) {
	for _, field := range []string{"acme_only", "record_names", "restrict_zone_settings", "record_types", "future_scope"} {
		c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
			m := apiKeyMetadata()
			m[field] = "private"
			switch r.Method {
			case http.MethodPost:
				m["secret_key"] = "private"
				writeEnvelope(t, w, 201, m)
			case http.MethodGet:
				if r.URL.Path == "/api/v2/api-keys" {
					writeEnvelope(t, w, 200, []any{m})
					return
				}
				writeEnvelope(t, w, 200, m)
			default:
				writeEnvelope(t, w, 200, m)
			}
		})
		ctx := t.Context()
		issued, _, err := c.APIKey.Create(ctx, APIKeyCreateOpts{Name: "batch"})
		if issued != nil || !errors.Is(err, ErrAPIKeyScopeUnknown) || strings.Contains(err.Error(), "private") {
			t.Fatal(issued, err)
		}
		if k, _, err := c.APIKey.GetByID(ctx, 3); k != nil || !errors.Is(err, ErrAPIKeyScopeUnknown) {
			t.Fatal(k, err)
		}
		if keys, _, err := c.APIKey.List(ctx); keys != nil || !errors.Is(err, ErrAPIKeyScopeUnknown) {
			t.Fatal(keys, err)
		}
		if k, _, err := c.APIKey.Update(ctx, 3, APIKeyUpdateOpts{Name: new("batch")}); k != nil || !errors.Is(err, ErrAPIKeyScopeUnknown) {
			t.Fatal(k, err)
		}
	}
}
