// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const rrsetProbeReply = `{"success":false,"data":null,"message":"Field 'dry_run' must be a boolean"}`

func rrsetPreviewOpts() RRSetUpsertOpts {
	return RRSetUpsertOpts{Name: "@", Type: "MX", TTL: 0, Records: []RRSetRecord{
		{Content: "mx1.example.org", Priority: 10, Disabled: true},
		{Content: "mx2.example.org"},
	}}
}

func TestRRSetDryRun(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.RequestURI() != "/api/v2/zones/5/rrsets" {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if calls.Add(1)%2 == 1 {
			if string(body) != `{"dry_run":"invalid"}` {
				t.Errorf("unsafe probe: %s", body)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, rrsetProbeReply)
			return
		}
		if string(body) != `{"name":"@","type":"MX","ttl":0,"records":[{"content":"mx1.example.org","priority":10,"disabled":true},{"content":"mx2.example.org"}],"dry_run":true}` {
			t.Errorf("body: %s", body)
		}
		_, _ = io.WriteString(w, `{"success":true,"data":{"dry_run":true,"changes":{
            "added":[{"content":"mx1.example.org","ttl":0,"priority":10,"disabled":true}],
            "removed":[{"content":"mx1.example.org","ttl":60,"priority":10,"disabled":false},{"content":"mx1.example.org","ttl":60,"priority":10,"disabled":false}],
            "unchanged":[{"content":"mx2.example.org","ttl":0,"priority":0,"disabled":false}]
        }}}`)
	})
	for range 2 {
		got, resp, err := c.RRSet.DryRun(t.Context(), 5, rrsetPreviewOpts())
		if err != nil || resp == nil || resp.StatusCode != 200 || got == nil {
			t.Fatalf("result: %+v %v", got, err)
		}
		old := RRSetChangeRecord{Content: "mx1.example.org", TTL: 60, Priority: 10}
		if !slices.Equal(got.Added, []RRSetChangeRecord{{Content: "mx1.example.org", Priority: 10, Disabled: true}}) ||
			!slices.Equal(got.Removed, []RRSetChangeRecord{old, old}) ||
			!slices.Equal(got.Unchanged, []RRSetChangeRecord{{Content: "mx2.example.org"}}) {
			t.Errorf("diff: %+v", got)
		}
	}
	if calls.Load() != 4 {
		t.Errorf("expected a fresh probe for each call, got %d requests", calls.Load())
	}
}

func TestRRSetDryRunProbe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"conflicting marker", 400, strings.Replace(rrsetProbeReply, `"success":false`, `"success":false,"dry_run":false`, 1)},
		{"legacy", 400, strings.Replace(rrsetProbeReply, "Field 'dry_run' must be a boolean", "Field 'name' is required", 1)},
		{"unexpected success", 200, rrsetProbeReply},
		{"success true", 400, strings.Replace(rrsetProbeReply, "false", "true", 1)},
		{"missing success", 400, strings.Replace(rrsetProbeReply, `"success":false,`, "", 1)},
		{"duplicate success", 400, strings.Replace(rrsetProbeReply, `"success"`, `"success":true,"success"`, 1)},
		{"ambiguous message", 400, strings.Replace(rrsetProbeReply, `"message"`, `"message":"other","message"`, 1)},
		{"unexpected data", 400, strings.Replace(rrsetProbeReply, "null", "{}", 1)},
		{"unexpected error", 400, strings.Replace(rrsetProbeReply, "{", `{"error":{},`, 1)},
		{"truncated", 400, "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var body map[string]any
				decodeBody(t, r, &body)
				if !equalJSONMaps(body, map[string]any{"dry_run": "invalid"}) {
					t.Errorf("unsafe probe: %v", body)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			got, resp, err := c.RRSet.DryRun(t.Context(), 5, rrsetPreviewOpts())
			if got != nil || resp == nil || !errors.Is(err, ErrRRSetDryRunUnsupported) || calls.Load() != 1 {
				t.Fatalf("result=%+v err=%v requests=%d", got, err, calls.Load())
			}
		})
	}
}

func TestRRSetDryRunConfirmation(t *testing.T) {
	const row = `{"content":"mx2.example.org","ttl":0,"priority":0,"disabled":false}`
	const valid = `{"success":true,"data":{"dry_run":true,"changes":{"added":[` + row + `,{"content":"mx1.example.org","ttl":0,"priority":10,"disabled":true}],"removed":[],"unchanged":[]}}}`
	for _, tc := range []struct{ name, from, to string }{
		{"valid empty arrays", "", ""},
		{"wrong ttl", `"ttl":0`, `"ttl":300`},
		{"ttl range", `"ttl":0`, `"ttl":2147483648`},
		{"negative priority", `"priority":0`, `"priority":-2`},
		{"priority range", `"priority":0`, `"priority":65536`},
		{"wrong priority", `"priority":0`, `"priority":9`},
		{"wrong disabled", `"disabled":false`, `"disabled":true`},
		{"wrong content", "mx2.example.org", "other.example.org"},
		{"write response", `"dry_run":true`, `"rrset":{}`},
		{"conflicting response", `"dry_run":true`, `"dry_run":true,"rrset":{}`},
		{"false", `"dry_run":true`, `"dry_run":false`},
		{"string", `"dry_run":true`, `"dry_run":"true"`},
		{"duplicate", `"dry_run":true`, `"dry_run":false,"dry_run":true`},
		{"missing removed", `"removed":[],`, ""},
		{"null unchanged", `"unchanged":[]`, `"unchanged":null`},
		{"duplicate group", `"removed":[]`, `"removed":[],"removed":[]`},
		{"missing TTL", `"ttl":0,`, ""},
		{"null priority", `"priority":0`, `"priority":null`},
		{"string disabled", `"disabled":false`, `"disabled":"false"`},
		{"duplicate content", `"content"`, `"content":"other","content"`},
		{"missing record", row + ",", ""},
		{"malformed", valid, "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, rrsetProbeReply)
					return
				}
				_, _ = io.WriteString(w, strings.Replace(valid, tc.from, tc.to, 1))
			})
			got, resp, err := c.RRSet.DryRun(t.Context(), 5, rrsetPreviewOpts())
			if resp == nil || calls.Load() != 2 {
				t.Fatalf("err=%v calls=%d", err, calls.Load())
			}
			if tc.from == "" {
				if got == nil || err != nil || got.Removed == nil || got.Unchanged == nil {
					t.Fatalf("result=%+v err=%v", got, err)
				}
			} else if got != nil || !errors.Is(err, ErrRRSetDryRunUnconfirmed) {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestRRSetDryRunNoReplay(t *testing.T) {
	for _, stage := range []int32{1, 2} {
		for _, status := range []int{307, 308, 403, 404, 429, 500, 502} {
			t.Run(fmt.Sprintf("stage%d/%d", stage, status), func(t *testing.T) {
				var calls atomic.Int32
				c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
					n := calls.Add(1)
					if n < stage {
						w.WriteHeader(http.StatusBadRequest)
						_, _ = io.WriteString(w, rrsetProbeReply)
						return
					}
					if n > stage {
						t.Error("dry run replayed")
						w.WriteHeader(500)
						return
					}
					if status == 307 || status == 308 {
						w.Header().Set("Location", "/other")
					}
					writeError(t, w, status, "rejected")
				}, WithRetry(3), WithRetryBackoff(func(int) time.Duration { return 0 }))
				got, resp, err := c.RRSet.DryRun(t.Context(), 5, rrsetPreviewOpts())
				if got != nil || resp == nil || resp.StatusCode != status || calls.Load() != stage {
					t.Fatalf("err=%v calls=%d", err, calls.Load())
				}
				api, ok := errors.AsType[*APIError](err)
				uncertain := stage == 2 && (status < 400 || status >= 500)
				if !ok || api.StatusCode != status || errors.Is(err, ErrRRSetDryRunUnconfirmed) != uncertain {
					t.Fatalf("wrong error: %v", err)
				}
			})
		}
	}
}

func TestRRSetDryRunValidation(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, tc := range []struct {
		id   int
		opts RRSetUpsertOpts
	}{
		{0, rrsetPreviewOpts()},
		{5, RRSetUpsertOpts{Type: "MX", Records: []RRSetRecord{{Content: "mx.example.", Priority: 65536}}}},
		{5, RRSetUpsertOpts{Type: "TXT", Records: []RRSetRecord{{Content: "\xff"}}}},
		{5, RRSetUpsertOpts{Type: "A"}},
		{5, RRSetUpsertOpts{Type: " ", Records: rrsetPreviewOpts().Records}},
		{5, RRSetUpsertOpts{Type: "A", TTL: -1, Records: rrsetPreviewOpts().Records}},
	} {
		if got, resp, err := c.RRSet.DryRun(t.Context(), tc.id, tc.opts); got != nil || resp != nil || err == nil {
			t.Errorf("result=%+v resp=%v err=%v", got, resp, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.RRSet.DryRun(ctx, 5, rrsetPreviewOpts()); !errors.Is(err, context.Canceled) || errors.Is(err, ErrRRSetDryRunUnconfirmed) {
		t.Fatalf("probe: %v", err)
	}
	var calls atomic.Int32
	c, _ = newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, rrsetProbeReply)
			return
		}
		w.Header().Set("Content-Length", "128")
		_, _ = io.WriteString(w, "{")
	})
	if _, _, err := c.RRSet.DryRun(t.Context(), 5, rrsetPreviewOpts()); !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, ErrRRSetDryRunUnconfirmed) {
		t.Fatalf("preview: %v", err)
	}
}

func TestRRSetTargetComparison(t *testing.T) {
	for _, tc := range []struct {
		typ, want, got string
		valid          bool
	}{
		{"A", "192.0.2.1", "192.0.2.99", false},
		{"AAAA", "2001:0db8::1", "2001:db8::1", true},
		{"TXT", "Case sensitive", `"Case sensitive"`, true},
		{"TXT", "Case sensitive", `"case sensitive"`, false},
		{"TXT", `"a" "b"`, `"ab"`, false},
		{"MX", "MAIL.example.", "mail.example", true},
		{"MX", ".", "", false},
		{"SRV", "5 443 WWW.example.", "5 443 www.example", true},
		{"SRV", "5 443 www.example.", "5 8443 www.example", false},
		{"CNAME", "server.example.", "SERVER.example", true},
	} {
		opts := RRSetUpsertOpts{Type: tc.typ, TTL: 300, Records: []RRSetRecord{{Content: tc.want}}}
		result := RRSetDryRunResult{Unchanged: []RRSetChangeRecord{{Content: tc.got, TTL: 300}}}
		if result.matches(opts) != tc.valid {
			t.Errorf("%s %q vs %q", tc.typ, tc.want, tc.got)
		}
	}
	opts := rrsetPreviewOpts()
	r := RRSetChangeRecord{Content: opts.Records[0].Content, Priority: 10, Disabled: true}
	result := RRSetDryRunResult{Added: []RRSetChangeRecord{r}, Unchanged: []RRSetChangeRecord{r}}
	if result.matches(opts) {
		t.Fatal("accepted duplicate in place of another record")
	}
	opts.Records[1] = opts.Records[0]
	if !result.matches(opts) {
		t.Fatal("lost multiplicity")
	}
}
