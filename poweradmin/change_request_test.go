// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func changeRow(id int, status ChangeStatus) map[string]any {
	return map[string]any{
		"id": id, "zone_id": 5, "zone_name": "example.org", "kind": "records", "status": status,
		"requester": map[string]any{"id": 7, "username": "ops"}, "request_comment": "reason", "base_serial": "2026122801",
		"actions":      []any{map[string]any{"op": "add", "after": map[string]any{"name": "www", "content": "192.0.2.1", "type": "A", "disabled": 0}}},
		"zone_comment": nil, "reviewer": nil, "review_comment": nil, "created_at": "2026-12-28 15:10:00", "reviewed_at": nil, "applied_at": nil, "error": nil,
	}
}

func addChange() ChangeRequestAction {
	return ChangeRequestAction{Op: ChangeOpAdd, Record: &ChangeRequestRecord{Name: new("www"), Type: new("A"), Content: new("192.0.2.1")}}
}

func TestChangeRequestCreate(t *testing.T) {
	opts := ChangeRequestCreateOpts{Comment: "reason", Actions: []ChangeRequestAction{
		addChange(),
		{Op: ChangeOpEdit, RecordID: "rr/a+b=", Record: &ChangeRequestRecord{Comment: new(""), TTL: new(0), Priority: new(0), Disabled: new(false)}},
		{Op: ChangeOpDelete, RecordID: "4"},
		{Op: ChangeOpEdit, RecordID: "8", Record: &ChangeRequestRecord{Content: new("example.org.")}},
	}}
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v2/zones/5/change-requests" {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		var body struct {
			Comment string
			Actions []struct {
				Op, RecordID string
				Record       map[string]any
			}
		}
		var raw map[string]json.RawMessage
		decodeBody(t, r, &raw)
		if string(raw["comment"]) != `"reason"` || json.Unmarshal(raw["actions"], &body.Actions) != nil || len(body.Actions) != 4 {
			t.Errorf("invalid body: %s", raw)
			return
		}
		if !equalJSONMaps(body.Actions[0].Record, map[string]any{"name": "www", "type": "A", "content": "192.0.2.1"}) ||
			!equalJSONMaps(body.Actions[1].Record, map[string]any{"comment": "", "ttl": 0, "priority": 0, "disabled": false}) ||
			body.Actions[2].Record != nil || !equalJSONMaps(body.Actions[3].Record, map[string]any{"content": "example.org."}) {
			t.Errorf("records: %+v", body.Actions)
		}
		var actions []ChangeRequestAction
		if json.Unmarshal(raw["actions"], &actions) != nil || len(actions) != 4 || actions[1].RecordID != "rr/a+b=" || actions[2].Op != ChangeOpDelete || actions[2].RecordID != "4" {
			t.Errorf("actions: %s", raw["actions"])
		}
		first, second, edits := changeRow(1, ChangeStatusPending), changeRow(2, ChangeStatusPending), changeRow(3, ChangeStatusPending)
		second["actions"] = []any{map[string]any{"op": "delete", "record_id": "4", "before": map[string]any{"id": "4"}}}
		edits["actions"] = []any{
			map[string]any{"op": "edit", "record_id": "rr/a+b=", "before": map[string]any{"disabled": true}, "after": map[string]any{"disabled": 0, "ttl": 0, "prio": 0, "comment": ""}},
			map[string]any{"op": "edit", "record_id": "8", "before": map[string]any{"ttl": 3}, "after": map[string]any{"ttl": 5, "type": "CNAME", "content": "example.org"}},
		}
		writeEnvelope(t, w, 201, map[string]any{"change_request": first, "change_requests": []any{first, second, edits}})
	})
	requests, resp, err := c.ChangeRequest.Create(t.Context(), 5, opts)
	if err != nil || resp == nil || len(requests) != 3 || requests[0].ID != 1 || requests[1].Actions[0].Op != ChangeOpDelete || len(requests[2].Actions) != 2 {
		t.Fatalf("file: %+v %v", requests, err)
	}
	edit := requests[2].Actions[0]
	if edit.RecordID != "rr/a+b=" || string(edit.Before) != `{"disabled":true}` || string(edit.After) != `{"comment":"","disabled":0,"prio":0,"ttl":0}` {
		t.Errorf("edit snapshot: %+v", edit)
	}
}

func TestChangeRequestList(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v2/change-requests" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if r.URL.RawQuery == "" {
			writeEnvelope(t, w, 200, map[string]any{"change_requests": []any{changeRow(5, ChangeStatusPending)}})
			return
		}
		n, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || r.URL.RawQuery != fmt.Sprintf("page=%d&per_page=1&status=all&zone_id=5", n) {
			t.Errorf("query: %s", r.URL)
		}
		rows := []any{}
		if n <= 2 {
			rows = append(rows, changeRow(4-n, ChangeStatusRejected))
		}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"change_requests": rows}, map[string]int{"current_page": n, "last_page": 2, "per_page": 1, "total": 2})
	})
	rows, resp, err := c.ChangeRequest.List(t.Context(), ChangeRequestListOptions{})
	if err != nil || len(rows) != 1 || resp.Meta.Pagination != nil || rows[0].Status != ChangeStatusPending {
		t.Fatalf("default: %+v %v", rows, err)
	}
	opts := ChangeRequestListOptions{ListOptions: ListOptions{Page: 3, PerPage: 1}, Status: ChangeStatusAll, ZoneID: 5}
	rows, _, err = c.ChangeRequest.List(t.Context(), opts)
	if err != nil || len(rows) != 0 {
		t.Errorf("past end: %+v %v", rows, err)
	}
	rows, err = c.ChangeRequest.All(t.Context(), opts)
	if err != nil || len(rows) != 2 || rows[0].ID != 3 || rows[1].ID != 2 || opts.Page != 3 {
		t.Fatalf("all: %+v %v", rows, err)
	}
}

func TestChangeRequestListBadResponse(t *testing.T) {
	for _, tc := range []struct {
		name      string
		opts      ChangeRequestListOptions
		duplicate bool
		want      error
	}{
		{"default pending", ChangeRequestListOptions{}, false, ErrFilterMismatch},
		{"explicit status", ChangeRequestListOptions{Status: ChangeStatusFailed}, false, ErrFilterMismatch},
		{"zone", ChangeRequestListOptions{Status: ChangeStatusAll, ZoneID: 6}, false, ErrFilterMismatch},
		{"duplicate", ChangeRequestListOptions{Status: ChangeStatusAll}, true, errChangeRequest},
		{"missing page", ChangeRequestListOptions{ListOptions: ListOptions{PerPage: 1}}, false, errChangeRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				rows := []any{changeRow(8, ChangeStatusApproved)}
				if tc.duplicate {
					rows = append(rows, rows[0])
				}
				writeEnvelope(t, w, 200, map[string]any{"change_requests": rows})
			})
			if rows, resp, err := c.ChangeRequest.List(t.Context(), tc.opts); rows != nil || resp == nil || !errors.Is(err, tc.want) {
				t.Errorf("rows=%+v err=%v", rows, err)
			}
		})
	}
	opts := ChangeRequestListOptions{}
	page := &Pagination{Page: 1, PerPage: 10000, Total: 10001, LastPage: 2}
	if !opts.validPage(page, 10000) || opts.validPage(page, 9999) || opts.validPage(&Pagination{}, 0) {
		t.Error("wrong handling of server page cap")
	}
}

func TestChangeRequestDetails(t *testing.T) {
	for _, deletion := range []bool{false, true} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/api/v2/change-requests/12" {
				t.Errorf("lookup: %s %s", r.Method, r.URL)
			}
			req := changeRow(12, ChangeStatusPending)
			data := map[string]any{"change_request": req, "stale_actions": []int{0}, "base_serial_mismatch": true, "snapshot": nil}
			if deletion {
				req["kind"] = "zone_delete"
				req["actions"] = []any{map[string]string{"op": "zone_delete"}}
				req["status"] = "approved"
				data["snapshot"] = "example.org. IN NS ns.example.org."
				data["stale_actions"] = []int{}
				data["base_serial_mismatch"] = false
			}
			writeEnvelope(t, w, 200, data)
		})
		got, _, err := c.ChangeRequest.GetByID(t.Context(), 12)
		if err != nil || got.ID != 12 || got.Requester.ID == nil || *got.Requester.ID != 7 || got.BaseSerial == nil || *got.BaseSerial != "2026122801" || got.Reviewer != nil {
			t.Fatalf("lookup: %+v %v", got, err)
		}
		if deletion {
			if got.Snapshot == nil || *got.Snapshot != "example.org. IN NS ns.example.org." || len(got.StaleActions) != 0 || got.BaseSerialMismatch {
				t.Errorf("deletion: %+v", got)
			}
		} else if got.Snapshot != nil || len(got.StaleActions) != 1 || got.StaleActions[0] != 0 || !got.BaseSerialMismatch {
			t.Errorf("stale: %+v", got)
		}
	}
}

func TestChangeRequestDecisions(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       ChangeStatus
	}{
		{"POST", "/approve", ChangeStatusApproved}, {"POST", "/reject", ChangeStatusRejected}, {"DELETE", "", ChangeStatusCancelled},
	} {
		t.Run(string(tc.status), func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != "/api/v2/change-requests/6"+tc.path {
					t.Errorf("decision: %s %s", r.Method, r.URL)
				}
				req := changeRow(6, tc.status)
				req["reviewed_at"] = "2026-12-28 15:11:00"
				if tc.status == ChangeStatusApproved {
					req["applied_at"] = "2026-12-28 15:11:01"
				}
				if tc.method == "POST" {
					var body map[string]any
					decodeBody(t, r, &body)
					if !equalJSONMaps(body, map[string]any{"comment": "review"}) {
						t.Errorf("comment: %+v", body)
					}
					req["reviewer"] = map[string]any{"id": 8, "username": "reviewer"}
					req["review_comment"] = "review"
				} else if r.ContentLength != 0 {
					t.Errorf("cancel body: %d bytes", r.ContentLength)
				}
				writeEnvelope(t, w, 200, map[string]any{"change_request": req})
			})
			var got *ChangeRequest
			var err error
			switch tc.status {
			case ChangeStatusApproved:
				got, _, err = c.ChangeRequest.Approve(t.Context(), 6, "review")
			case ChangeStatusRejected:
				got, _, err = c.ChangeRequest.Reject(t.Context(), 6, "review")
			case ChangeStatusCancelled:
				got, _, err = c.ChangeRequest.Cancel(t.Context(), 6)
			}
			if err != nil || got == nil || got.Status != tc.status {
				t.Fatalf("result: %+v %v", got, err)
			}
			if tc.method == "POST" && (got.Reviewer == nil || got.Reviewer.Username != "reviewer" || got.ReviewComment == nil || *got.ReviewComment != "review") {
				t.Errorf("review: %+v", got)
			}
		})
	}
}

func TestChangeRequestDiagnostics(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/approve") {
			failed := changeRow(12, ChangeStatusFailed)
			failed["error"] = "write refused"
			writeErrorWithData(t, w, 422, "operation failed", map[string]any{"change_request": failed})
			return
		}
		writeErrorWithData(t, w, 409, "duplicate", map[string]any{"change_requests": []any{changeRow(12, ChangeStatusPending)}, "errors": []string{"duplicate"}})
	})
	requests, resp, err := c.ChangeRequest.Create(t.Context(), 5, ChangeRequestCreateOpts{Actions: []ChangeRequestAction{addChange(), addChange()}})
	api, ok := errors.AsType[*APIError](err)
	if requests != nil || resp == nil || !ok || api.StatusCode != 409 {
		t.Fatalf("file: %+v %v", requests, err)
	}
	d, err := api.ChangeRequestDetails()
	if err != nil || d.ChangeRequest != nil || len(d.ChangeRequests) != 1 || d.ChangeRequests[0].ID != 12 || len(d.Errors) != 1 || d.Errors[0] != "duplicate" {
		t.Fatalf("partial filing: %+v %v", d, err)
	}
	got, _, err := c.ChangeRequest.Approve(t.Context(), 12, "")
	api, ok = errors.AsType[*APIError](err)
	if got != nil || !ok || api.StatusCode != 422 {
		t.Fatalf("approve: %+v %v", got, err)
	}
	d, err = api.ChangeRequestDetails()
	if err != nil || d.ChangeRequest == nil || d.ChangeRequest.Status != ChangeStatusFailed || d.ChangeRequest.Error == nil || *d.ChangeRequest.Error != "write refused" {
		t.Fatalf("failed approval: %+v %v", d, err)
	}
	if d, err := (&APIError{}).ChangeRequestDetails(); d != nil || err != nil {
		t.Errorf("no data: %+v %v", d, err)
	}
	for _, raw := range []string{`{}`, `[]`, `{"change_request":null}`, `{"change_requests":[],"errors":[null]}`, `{"change_requests":[null],"errors":[]}`} {
		if d, err := (&APIError{data: raw}).ChangeRequestDetails(); d != nil || err == nil {
			t.Errorf("bad data: %s", raw)
		}
	}
}

func TestChangeRequestValidation(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	zoneDelete := ChangeRequestAction{Op: ChangeOpZoneDelete}
	for _, actions := range [][]ChangeRequestAction{
		nil, {{Op: "bad"}}, {zoneDelete, addChange()}, {{Op: ChangeOpZoneDelete, RecordID: "1"}},
		{{Op: ChangeOpDelete}}, {{Op: ChangeOpDelete, RecordID: "4", Record: &ChangeRequestRecord{}}},
		{{Op: ChangeOpEdit, RecordID: "2"}}, {{Op: ChangeOpEdit, RecordID: "3", Record: &ChangeRequestRecord{}}},
		{{Op: ChangeOpAdd}}, {{Op: ChangeOpAdd, Record: addChange().Record, RecordID: "3"}},
		{{Op: ChangeOpAdd, Record: &ChangeRequestRecord{Name: new("host")}}},
		{{Op: ChangeOpEdit, RecordID: "1", Record: &ChangeRequestRecord{TTL: new(-1)}}},
		{{Op: ChangeOpEdit, RecordID: "2", Record: &ChangeRequestRecord{Type: new(" ")}}},
		{{Op: ChangeOpEdit, RecordID: "3", Record: &ChangeRequestRecord{Comment: new("\xff")}}},
	} {
		if got, resp, err := c.ChangeRequest.Create(t.Context(), 1, ChangeRequestCreateOpts{Actions: actions}); err == nil || got != nil || resp != nil {
			t.Errorf("accepted: %+v", actions)
		}
	}
	for _, o := range []ChangeRequestListOptions{
		{ZoneID: -1}, {Status: "invalid"}, {ListOptions: ListOptions{PerPage: 10001}}, {ListOptions: ListOptions{Page: 2}},
		{ListOptions: ListOptions{Sort: "id"}}, {ListOptions: ListOptions{Query: "find"}},
	} {
		if _, _, err := c.ChangeRequest.List(t.Context(), o); err == nil {
			t.Errorf("accepted: %+v", o)
		}
	}
	if _, err := c.ChangeRequest.All(t.Context(), ChangeRequestListOptions{ListOptions: ListOptions{PerPage: -1}}); err == nil {
		t.Error("negative page size")
	}
	if _, _, err := c.ChangeRequest.Create(t.Context(), 0, ChangeRequestCreateOpts{Actions: []ChangeRequestAction{zoneDelete}}); err == nil {
		t.Error("bad zone")
	}
	if _, _, err := c.ChangeRequest.GetByID(t.Context(), 0); err == nil {
		t.Error("bad lookup ID")
	}
	if _, _, err := c.ChangeRequest.Cancel(t.Context(), 0); err == nil {
		t.Error("bad cancel ID")
	}
	if _, _, err := c.ChangeRequest.Approve(t.Context(), 2, "\xff"); err == nil {
		t.Error("invalid comment")
	}
}

func TestChangeRequestNoReplay(t *testing.T) {
	for _, status := range []int{307, 308, 429, 500} {
		var calls atomic.Int32
		c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if status < 400 {
				http.Redirect(w, r, "/other", status)
				return
			}
			writeError(t, w, status, "failed")
		}, WithRetry(3), WithRetryBackoff(func(int) time.Duration { return 0 }))
		check := func(resp *Response, err error) {
			t.Helper()
			if err == nil || resp == nil || resp.StatusCode != status || calls.Swap(0) != 1 {
				t.Fatalf("status %d err=%v", status, err)
			}
		}
		_, resp, err := c.ChangeRequest.Create(t.Context(), 5, ChangeRequestCreateOpts{Actions: []ChangeRequestAction{{Op: ChangeOpZoneDelete}}})
		check(resp, err)
		_, resp, err = c.ChangeRequest.Approve(t.Context(), 1, "")
		check(resp, err)
		_, resp, err = c.ChangeRequest.Reject(t.Context(), 1, "")
		check(resp, err)
		_, resp, err = c.ChangeRequest.Cancel(t.Context(), 1)
		check(resp, err)
	}
}

func TestChangeRequestDeletedZoneHistory(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		rows := []any{}
		for i, status := range []ChangeStatus{ChangeStatusApproved, ChangeStatusRejected, ChangeStatusCancelled} {
			row := changeRow(i+1, status)
			row["zone_id"] = 0
			rows = append(rows, row)
		}
		writeEnvelope(t, w, 200, map[string]any{"change_requests": rows})
	})
	rows, _, err := c.ChangeRequest.List(t.Context(), ChangeRequestListOptions{Status: ChangeStatusAll})
	if err != nil || len(rows) != 3 || rows[0].ZoneID != 0 || rows[0].ZoneName != "example.org" {
		t.Fatalf("history: %+v %v", rows, err)
	}
	for _, zoneID := range []any{nil, -1, "missing"} {
		row := changeRow(1, ChangeStatusApproved)
		row["zone_id"] = zoneID
		if zoneID == "missing" {
			delete(row, "zone_id")
		}
		raw, _ := json.Marshal(row)
		if _, err := decodeChangeRequest(raw); err == nil {
			t.Errorf("accepted zone_id %v", zoneID)
		}
	}
}

func TestChangeRequestMalformedRows(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
	}{
		{"kind", "other"}, {"requester", nil}, {"reviewer", true}, {"status", "all"},
		{"actions", []any{}}, {"actions", []any{map[string]string{"op": "delete"}}},
		{"actions", []any{map[string]any{"op": "add", "after": nil}}},
		{"actions", []any{json.RawMessage(`{"op":"delete","op":"add","after":{"name":"x"}}`)}},
	} {
		row := changeRow(5, ChangeStatusPending)
		row[tc.field] = tc.value
		raw, _ := json.Marshal(row)
		if _, err := decodeChangeRequest(raw); err == nil {
			t.Errorf("accepted invalid %s: %v", tc.field, tc.value)
		}
	}
}

func TestChangeRequestMalformedDetails(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
	}{
		{"stale_actions", []int{1}}, {"stale_actions", []int{0, 0}}, {"stale_actions", []any{nil}}, {"stale_actions", nil},
		{"snapshot", false}, {"base_serial_mismatch", nil}, {"change_request", changeRow(8, ChangeStatusPending)},
	} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			data := map[string]any{"change_request": changeRow(7, ChangeStatusPending), "stale_actions": []int{}, "snapshot": nil, "base_serial_mismatch": false}
			data[tc.field] = tc.value
			writeEnvelope(t, w, 200, data)
		})
		if got, resp, err := c.ChangeRequest.GetByID(t.Context(), 7); got != nil || resp == nil || err == nil {
			t.Errorf("accepted invalid %s: %v", tc.field, tc.value)
		}
	}
}

func TestChangeRequestInvalidMutationResult(t *testing.T) {
	deletion := changeRow(7, ChangeStatusPending)
	deletion["kind"] = "zone_delete"
	deletion["actions"] = []any{map[string]any{"op": "zone_delete"}}
	row := changeRow(7, ChangeStatusPending)
	for _, tc := range []struct {
		first any
		rows  []any
	}{
		{deletion, []any{deletion}}, {deletion, []any{row}}, {row, nil}, {row, []any{nil}}, {nil, []any{row}}, {row, []any{changeRow(7, ChangeStatusApproved)}},
	} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			writeEnvelope(t, w, 201, map[string]any{"change_request": tc.first, "change_requests": tc.rows})
		})
		if rows, resp, err := c.ChangeRequest.Create(t.Context(), 5, ChangeRequestCreateOpts{Actions: []ChangeRequestAction{addChange()}}); rows != nil || resp == nil || err == nil {
			t.Errorf("malformed filing: %+v", rows)
		}
	}
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(t, w, 200, map[string]any{"change_request": row})
	})
	if got, resp, err := c.ChangeRequest.Cancel(t.Context(), 7); got != nil || resp == nil || err == nil {
		t.Error("accepted a pending cancellation")
	}
}

func TestChangeRequestUnavailable(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { writeError(t, w, 404, "approval disabled") })
	if rows, err := c.ChangeRequest.All(t.Context(), ChangeRequestListOptions{}); rows != nil || !IsNotFound(err) {
		t.Errorf("all: %v", err)
	}
	if got, resp, err := c.ChangeRequest.GetByID(t.Context(), 7); got != nil || resp == nil || !IsNotFound(err) {
		t.Errorf("lookup: %v", err)
	}
}

func TestChangeRequestFilingMismatch(t *testing.T) {
	deletion := changeRow(1, ChangeStatusPending)
	deletion["actions"] = []any{map[string]any{"op": "delete", "record_id": "99", "before": map[string]string{"id": "99"}}}
	add := changeRow(1, ChangeStatusPending)
	for _, tc := range []struct {
		name       string
		action     ChangeRequestAction
		first, row map[string]any
	}{
		{"wrong operation", addChange(), deletion, deletion},
		{"wrong ID", ChangeRequestAction{Op: ChangeOpDelete, RecordID: "42"}, deletion, deletion},
		{"contradictory first", addChange(), add, deletion},
		{"different content", ChangeRequestAction{Op: ChangeOpAdd, Record: &ChangeRequestRecord{Name: new("www"), Type: new("A"), Content: new("192.0.2.55")}}, add, add},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				writeEnvelope(t, w, 201, map[string]any{"change_request": tc.first, "change_requests": []any{tc.row}})
			})
			rows, _, err := c.ChangeRequest.Create(t.Context(), 5, ChangeRequestCreateOpts{Actions: []ChangeRequestAction{tc.action}})
			if !errors.Is(err, errChangeRequest) || rows != nil {
				t.Fatalf("unexpected result %v %v", rows, err)
			}
		})
	}
}

func TestChangeRequestGroupedEdits(t *testing.T) {
	opts := ChangeRequestCreateOpts{}
	for _, id := range []string{"1", "002", "opaque/3="} {
		opts.Actions = append(opts.Actions, ChangeRequestAction{Op: ChangeOpEdit, RecordID: id, Record: &ChangeRequestRecord{TTL: new(20)}})
	}
	edit := StoredChangeAction{Op: ChangeOpEdit, RecordID: "2", After: json.RawMessage(`{"ttl":20}`)}
	final := edit
	final.RecordID = "opaque/3="
	for _, tc := range []struct {
		want    bool
		actions []StoredChangeAction
	}{
		{true, []StoredChangeAction{edit, final}}, {true, []StoredChangeAction{final}}, {false, []StoredChangeAction{final, edit}}, {false, []StoredChangeAction{edit, edit}}, {false, nil},
	} {
		rows := []*ChangeRequest{{ZoneID: 5, Status: ChangeStatusPending, Actions: tc.actions}}
		if opts.matches(5, rows) != tc.want {
			t.Errorf("incorrect match for %v", tc.actions)
		}
	}
}

func TestChangeRequestUnverifiedDecision(t *testing.T) {
	for _, field := range []string{"requester", "reviewer", "reviewed_at", "applied_at", "error"} {
		t.Run(field, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				row := changeRow(7, ChangeStatusApproved)
				row["reviewer"] = map[string]any{"id": 8, "username": "admin"}
				row["reviewed_at"] = "2026-12-28 15:11:00"
				row["applied_at"] = "2026-12-28 15:11:01"
				switch field {
				case "requester":
					row[field] = map[string]any{}
				case "error":
					row[field] = "not applied"
				default:
					row[field] = nil
				}
				writeEnvelope(t, w, 200, map[string]any{"change_request": row})
			})
			if got, _, err := c.ChangeRequest.Approve(t.Context(), 7, "ok"); got != nil || err == nil {
				t.Fatal("unconfirmed approval")
			}
		})
	}
}

func TestChangeRequestUntrustedDiagnostics(t *testing.T) {
	for _, test := range []string{"duplicate data", "duplicate success", "wrong zone", "wrong action", "wrong ID", "full batch", "wrong decision", "malformed"} {
		t.Run(test, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				row := changeRow(7, ChangeStatusPending)
				rows := []any{row}
				prefix := ""
				switch test {
				case "duplicate data":
					prefix = `"data":null,`
				case "duplicate success":
					prefix = `"success":true,`
				case "wrong zone":
					row["zone_id"] = 6
				case "wrong action":
					row["actions"] = []any{map[string]any{"op": "delete", "record_id": "1", "before": map[string]string{"id": "1"}}}
				case "wrong ID":
					row["id"] = 0
				case "full batch":
					rows = append(rows, changeRow(8, ChangeStatusPending))
				case "wrong decision":
					writeErrorWithData(t, w, 409, "failed", map[string]any{"change_request": row})
					return
				case "malformed":
					prefix = `"unexpected":`
				}
				data, _ := json.Marshal(map[string]any{"change_requests": rows, "errors": []string{"bad"}})
				w.WriteHeader(409)
				_, _ = fmt.Fprintf(w, `{%s"success":false,"message":"refused","data":%s}`, prefix, data)
			})
			var err error
			if test == "wrong decision" {
				_, _, err = c.ChangeRequest.Approve(t.Context(), 42, "")
			} else {
				_, _, err = c.ChangeRequest.Create(t.Context(), 5, ChangeRequestCreateOpts{Actions: []ChangeRequestAction{addChange(), addChange()}})
			}
			api, ok := errors.AsType[*APIError](err)
			if !ok || api.StatusCode != 409 || api.Data() != nil {
				t.Fatalf("unsafe error %v", err)
			}
			if d, e := api.ChangeRequestDetails(); d != nil || !errors.Is(e, ErrInvalidChangeRequestDiagnostics) {
				t.Fatalf("diagnostics %v %v", d, e)
			}
		})
	}
}

func TestChangeRequestMatchFields(t *testing.T) {
	a := addChange()
	a.Record.Name = new("@")
	const zone = "example.org"
	for _, tc := range []struct {
		after string
		want  bool
	}{
		{`{"name":"EXAMPLE.ORG.","type":"A","content":"192.0.2.1"}`, true},
		{`{"name":"www","type":"A","content":"192.0.2.1"}`, false},
		{`{"name":"@","type":"TXT","content":"192.0.2.1"}`, false},
		{`{"name":false}`, false},
	} {
		if a.matches(StoredChangeAction{Op: ChangeOpAdd, After: json.RawMessage(tc.after)}, zone) != tc.want {
			t.Error(tc.after)
		}
	}
	del := ChangeRequestAction{Op: ChangeOpDelete, RecordID: "002"}
	stored := StoredChangeAction{Op: ChangeOpDelete, RecordID: "2", Before: json.RawMessage(`{"id":"2"}`)}
	if !del.matches(stored, zone) {
		t.Fatal("normalized ID")
	}
	stored.Before = json.RawMessage(`{"id":"9"}`)
	if del.matches(stored, zone) {
		t.Fatal("contradictory snapshot")
	}
	if !(&ChangeRequestActor{}).decode(json.RawMessage(`{"id":null,"username":"former"}`)) {
		t.Fatal("historical account")
	}
	for _, actor := range []string{`{"id":0,"username":"former"}`, `{"username":"former"}`, `{"id":1,"username":""}`} {
		if (&ChangeRequestActor{}).decode(json.RawMessage(actor)) {
			t.Error(actor)
		}
	}
	if err := checkChangeDiagnostics(http.ErrAbortHandler, nil); err != http.ErrAbortHandler {
		t.Fatal(err)
	}
}
