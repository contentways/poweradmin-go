// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
)

func TestRecordBulkWithResult(t *testing.T) {
	warnings := []string{"Operation 0 (create): PTR unavailable", "Operation 3 (update): validation warning"}
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v2/zones/5/records/bulk" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		var body struct {
			Comment    string
			Operations []map[string]any
		}
		decodeBody(t, r, &body)
		want := []map[string]any{
			{"action": "create", "name": "www", "type": "A", "content": "192.0.2.1", "comment": "owner", "create_ptr": true},
			{"action": "create", "name": "www", "type": "AAAA", "content": "2001:db8::1", "create_ptr": true},
			{"action": "create", "name": "skip", "type": "A", "content": "192.0.2.2"},
			{"action": "update", "id": "7", "comment": "", "ttl": 0, "priority": 0, "disabled": false},
			{"action": "delete", "id": "8"},
		}
		if body.Comment != "ticket" || len(body.Operations) != len(want) {
			t.Errorf("body: %v", body)
			return
		}
		for i, op := range want {
			if !equalJSONMaps(body.Operations[i], op) {
				t.Errorf("operation %d: %v", i, body.Operations[i])
			}
		}
		writeEnvelope(t, w, 200, map[string]any{"total_operations": 5, "created": 3, "updated": 1, "deleted": 1, "failed": 0, "warnings": warnings})
	})
	ops := []BulkRecordOperationWithOptions{
		{BulkRecordOperation: BulkRecordOperation{Action: "create", Name: "www", Type: "A", Content: "192.0.2.1"}, Comment: new("owner"), CreatePTR: true},
		{BulkRecordOperation: BulkRecordOperation{Action: "create", Name: "www", Type: "AAAA", Content: "2001:db8::1"}, CreatePTR: true},
		{BulkRecordOperation: BulkRecordOperation{Action: "create", Name: "skip", Type: "A", Content: "192.0.2.2"}},
		{BulkRecordOperation: BulkRecordOperation{Action: "update", RecordID: "7", SetTTL: true, SetDisabled: true, SetPriority: true}, Comment: new("")},
		{BulkRecordOperation: BulkRecordOperation{Action: "delete", RecordID: "8"}},
	}
	got, resp, err := c.Record.BulkWithResult(t.Context(), 5, ops, BulkRecordsOpts{Comment: "ticket"})
	if err != nil || resp == nil || got == nil || got.TotalOperations != 5 || got.Created != 3 || got.Updated != 1 || got.Deleted != 1 || got.Failed != 0 || !slices.Equal(got.Warnings, warnings) {
		t.Fatalf("bulk: %+v %v", got, err)
	}
}

func TestRecordBulkInvalidOptions(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid batch sent") })
	for _, op := range []BulkRecordOperationWithOptions{
		{BulkRecordOperation: BulkRecordOperation{Action: "invalid"}},
		{BulkRecordOperation: BulkRecordOperation{Action: "create", Type: "TXT"}, CreatePTR: true},
		{BulkRecordOperation: BulkRecordOperation{Action: "update", Type: "A"}, CreatePTR: true},
		{BulkRecordOperation: BulkRecordOperation{Action: "delete", Type: "AAAA"}, CreatePTR: true},
		{BulkRecordOperation: BulkRecordOperation{Action: "delete"}, Comment: new("")},
	} {
		ops := []BulkRecordOperationWithOptions{{BulkRecordOperation: BulkRecordOperation{Action: "delete", RecordID: "1"}}, op}
		if got, resp, err := c.Record.BulkWithResult(t.Context(), 5, ops, BulkRecordsOpts{}); err == nil || got != nil || resp != nil {
			t.Errorf("%+v: %v %v", op, got, err)
		}
	}
}

func TestRecordBulkDiagnostics(t *testing.T) {
	ops := []BulkRecordOperationWithOptions{{BulkRecordOperation: BulkRecordOperation{Action: "update", RecordID: "7", TTL: 600}}}
	for _, tc := range []struct {
		name string
		data map[string]any
		want []string
	}{
		{"legacy", map[string]any{"updated": 1}, nil},
		{"null", map[string]any{"updated": 1, "warnings": nil}, nil},
		{"empty", map[string]any{"updated": 1, "warnings": []string{}}, []string{}},
		{"without PTR", map[string]any{"updated": 1, "warnings": []string{"note"}}, []string{"note"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				tc.data["total_operations"] = 1
				tc.data["created"] = 0
				tc.data["deleted"] = 0
				tc.data["failed"] = 0
				writeEnvelope(t, w, 200, tc.data)
			})
			got, _, err := c.Record.BulkWithResult(t.Context(), 5, ops, BulkRecordsOpts{})
			if err != nil || got == nil || got.Updated != 1 || (got.Warnings == nil) != (tc.want == nil) || !slices.Equal(got.Warnings, tc.want) {
				t.Fatalf("result: %+v %v", got, err)
			}
		})
	}
}

func TestRecordBulkInvalidResponse(t *testing.T) {
	ops := []BulkRecordOperationWithOptions{{BulkRecordOperation: BulkRecordOperation{Action: "create", Type: "A", Name: "www", Content: "192.0.2.1"}, CreatePTR: true}}
	for _, tc := range []struct {
		name, field string
		value       any
	}{
		{"no content", "204", nil},
		{"null data", "data", nil},
		{"empty", "data", map[string]any{}},
		{"missing total", "total_operations", nil},
		{"wrong total", "total_operations", 2},
		{"missing counter", "deleted", nil},
		{"negative", "updated", -1},
		{"null counter", "failed", json.RawMessage("null")},
		{"incomplete", "created", 0},
		{"excess", "updated", 1},
		{"wrong action", "data", map[string]int{"total_operations": 1, "created": 0, "updated": 1, "deleted": 0, "failed": 0}},
		{"failed", "data", map[string]int{"total_operations": 1, "created": 0, "updated": 0, "deleted": 0, "failed": 1}},
		{"errors", "errors", []string{"invalid"}},
		{"object warning", "warnings", []any{map[string]int{"index": 1}}},
		{"null warning", "warnings", []any{nil}},
		{"empty warning", "warnings", []string{""}},
		{"null error", "errors", []any{nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch tc.field {
				case "204":
					w.WriteHeader(http.StatusNoContent)
				case "data":
					writeEnvelope(t, w, 200, tc.value)
				default:
					data := map[string]any{"total_operations": 1, "created": 1, "updated": 0, "deleted": 0, "failed": 0}
					if tc.value == nil {
						delete(data, tc.field)
					} else {
						data[tc.field] = tc.value
					}
					writeEnvelope(t, w, 200, data)
				}
			})
			got, resp, err := c.Record.BulkWithResult(t.Context(), 5, ops, BulkRecordsOpts{})
			if got != nil || resp == nil || err == nil {
				t.Fatalf("invalid response: %+v %v", got, err)
			}
		})
	}
}

func TestRecordBulkFailure(t *testing.T) {
	for _, tc := range []struct {
		name            string
		status, created int
		warnings        []string
	}{
		{"SQL rollback", 400, 0, []string{}},
		{"API partial write", 500, 1, []string{"Operation 0 (create): PTR unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				writeErrorWithData(t, w, tc.status, "batch failed", map[string]any{
					"total_operations": 3, "created": tc.created, "updated": 0, "deleted": 0, "failed": 1,
					"errors": []string{"invalid TTL"}, "warnings": tc.warnings,
				})
			}, WithRetry(3))
			ops := []BulkRecordOperationWithOptions{
				{BulkRecordOperation: BulkRecordOperation{Action: "create", Type: "A", Name: "www", Content: "192.0.2.1"}, CreatePTR: true},
				{BulkRecordOperation: BulkRecordOperation{Action: "update", RecordID: "7", TTL: -1}},
				{BulkRecordOperation: BulkRecordOperation{Action: "delete", RecordID: "8"}},
			}
			got, resp, err := c.Record.BulkWithResult(t.Context(), 5, ops, BulkRecordsOpts{})
			var api *APIError
			if got != nil || resp == nil || !errors.As(err, &api) || api.StatusCode != tc.status || calls.Load() != 1 {
				t.Fatalf("failure: %+v %v calls=%d", got, err, calls.Load())
			}
			details, err := api.BulkReport()
			if err != nil || details == nil || details.TotalOperations != 3 || details.Created != tc.created || details.Failed != 1 || !slices.Equal(details.Errors, []string{"invalid TTL"}) || !slices.Equal(details.Warnings, tc.warnings) {
				t.Fatalf("details: %+v %v", details, err)
			}
			var raw BulkRecordsReport
			if err := json.Unmarshal(api.Data(), &raw); err != nil || raw.TotalOperations != 3 {
				t.Fatalf("raw: %+v %v", raw, err)
			}
		})
	}
}

func TestAPIErrorBulkReport(t *testing.T) {
	if report, err := (&APIError{}).BulkReport(); report != nil || err != nil {
		t.Fatalf("absent: %+v %v", report, err)
	}
	for _, data := range []string{`{"total_operations":"bad"}`, `{"total_operations":1,"failed":1}`} {
		if report, err := (&APIError{data: data}).BulkReport(); report != nil || err == nil {
			t.Fatalf("invalid: %+v %v", report, err)
		}
	}
}

func TestRecordBulkLegacyIgnoresNewFields(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(t, w, 200, map[string]any{"created": 1, "warnings": 42, "total_operations": "unknown"})
	})
	ops := []BulkRecordOperation{{Action: "create", Name: "www", Type: "A", Content: "192.0.2.1"}}
	check := func(got *BulkRecordsResult, resp *Response, err error) {
		t.Helper()
		if err != nil || resp == nil || got == nil || got.Created != 1 {
			t.Fatalf("legacy: %+v %v", got, err)
		}
	}
	check(c.Record.Bulk(t.Context(), 5, ops))
	check(c.Record.BulkWithOpts(t.Context(), 5, ops, BulkRecordsOpts{Comment: "change"}))
	check(c.Record.BulkWithComments(t.Context(), 5, []BulkRecordOperationWithComment{{BulkRecordOperation: ops[0], Comment: new("note")}}, BulkRecordsOpts{}))
}
