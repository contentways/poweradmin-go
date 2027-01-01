// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestCapabilitiesGet(t *testing.T) {
	features := map[Feature]bool{
		FeatureZoneFilterName:  true,
		FeatureRRSets:          true,
		FeatureBulkRecords:     true,
		FeatureBulkDryRun:      true,
		FeatureDNSSECKeys:      true,
		FeatureDNSSECKeyImport: true,
		FeatureServerStatus:    true,
		"future.Feature":       true,
		"disabled":             false,
	}
	availability := map[Feature]bool{
		FeatureDNSSECKeys:      true,
		FeatureDNSSECKeyImport: false,
		FeatureServerStatus:    false,
		"future.Feature":       true,
		"disabled":             true,
		"unadvertised":         true,
	}
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/api/v2/capabilities" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		writeEnvelope(t, w, 200, map[string]any{
			"schema_version": 2,
			"features": map[string]bool{
				"zones.filter.name": true, "rrsets": true, "records.bulk": true, "records.bulk.dry_run": true,
				"dnssec.keys": true, "dnssec.keys.import": true, "server.status": true, "future.Feature": true, "disabled": false,
			},
			"availability": availability,
			"future_field": "ignored",
		})
	})
	got, resp, err := c.Capabilities.Get(t.Context())
	if err != nil || resp == nil || got == nil || got.SchemaVersion != 2 || !reflect.DeepEqual(got.Features, features) || !reflect.DeepEqual(got.Availability, availability) {
		t.Fatalf("Get: %+v %v", got, err)
	}
	for _, tc := range []struct {
		feature                     Feature
		supported, available, known bool
	}{
		{FeatureDNSSECKeys, true, true, true},
		{FeatureDNSSECKeyImport, true, false, true},
		{FeatureServerStatus, true, false, true},
		{FeatureBulkDryRun, true, false, false},
		{FeatureRRSets, true, false, false},
		{"disabled", false, false, false},
		{"unknown", false, false, false},
		{"unadvertised", false, false, false},
		{"future.Feature", true, true, true},
	} {
		available, known := got.Available(tc.feature)
		if got.Supports(tc.feature) != tc.supported || available != tc.available || known != tc.known {
			t.Errorf("%s: supported=%t available=%t known=%t", tc.feature, got.Supports(tc.feature), available, known)
		}
	}
}

func TestCapabilitiesNoCache(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(t, w, 200, map[string]any{"schema_version": 1, "features": map[string]bool{"server.status": true}, "availability": map[string]bool{"server.status": calls.Add(1) == 1}})
	})
	for _, want := range []bool{true, false} {
		got, _, err := c.Capabilities.Get(t.Context())
		available, known := got.Available(FeatureServerStatus)
		if err != nil || !known || available != want {
			t.Fatalf("expected eligibility %t: %+v %v", want, got, err)
		}
	}
}

func TestCapabilitiesEmpty(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(t, w, 200, map[string]any{"schema_version": 1, "features": map[string]bool{}, "availability": map[string]bool{}})
	})
	got, _, err := c.Capabilities.Get(t.Context())
	if err != nil || got == nil || got.Features == nil || got.Availability == nil || got.Supports(FeatureBulkRecords) {
		t.Fatalf("empty maps: %+v %v", got, err)
	}
}

func TestCapabilitiesErrors(t *testing.T) {
	for _, status := range []int{401, 403, 404, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { writeError(t, w, status, "failed") })
			got, resp, err := c.Capabilities.Get(t.Context())
			api, ok := errors.AsType[*APIError](err)
			if got != nil || resp == nil || !ok || api.StatusCode != status || IsNotFound(err) != (status == 404) {
				t.Fatalf("error: %+v %v", got, err)
			}
			if got.Supports(FeatureRRSets) {
				t.Error("nil snapshot reported support")
			}
		})
	}
}

func TestCapabilitiesInvalidResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		data   string
	}{
		{"no content", 204, ""},
		{"unexpected status", 201, `{"schema_version":1,"features":{},"availability":{}}`},
		{"null data", 200, `null`},
		{"missing version", 200, `{"features":{},"availability":{}}`},
		{"negative version", 200, `{"schema_version":-1,"features":{},"availability":{}}`},
		{"missing features", 200, `{"schema_version":1,"availability":{}}`},
		{"missing availability", 200, `{"schema_version":1,"features":{}}`},
		{"null features", 200, `{"schema_version":1,"features":null,"availability":{}}`},
		{"malformed availability", 200, `{"schema_version":1,"features":{},"availability":[]}`},
		{"empty key", 200, `{"schema_version":1,"features":{"":true},"availability":{}}`},
		{"null flag", 200, `{"schema_version":1,"features":{"rrsets":null},"availability":{}}`},
		{"numeric flag", 200, `{"schema_version":1,"features":{},"availability":{"server.status":1}}`},
		{"string flag", 200, `{"schema_version":1,"features":{"rrsets":"true"},"availability":{}}`},
		{"duplicate feature", 200, `{"schema_version":1,"features":{"rrsets":false,"rrsets":true},"availability":{}}`},
		{"duplicate availability", 200, `{"schema_version":1,"features":{},"availability":{"a":false,"\u0061":true}}`},
		{"duplicate features", 200, `{"schema_version":1,"features":{},"features":{"rrsets":true},"availability":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				if tc.data != "" {
					_, _ = fmt.Fprintf(w, `{"success":true,"data":%s}`, tc.data)
				}
			})
			got, resp, err := c.Capabilities.Get(t.Context())
			if got != nil || resp == nil || err == nil {
				t.Fatalf("invalid response: %+v %v", got, err)
			}
		})
	}
}
