// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"net/http"
	"reflect"
	"testing"
)

func TestZoneCreateWithResult(t *testing.T) {
	for _, tc := range []struct {
		name string
		data map[string]any
		want ZoneCreateResult
	}{
		{"legacy", map[string]any{"zone_id": 42}, ZoneCreateResult{ZoneID: 42}},
		{"null", map[string]any{"zone_id": 42, "dnssec": nil, "shadowed_records": nil}, ZoneCreateResult{ZoneID: 42}},
		{"unknown outcome", map[string]any{"zone_id": 42, "dnssec": "pending"}, ZoneCreateResult{ZoneID: 42, DNSSEC: new(ZoneSigningOutcome("pending"))}},
		{"signed", map[string]any{"zone_id": 42, "dnssec": "signed"}, ZoneCreateResult{ZoneID: 42, DNSSEC: new(ZoneSigningSigned)}},
		{"signing failed and records hidden", map[string]any{"zone_id": 42, "dnssec": "secure_failed", "shadowed_records": map[string]any{
			"parent_zone": "example.org", "records": []map[string]string{{"name": "www.sub.example.org", "type": "A"}, {"name": "sub.example.org", "type": "MX"}},
		}}, ZoneCreateResult{ZoneID: 42, DNSSEC: new(ZoneSigningSecureFailed), ShadowedRecords: &ShadowedRecords{ParentZone: "example.org", Records: []ShadowedRecord{{"www.sub.example.org", "A"}, {"sub.example.org", "MX"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/v2/zones" {
					t.Error(r.Method, r.URL)
				}
				var body map[string]any
				decodeBody(t, r, &body)
				if !equalJSONMaps(body, map[string]any{"name": "sub.example.org", "type": "MASTER", "enable_dnssec": true}) {
					t.Errorf("request: %v", body)
				}
				writeEnvelope(t, w, 201, tc.data)
			})
			opts := ZoneCreateOpts{Name: "sub.example.org", Type: ZoneTypeMaster, EnableDNSSEC: true}
			got, resp, err := c.Zone.CreateWithResult(t.Context(), opts)
			if err != nil || resp.StatusCode != 201 || !reflect.DeepEqual(got, &tc.want) {
				t.Fatalf("got %+v, %v, want %+v", got, err, tc.want)
			}
			id, _, err := c.Zone.Create(t.Context(), opts)
			if id != 42 || err != nil {
				t.Errorf("legacy Create: %d %v", id, err)
			}
		})
	}
}

func TestZoneCreateWithResultConflict(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { writeError(t, w, 409, "zone already exists") })
	result, resp, err := c.Zone.CreateWithResult(t.Context(), ZoneCreateOpts{Name: "example.org", Type: ZoneTypeMaster})
	if result != nil || !IsConflict(err) || resp.StatusCode != 409 {
		t.Fatalf("result=%v resp=%v err=%v", result, resp, err)
	}
}

func TestZoneCreateRequiresID(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		data   any
	}{
		{"no content", 204, nil}, {"null", 201, (*int)(nil)}, {"missing", 201, map[string]any{}}, {"zero", 201, map[string]int{"zone_id": 0}}, {"negative", 201, map[string]int{"zone_id": -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 204 {
					w.WriteHeader(tc.status)
					return
				}
				writeEnvelope(t, w, tc.status, tc.data)
			})
			opts := ZoneCreateOpts{Name: "example.org", Type: ZoneTypeMaster}
			if id, resp, err := c.Zone.Create(t.Context(), opts); id != 0 || resp == nil || err == nil {
				t.Errorf("Create: %d %v %v", id, resp, err)
			}
			if result, resp, err := c.Zone.CreateWithResult(t.Context(), opts); result != nil || resp == nil || err == nil {
				t.Errorf("CreateWithResult: %+v %v %v", result, resp, err)
			}
		})
	}
}

func TestZoneCreateIgnoresUnexpectedDiagnostics(t *testing.T) {
	for field, value := range map[string]any{"dnssec": true, "shadowed_records": []any{}} {
		t.Run(field, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeEnvelope(t, w, 201, map[string]any{"zone_id": 42, field: value})
			})
			opts := ZoneCreateOpts{Name: "example.org", Type: ZoneTypeMaster}
			if id, _, err := c.Zone.Create(t.Context(), opts); err != nil || id != 42 {
				t.Errorf("Create: %d %v", id, err)
			}
			if result, resp, err := c.Zone.CreateWithResult(t.Context(), opts); result != nil || resp == nil || err == nil {
				t.Errorf("CreateWithResult: %+v %v %v", result, resp, err)
			}
		})
	}
}
