// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestZoneTransferAccepted(t *testing.T) {
	for _, tc := range []struct {
		action string
		call   func(*ZoneClient, context.Context, int) (*Response, error)
	}{
		{"notify", (*ZoneClient).Notify},
		{"retrieve", (*ZoneClient).Retrieve},
	} {
		t.Run(tc.action, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.RequestURI() != "/api/v2/zones/42/"+tc.action {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if body, err := io.ReadAll(r.Body); err != nil || len(body) != 0 {
					t.Errorf("expected empty body, length=%d err=%v", len(body), err)
				}
				if r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("missing authorization")
				}
				writeEnvelope(t, w, http.StatusAccepted, map[string]int{"zone_id": 42})
			})
			resp, err := tc.call(&c.Zone, t.Context(), 42)
			if err != nil || resp == nil || resp.StatusCode != http.StatusAccepted || calls.Load() != 1 {
				t.Fatalf("resp=%v err=%v calls=%d", resp, err, calls.Load())
			}
		})
	}
}

func TestZoneTransferRejectsInvalidAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		data   any
	}{
		{"wrong status", 200, map[string]int{"zone_id": 42}},
		{"no content", 204, nil},
		{"no data", 202, nil},
		{"missing ID", 202, map[string]int{}},
		{"null ID", 202, map[string]any{"zone_id": nil}},
		{"string ID", 202, map[string]string{"zone_id": "42"}},
		{"different zone", 202, map[string]int{"zone_id": 17}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.status == http.StatusNoContent {
					w.WriteHeader(tc.status)
					return
				}
				writeEnvelope(t, w, tc.status, tc.data)
			})
			resp, err := c.Zone.Retrieve(t.Context(), 42)
			if resp == nil || err == nil || resp.StatusCode != tc.status {
				t.Fatalf("resp=%v err=%v", resp, err)
			}
		})
	}
}

func TestZoneTransferErrors(t *testing.T) {
	for _, status := range []int{202, 307, 308, 401, 403, 404, 409, 429, 500, 501, 502} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if status == 307 || status == 308 {
					w.Header().Set("Location", "/other")
				}
				writeError(t, w, status, "transfer rejected")
			}, WithRetry(3), WithRetryBackoff(func(int) time.Duration { return 0 }))
			resp, err := c.Zone.Notify(t.Context(), 42)
			api, ok := errors.AsType[*APIError](err)
			if !ok || api.StatusCode != status || api.Message != "transfer rejected" || resp == nil || resp.StatusCode != status || calls.Load() != 1 {
				t.Fatalf("resp=%v err=%v calls=%d", resp, err, calls.Load())
			}
		})
	}
}

func TestZoneTransferValidation(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, call := range []func(context.Context, int) (*Response, error){c.Zone.Notify, c.Zone.Retrieve} {
		for _, id := range []int{-1, 0} {
			if resp, err := call(t.Context(), id); resp != nil || err == nil {
				t.Errorf("ID=%d resp=%v err=%v", id, resp, err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if resp, err := call(ctx, 42); resp != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("resp=%v err=%v", resp, err)
		}
	}
}

func TestZoneTransferAmbiguousResponse(t *testing.T) {
	for _, body := range []string{
		`{"success":true,"error":{"message":"failed"},"data":{"zone_id":42}}`,
		`{"success":false,"success":true,"data":{"zone_id":42}}`,
		`{"Success":false,"success":true,"data":{"zone_id":42}}`,
		`{"success":true,"data":{"zone_id":99,"zone_id":42}}`,
		`{"success":true,"data":{"ZONE_ID":99,"zone_id":42}}`,
		`{"success":true,"data":null,"data":{"zone_id":42}}`,
	} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(202); _, _ = io.WriteString(w, body) })
		for _, transfer := range []func(context.Context, int) (*Response, error){c.Zone.Notify, c.Zone.Retrieve} {
			if resp, err := transfer(t.Context(), 42); err == nil || resp == nil {
				t.Errorf("accepted %s", body)
			}
		}
	}
}
