// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func dryRunFailure() map[string]any {
	return map[string]any{"total_operations": 1, "created": 0, "updated": 0, "deleted": 0, "failed": 1, "errors": []string{"missing required field"}, "dry_run": true}
}

func dryRunOps() []BulkRecordOperationWithOptions {
	return []BulkRecordOperationWithOptions{{
		BulkRecordOperation: BulkRecordOperation{Action: "create", Type: "A", Name: "www", Content: "192.0.2.1"},
		Comment:             new("note"), CreatePTR: true,
	}}
}

func TestBulkDryRun(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v2/zones/5/records/bulk" {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		var body struct {
			Operations []map[string]any
			DryRun     bool `json:"dry_run"`
			Comment    string
		}
		decodeBody(t, r, &body)
		if !body.DryRun || body.Comment != "reason" {
			t.Errorf("body: %+v", body)
		}
		if calls.Add(1)%2 == 1 {
			if len(body.Operations) != 1 || !equalJSONMaps(body.Operations[0], map[string]any{"action": "create"}) {
				t.Errorf("probe: %+v", body)
			}
			writeErrorWithData(t, w, 400, "batch failed", dryRunFailure())
			return
		}
		want := []map[string]any{
			{"action": "create", "type": "A", "name": "www", "content": "192.0.2.1", "comment": "note", "create_ptr": true},
			{"action": "update", "id": "7", "comment": "", "ttl": 0, "priority": 0, "disabled": false},
			{"action": "delete", "id": "8"},
		}
		if len(body.Operations) != len(want) {
			t.Errorf("operations: %+v", body)
			return
		}
		for i, op := range want {
			if !equalJSONMaps(body.Operations[i], op) {
				t.Errorf("operation %d: %+v", i, body.Operations[i])
			}
		}
		writeEnvelope(t, w, 200, map[string]any{"total_operations": 3, "created": 1, "updated": 1, "deleted": 1, "failed": 0, "warnings": []string{"PTR unavailable"}, "dry_run": true})
	})
	ops := append(dryRunOps(),
		BulkRecordOperationWithOptions{BulkRecordOperation: BulkRecordOperation{Action: "update", RecordID: "7", SetTTL: true, SetDisabled: true, SetPriority: true}, Comment: new("")},
		BulkRecordOperationWithOptions{BulkRecordOperation: BulkRecordOperation{Action: "delete", RecordID: "8"}})
	for range 2 {
		report, resp, err := c.Record.BulkDryRun(t.Context(), 5, ops, BulkRecordsOpts{Comment: "reason"})
		if err != nil || resp == nil || resp.StatusCode != 200 || report == nil || report.TotalOperations != 3 || len(report.Warnings) != 1 || report.Warnings[0] != "PTR unavailable" {
			t.Fatalf("dry run: %+v %v", report, err)
		}
	}
	if calls.Load() != 4 {
		t.Errorf("expected a fresh check per call, got %d requests", calls.Load())
	}
}

func TestBulkDryRunPreflight(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		marker any
		failed int
	}{
		{"legacy", 400, nil, 1},
		{"false", 400, false, 1},
		{"string", 400, "true", 1},
		{"inconsistent", 400, true, 0},
		{"unexpected success", 200, true, 1},
		{"denied", 403, true, 1},
		{"server error", 500, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var body struct{ Operations []map[string]any }
				decodeBody(t, r, &body)
				if len(body.Operations) != 1 || !equalJSONMaps(body.Operations[0], map[string]any{"action": "delete"}) {
					t.Errorf("unsafe probe: %+v", body)
				}
				d := dryRunFailure()
				d["failed"] = tc.failed
				if tc.marker == nil {
					delete(d, "dry_run")
				} else {
					d["dry_run"] = tc.marker
				}
				if tc.status == 200 {
					writeEnvelope(t, w, 200, d)
					return
				}
				writeErrorWithData(t, w, tc.status, "batch failed", d)
			}, WithRetry(3))
			ops := []BulkRecordOperationWithOptions{{BulkRecordOperation: BulkRecordOperation{Action: "delete", RecordID: "42"}}}
			got, resp, err := c.Record.BulkDryRun(t.Context(), 5, ops, BulkRecordsOpts{})
			if got != nil || resp == nil || resp.StatusCode != tc.status || calls.Load() != 1 {
				t.Fatalf("unexpected result %+v %v calls=%d", got, err, calls.Load())
			}
			if tc.status == 403 || tc.status == 500 {
				if api, ok := errors.AsType[*APIError](err); !ok || api.StatusCode != tc.status {
					t.Fatalf("lost API error: %v", err)
				}
			} else if !errors.Is(err, ErrBulkDryRunUnsupported) {
				t.Fatalf("expected unsupported: %v", err)
			}
		})
	}
}

func TestBulkDryRunConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		marker any
	}{
		{"missing", 200, nil},
		{"false", 200, false},
		{"string", 200, "true"},
		{"empty", 204, nil},
		{"partial", 500, nil},
		{"validation", 400, true},
		{"invalid counts", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
				d := dryRunFailure()
				if calls.Add(1) == 1 {
					writeErrorWithData(t, w, 400, "probe", d)
					return
				}
				if tc.marker == nil {
					delete(d, "dry_run")
				} else {
					d["dry_run"] = tc.marker
				}
				switch tc.status {
				case 204:
					w.WriteHeader(tc.status)
				case 200:
					writeEnvelope(t, w, 200, d)
				default:
					writeErrorWithData(t, w, tc.status, "failed", d)
				}
			}, WithRetry(3))
			got, resp, err := c.Record.BulkDryRun(t.Context(), 5, dryRunOps(), BulkRecordsOpts{})
			if got != nil || resp == nil || err == nil || calls.Load() != 2 || errors.Is(err, ErrBulkDryRunUnconfirmed) != (tc.status != 400) {
				t.Fatalf("unexpected result %+v %v calls=%d", got, err, calls.Load())
			}
			if tc.status >= 400 {
				api, ok := errors.AsType[*APIError](err)
				if !ok {
					t.Fatalf("lost API error: %v", err)
				}
				report, err := api.BulkReport()
				if err != nil || report == nil || report.Failed != 1 {
					t.Fatalf("lost report: %+v %v", report, err)
				}
			}
		})
	}
}

func TestBulkDryRunLocalValidation(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, ops := range [][]BulkRecordOperationWithOptions{nil, {{BulkRecordOperation: BulkRecordOperation{Action: "delete"}, CreatePTR: true}}} {
		if got, resp, err := c.Record.BulkDryRun(t.Context(), 5, ops, BulkRecordsOpts{}); err == nil || got != nil || resp != nil {
			t.Errorf("validation: %+v %v", got, err)
		}
	}
}

func TestBulkWriteRejectsDryRun(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(t, r, &body)
		if _, ok := body["dry_run"]; ok {
			t.Error("unexpected dry_run on write")
		}
		writeEnvelope(t, w, 200, map[string]any{"total_operations": 1, "created": 1, "updated": 0, "deleted": 0, "failed": 0, "dry_run": true})
	})
	if got, resp, err := c.Record.BulkWithResult(t.Context(), 5, dryRunOps(), BulkRecordsOpts{}); err == nil || got != nil || resp == nil {
		t.Errorf("unexpected write success: %+v %v", got, err)
	}
}

func TestBulkDryRunAmbiguousProbe(t *testing.T) {
	const valid = `{"success":false,"data":{"dry_run":true,"total_operations":1,"created":0,"updated":0,"deleted":0,"failed":1,"errors":["missing id"]}}`
	for _, tc := range []struct{ name, from, to string }{
		{"missing success", `"success":false,`, ""},
		{"success", `"success":false`, `"success":true`},
		{"null success", `"success":false`, `"success":null`},
		{"duplicate success", `"success":false`, `"success":true,"success":false`},
		{"duplicate data", `"data":`, `"data":null,"data":`},
		{"duplicate flag", `"dry_run":true`, `"dry_run":false,"dry_run":true`},
		{"escaped duplicate", `"dry_run":true`, `"dry_run":false,"dry_\u0072un":true`},
		{"alias", `"dry_run":true`, `"DRY_RUN":false,"dry_run":true`},
		{"unicode alias", `"success":false`, `"ſuccess":true,"success":false`},
		{"duplicate counter", `"failed":1`, `"failed":0,"failed":1`},
		{"unexpected warning", `"failed":1`, `"warnings":["unexpected"],"failed":1`},
		{"trailing JSON", "}}", "}}{}"},
		{"truncated value", `"success":false`, `"success":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(400)
				_, _ = fmt.Fprint(w, strings.Replace(valid, tc.from, tc.to, 1))
			})
			got, resp, err := c.Record.BulkDryRun(t.Context(), 5, dryRunOps(), BulkRecordsOpts{})
			if got != nil || resp == nil || !errors.Is(err, ErrBulkDryRunUnsupported) || calls.Load() != 1 {
				t.Fatalf("report=%+v err=%v requests=%d", got, err, calls.Load())
			}
		})
	}
}

func TestBulkDryRunNoReplay(t *testing.T) {
	for _, stage := range []int32{1, 2} {
		for _, status := range []int{307, 308, 429, 500} {
			t.Run(fmt.Sprintf("stage%d/%d", stage, status), func(t *testing.T) {
				var calls, redirects atomic.Int32
				hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { redirects.Add(1); return nil }}
				c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
					n := calls.Add(1)
					if n < stage {
						writeErrorWithData(t, w, 400, "probe", dryRunFailure())
						return
					}
					if n > stage {
						t.Error("dry run replayed")
						w.WriteHeader(500)
						return
					}
					if status == 307 || status == 308 {
						http.Redirect(w, r, "/other", status)
						return
					}
					writeError(t, w, status, "rejected")
				}, WithHTTPClient(hc), WithRetry(3), WithRetryBackoff(func(int) time.Duration { return 0 }))
				got, resp, err := c.Record.BulkDryRun(t.Context(), 5, dryRunOps(), BulkRecordsOpts{})
				if got != nil || resp == nil || resp.StatusCode != status || calls.Load() != stage || redirects.Load() != 0 {
					t.Fatalf("err=%v calls=%d redirects=%d", err, calls.Load(), redirects.Load())
				}
				api, ok := errors.AsType[*APIError](err)
				if !ok || api.StatusCode != status || errors.Is(err, ErrBulkDryRunUnconfirmed) != (stage == 2 && status != 429) {
					t.Fatalf("wrong error: %v", err)
				}
			})
		}
	}
}

func TestBulkDryRunResponseErrors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		uncertain bool
	}{
		{"server", 500, `{"success":false,"data":null,"message":"failure"}`, true},
		{"gateway", 502, "not JSON", true},
		{"denied", 403, `{"success":false,"data":null,"message":"denied"}`, false},
		{"invalid request", 400, `{"success":false,"data":null,"message":"too many operations"}`, false},
		{"ambiguous client error", 400, `{"success":false,"data":null}`, true},
		{"missing marker", 200, `{"success":true,"data":{"total_operations":1,"created":1,"updated":0,"deleted":0,"failed":0}}`, true},
		{"duplicate marker", 200, `{"success":true,"data":{"dry_run":false,"dry_run":true,"total_operations":1,"created":1,"updated":0,"deleted":0,"failed":0}}`, true},
		{"conflicting envelope", 200, `{"success":true,"error":{},"data":{"dry_run":true,"total_operations":1,"created":1,"updated":0,"deleted":0,"failed":0}}`, true},
		{"bad report", 200, `{"success":true,"data":{"dry_run":true}}`, true},
		{"null data", 200, `{"success":true,"data":null}`, true},
		{"bad failure", 400, `{"success":false,"data":{"dry_run":true,"total_operations":2,"created":0,"updated":0,"deleted":0,"failed":1,"errors":["bad"]}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					writeErrorWithData(t, w, 400, "probe", dryRunFailure())
					return
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			})
			got, resp, err := c.Record.BulkDryRun(t.Context(), 5, dryRunOps(), BulkRecordsOpts{})
			if got != nil || resp == nil || err == nil || errors.Is(err, ErrBulkDryRunUnconfirmed) != tc.uncertain || calls.Load() != 2 {
				t.Fatalf("err=%v result=%+v", err, got)
			}
		})
	}
}

func TestBulkDryRunTransportFailures(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("canceled request sent") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.Record.BulkDryRun(ctx, 5, dryRunOps(), BulkRecordsOpts{}); !errors.Is(err, context.Canceled) || errors.Is(err, ErrBulkDryRunUnconfirmed) {
		t.Fatalf("probe: %v", err)
	}
	var calls atomic.Int32
	c, _ = newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			writeErrorWithData(t, w, 400, "probe", dryRunFailure())
			return
		}
		w.Header().Set("Content-Length", "128")
		w.WriteHeader(200)
		_, _ = fmt.Fprint(w, "{")
	})
	if _, _, err := c.Record.BulkDryRun(t.Context(), 5, dryRunOps(), BulkRecordsOpts{}); !errors.Is(err, ErrBulkDryRunUnconfirmed) {
		t.Fatalf("truncated response: %v", err)
	}
}

func TestBulkDryRunKeepsClientPolicy(t *testing.T) {
	var calls, redirects atomic.Int32
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { redirects.Add(1); return nil }}
	c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			writeErrorWithData(t, w, 400, "probe", dryRunFailure())
		case 2:
			writeError(t, w, 429, "rate limited")
		case 3:
			writeError(t, w, 429, "retry ordinary request")
		case 4:
			http.Redirect(w, r, "/ordinary", http.StatusTemporaryRedirect)
		case 5:
			writeEnvelope(t, w, 200, map[string]int{"created": 1})
		default:
			t.Error("unexpected request")
		}
	}, WithHTTPClient(hc), WithRetry(2), WithRetryBackoff(func(int) time.Duration { return 0 }))
	if _, _, err := c.Record.BulkDryRun(t.Context(), 5, dryRunOps(), BulkRecordsOpts{}); err == nil || calls.Load() != 2 {
		t.Fatalf("dry run: %v calls=%d", err, calls.Load())
	}
	result, _, err := c.Record.Bulk(t.Context(), 5, []BulkRecordOperation{dryRunOps()[0].BulkRecordOperation})
	if err != nil || result == nil || result.Created != 1 || calls.Load() != 5 || redirects.Load() != 1 {
		t.Fatalf("ordinary request: %v calls=%d redirects=%d", err, calls.Load(), redirects.Load())
	}
}
