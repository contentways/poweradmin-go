// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"testing"
)

func TestAuditList(t *testing.T) {
	const user = "a+b & Zürich"
	const recordID = "rrset/opaque+id=="
	const timestamp = "2026-03-19 17:00:00"
	row := map[string]any{
		"id": 123, "timestamp": timestamp, "action": "record_edit", "username": user,
		"user_id": 7, "source": "api", "api_key_id": 4, "login_method": "local",
		"client_ip": "2001:db8::1", "zone_id": 9, "record_id": recordID, "changeset_id": 88,
		"change_reason": "ticket", "before_state": json.RawMessage(`{"serial":9007199254740993}`),
		"after_state": json.RawMessage(`{"extra":{"tags":["a","b"]}}`),
	}
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v2/audit/changes" || r.URL.RawQuery != "action=record_edit&api_key_id=4&page=2&per_page=1&source=api&user=a%2Bb+%26+Z%C3%BCrich&zone_id=9" {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": []any{row}}, map[string]int{"current_page": 2, "last_page": 3, "per_page": 1, "total": 3})
	})
	opts := AuditListOptions{ListOptions: ListOptions{Page: 2, PerPage: 1}, Source: AuditSourceAPI, Action: AuditActionRecordEdit, User: user, ZoneID: 9, APIKeyID: 4}
	got, resp, err := c.Audit.List(t.Context(), opts)
	if err != nil || len(got) != 1 || resp.Meta.Pagination.Page != 2 {
		t.Fatalf("list: %+v %v", got, err)
	}
	want := AuditChange{
		ID: 123, Timestamp: timestamp, Action: AuditActionRecordEdit, Username: user, UserID: new(7),
		Source: new(AuditSourceAPI), APIKeyID: new(4), LoginMethod: new("local"),
		ClientIP: new("2001:db8::1"), ZoneID: new(9), RecordID: new(recordID), ChangesetID: new(88),
		ChangeReason: new("ticket"), BeforeState: json.RawMessage(`{"serial":9007199254740993}`),
		AfterState: json.RawMessage(`{"extra":{"tags":["a","b"]}}`),
	}
	if !reflect.DeepEqual(*got[0], want) {
		t.Errorf("change: %+v", got[0])
	}
}

func TestAuditAll(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, err := strconv.Atoi(q.Get("page"))
		if err != nil || page < 1 || page > 2 || q.Get("per_page") != "1" || q.Get("source") != "unknown" {
			t.Errorf("query: %s", r.URL)
		}
		row := AuditChange{ID: 3 - page, Timestamp: "2026-01-02", Action: AuditActionZoneDelete, Username: "former"}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": []any{row}}, map[string]int{"current_page": page, "last_page": 2, "per_page": 1, "total": 2})
	})
	opts := AuditListOptions{ListOptions: ListOptions{Page: 8, PerPage: 1}, Source: AuditSourceUnknown}
	rows, err := c.Audit.All(t.Context(), opts)
	if err != nil || len(rows) != 2 || rows[0].ID != 2 || rows[1].ID != 1 || opts.Page != 8 {
		t.Fatalf("all: %+v %v", rows, err)
	}
	change := rows[0]
	if change.Source != nil || change.APIKeyID != nil || change.ZoneID != nil || change.BeforeState != nil || change.AfterState != nil {
		t.Errorf("historical row: %+v", change)
	}
}

func TestAuditInvalidFilters(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, opts := range []AuditListOptions{
		{ListOptions: ListOptions{Page: -1}}, {ListOptions: ListOptions{PerPage: -1}}, {ListOptions: ListOptions{PerPage: 101}},
		{ListOptions: ListOptions{Query: "text"}}, {ListOptions: ListOptions{Sort: "action"}},
		{APIKeyID: -1}, {ZoneID: -1}, {Source: "other"}, {Action: "other"},
	} {
		if rows, resp, err := c.Audit.List(t.Context(), opts); err == nil || rows != nil || resp != nil {
			t.Errorf("list accepted %+v", opts)
		}
		if rows, err := c.Audit.All(t.Context(), opts); err == nil || rows != nil {
			t.Errorf("all accepted %+v", opts)
		}
	}
}

func TestAuditFilterMismatch(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		row := AuditChange{ID: 1, Timestamp: "2026-01-02", Action: "future_action", Username: "alice", Source: new(AuditSource("future_source"))}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": []any{row}}, map[string]int{"current_page": 1, "per_page": 50, "total": 1, "last_page": 1})
	})
	for _, opts := range []AuditListOptions{
		{APIKeyID: 1}, {ZoneID: 9}, {User: "bob"}, {Source: AuditSourceWeb}, {Source: AuditSourceUnknown}, {Action: AuditActionRecordCreate},
	} {
		if rows, resp, err := c.Audit.List(t.Context(), opts); !errors.Is(err, ErrFilterMismatch) || rows != nil || resp == nil {
			t.Errorf("filter %+v: %v", opts, err)
		}
	}
	rows, _, err := c.Audit.List(t.Context(), AuditListOptions{})
	if err != nil || len(rows) != 1 || rows[0].Source == nil || *rows[0].Source != "future_source" || rows[0].Action != "future_action" {
		t.Fatalf("future values: %+v %v", rows, err)
	}
}

func TestAuditServerErrors(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 500} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				t.Errorf("unexpected query %s", r.URL)
			}
			writeError(t, w, status, "failed")
		})
		rows, resp, err := c.Audit.List(t.Context(), AuditListOptions{})
		api, ok := errors.AsType[*APIError](err)
		if !ok || api.StatusCode != status || rows != nil || resp == nil {
			t.Fatalf("failure: %+v %v", rows, err)
		}
	}
}

func TestAuditResponseShape(t *testing.T) {
	page := map[string]int{"current_page": 1, "per_page": 50, "total": 0, "last_page": 1}
	one := map[string]int{"current_page": 1, "per_page": 50, "total": 1, "last_page": 1}
	for _, tc := range []struct {
		name    string
		changes []any
		page    map[string]int
		valid   bool
	}{
		{"empty", []any{}, page, true},
		{"missing pagination", []any{}, nil, false},
		{"null changes", nil, page, false},
		{"invalid pagination", []any{}, map[string]int{}, false},
		{"wrong page", []any{}, map[string]int{"current_page": 2, "last_page": 1, "per_page": 50, "total": 0}, false},
		{"missing row", []any{}, one, false},
		{"null item", []any{nil}, one, false},
		{"incomplete", []any{map[string]int{"id": 1}}, one, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": tc.changes}, tc.page)
			})
			rows, resp, err := c.Audit.List(t.Context(), AuditListOptions{})
			if (err == nil) != tc.valid || resp == nil || (rows != nil) != tc.valid {
				t.Errorf("response: %+v %v", rows, err)
			}
		})
	}
}

func TestAuditPastEnd(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": []any{}}, map[string]int{"current_page": 2, "last_page": 1, "per_page": 50, "total": 0})
	})
	rows, resp, err := c.Audit.List(t.Context(), AuditListOptions{ListOptions: ListOptions{Page: 2}})
	if err != nil || len(rows) != 0 || resp.Meta.Pagination.Page != 2 {
		t.Fatalf("past end: %+v %v", rows, err)
	}
}

func TestAuditAllChangedTotal(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		row := AuditChange{ID: page, Timestamp: "2026-01-02", Action: AuditActionZoneCreate, Username: "admin"}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": []any{row}}, map[string]int{"current_page": page, "last_page": page + 1, "per_page": 1, "total": page + 1})
	})
	if rows, err := c.Audit.All(t.Context(), AuditListOptions{ListOptions: ListOptions{PerPage: 1}}); err == nil || rows != nil {
		t.Fatalf("changed total: %+v %v", rows, err)
	}
}

func TestAuditRequiredFields(t *testing.T) {
	row := AuditChange{ID: 1, Timestamp: "2026-01-02", Action: AuditActionZoneCreate, Username: "admin"}
	raw, _ := json.Marshal(row)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for name, value := range fields {
		delete(fields, name)
		incomplete, _ := json.Marshal(fields)
		if _, err := decodeAuditChange(incomplete); err == nil {
			t.Errorf("accepted missing %s", name)
		}
		fields[name] = value
	}
	for _, name := range []string{"before_state", "after_state", "username"} {
		fields[name] = json.RawMessage("false")
		bad, _ := json.Marshal(fields)
		if _, err := decodeAuditChange(bad); err == nil {
			t.Errorf("accepted boolean %s", name)
		}
		fields[name] = json.RawMessage("null")
	}
	fields["username"] = json.RawMessage("null")
	bad, _ := json.Marshal(fields)
	if _, err := decodeAuditChange(bad); err == nil {
		t.Error("accepted null username")
	}
}

func TestAuditRejectsDuplicateIDs(t *testing.T) {
	for _, size := range []int{1, 2} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			rows := make([]AuditChange, size)
			for i := range rows {
				rows[i] = AuditChange{ID: 7, Timestamp: "2026-01-02", Action: AuditActionZoneCreate, Username: "admin"}
			}
			writeEnvelopeWithPagination(t, w, 200, map[string]any{"changes": rows}, map[string]int{"current_page": page, "per_page": size, "total": 2, "last_page": 2 / size})
		})
		rows, err := c.Audit.All(t.Context(), AuditListOptions{ListOptions: ListOptions{PerPage: size}})
		if err == nil || rows != nil {
			t.Errorf("accepted duplicate IDs with page size %d", size)
		}
	}
}

func TestAuditInvalidEnvelope(t *testing.T) {
	for _, part := range []string{"", `,"total":null`, `,"total":2,"total":0`, `,"total":0},"error":{"message":"failed"`} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"success":true,"data":{"changes":[]},"pagination":{"current_page":1,"last_page":1,"per_page":50` + part + `}}`))
		})
		if rows, _, err := c.Audit.List(t.Context(), AuditListOptions{}); err == nil || rows != nil {
			t.Errorf("accepted %q", part)
		}
	}
}
