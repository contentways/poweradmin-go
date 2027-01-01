// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"net/http"
	"strconv"
	"testing"
)

func TestRecordCommentCreate(t *testing.T) {
	const text = "München & 東京\n\"ops\""
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v2/zones/5/records" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		var body map[string]any
		decodeBody(t, r, &body)
		if !equalJSONMaps(body, map[string]any{"name": "www", "type": "A", "content": "192.0.2.1", "ttl": 300, "create_ptr": true, "comment": text}) {
			t.Errorf("request: %v", body)
		}
		writeEnvelope(t, w, 201, map[string]any{"record": map[string]any{"id": 42, "comment": text, "ptr_created": true}})
	})
	rec, _, err := c.Record.CreateWithComment(t.Context(), 5, RecordCreateOpts{Name: "www", Type: "A", Content: "192.0.2.1", TTL: 300, CreatePTR: true}, text)
	if err != nil || rec.ID != "42" || !rec.PTRCreated || rec.Comment == nil || *rec.Comment != text {
		t.Fatalf("create: %+v %v", rec, err)
	}
}

func TestRecordCommentUpdate(t *testing.T) {
	for _, tc := range []struct {
		name          string
		input, stored *string
	}{
		{"preserve", nil, new("existing")}, {"clear", new(""), nil}, {"replace", new("  team  "), new("team")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "PUT" || r.URL.Path != "/api/v2/zones/5/records/old-id" {
					t.Errorf("%s %s", r.Method, r.URL)
				}
				var body map[string]any
				decodeBody(t, r, &body)
				want := map[string]any{"disabled": false, "update_ptr": true}
				if tc.input != nil {
					want["comment"] = *tc.input
				}
				if !equalJSONMaps(body, want) {
					t.Errorf("request: %v, want %v", body, want)
				}
				writeEnvelope(t, w, 200, map[string]any{"record": map[string]any{"id": "new-id", "comment": tc.stored, "ptr_updated": true}})
			})
			rec, _, err := c.Record.UpdateWithComment(t.Context(), 5, "old-id", RecordUpdateOpts{Disabled: new(false), UpdatePTR: true}, tc.input)
			if err != nil || rec.ID != "new-id" || !rec.PTRUpdated || (rec.Comment == nil) != (tc.stored == nil) || rec.Comment != nil && *rec.Comment != *tc.stored {
				t.Fatalf("update: %+v %v", rec, err)
			}
		})
	}
}

func TestRecordCommentRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		data map[string]any
		want *string
	}{
		{"legacy", map[string]any{"id": 42}, nil},
		{"null", map[string]any{"id": 42, "comment": nil}, nil},
		{"empty", map[string]any{"id": 42, "comment": ""}, new("")},
		{"present", map[string]any{"id": 42, "comment": "team"}, new("team")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v2/zones/5/records/42" {
					t.Errorf("%s %s", r.Method, r.URL)
				}
				writeEnvelope(t, w, 200, map[string]any{"record": tc.data})
			})
			rec, _, err := c.Record.GetByIDWithComment(t.Context(), 5, "42")
			if err != nil || rec.ID != "42" || rec.CommentPresent != (tc.name != "legacy") || (rec.Comment == nil) != (tc.want == nil) || rec.Comment != nil && *rec.Comment != *tc.want {
				t.Fatalf("read: %+v %v", rec, err)
			}
		})
	}
}

func TestRecordCommentPages(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		if q.Get("comment") != "team #2" || q.Get("sort") != "name" || q.Get("per_page") != "1" || page < 1 || page > 2 {
			t.Error(r.URL)
			writeError(t, w, 400, "invalid request")
			return
		}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"records": []map[string]any{{"id": page, "comment": "Team #2 / " + strconv.Itoa(page)}}}, map[string]int{"current_page": page, "last_page": 2, "total": 2, "per_page": 1})
	})
	rows, err := c.Record.AllWithComments(t.Context(), 5, RecordListOptions{ListOptions: ListOptions{PerPage: 1, Sort: "name"}, Comment: "team #2"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("pages: %+v %v", rows, err)
	}
	for i, row := range rows {
		if row.Comment == nil || *row.Comment != "Team #2 / "+strconv.Itoa(i+1) {
			t.Errorf("page %d: %+v", i+1, row)
		}
	}
}

func TestRecordCommentBulk(t *testing.T) {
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
			{"action": "create", "name": "www", "type": "A", "content": "192.0.2.1", "comment": "owner"},
			{"action": "update", "id": "7", "comment": "", "disabled": false, "priority": 0, "ttl": 0},
			{"action": "update", "id": "8", "ttl": 600},
			{"action": "delete", "id": "9"},
		}
		if body.Comment != "change reason" || len(body.Operations) != len(want) {
			t.Errorf("payload: %v", body)
			return
		}
		for i, op := range want {
			if !equalJSONMaps(body.Operations[i], op) {
				t.Errorf("operation %d: %v", i, body.Operations[i])
			}
		}
		writeEnvelope(t, w, 200, map[string]int{"created": 1, "updated": 2, "deleted": 1})
	})
	ops := []BulkRecordOperationWithComment{
		{BulkRecordOperation: BulkRecordOperation{Action: "create", Name: "www", Type: "A", Content: "192.0.2.1"}, Comment: new("owner")},
		{BulkRecordOperation: BulkRecordOperation{Action: "update", RecordID: "7", SetTTL: true, SetDisabled: true, SetPriority: true}, Comment: new("")},
		{BulkRecordOperation: BulkRecordOperation{Action: "update", RecordID: "8", TTL: 600}},
		{BulkRecordOperation: BulkRecordOperation{Action: "delete", RecordID: "9"}},
	}
	result, _, err := c.Record.BulkWithComments(t.Context(), 5, ops, BulkRecordsOpts{Comment: "change reason"})
	if err != nil || result.Created != 1 || result.Updated != 2 || result.Deleted != 1 {
		t.Fatalf("bulk: %v %v", result, err)
	}
	ops[3].Comment = new("ignored")
	if _, resp, err := c.Record.BulkWithComments(t.Context(), 5, ops, BulkRecordsOpts{}); err == nil || resp != nil {
		t.Errorf("delete with comment: %v %v", resp, err)
	}
}

func TestRecordCommentErrors(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { writeError(t, w, 400, "invalid comment") })
	rec, resp, err := c.Record.UpdateWithComment(t.Context(), 5, "42", RecordUpdateOpts{}, new("x"))
	var api *APIError
	if rec != nil || resp == nil || !errors.As(err, &api) || api.StatusCode != 400 {
		t.Fatalf("error: %v %v %v", rec, resp, err)
	}
}
