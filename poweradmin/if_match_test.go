// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	versionA    = `"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`
	versionB    = `"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"`
	setReply    = `{"success":true,"data":{"rrset":{"name":"www","type":"A","ttl":300,"records":[{"content":"192.0.2.1","priority":0,"disabled":false}]}}}`
	recordReply = `{"success":true,"data":{"record":{"id":"abc","zone_id":1,"comment":"saved","name":"www","type":"A","content":"192.0.2.2","ttl":300,"priority":0,"disabled":false,"auth":true}}}`
)

func TestRRSetETag(t *testing.T) {
	if (*Response)(nil).RRSetETag() != "" || (&Response{}).RRSetETag() != "" {
		t.Fatal("nil response")
	}
	for _, tags := range [][]string{nil, {""}, {"W/" + versionA}, {"*"}, {"cache"}, {versionA, versionA}, {versionA + ", " + versionB}, {versionA}} {
		r := &Response{Response: &http.Response{StatusCode: 200, Header: http.Header{"Etag": tags}}}
		want := ""
		if len(tags) == 1 && tags[0] == versionA {
			want = versionA
		}
		if r.RRSetETag() != want {
			t.Errorf("tags %q", tags)
		}
		r.StatusCode = 412
		if r.RRSetETag() != "" {
			t.Fatal("trusted error version")
		}
	}
}

func TestIfMatchWrites(t *testing.T) {
	var count atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", versionA)
		path := strings.TrimPrefix(r.URL.Path, "/api/v2/zones/1/")
		if r.Method == "GET" {
			if r.Header.Get("If-Match") != "" {
				t.Error("conditional lookup")
			}
			if r.URL.Path == "/api/v2/zones/1" {
				_, _ = fmt.Fprint(w, `{"success":true,"data":{"zone":{"id":1,"name":"example.org"}}}`)
				return
			}
			switch path {
			case "records/abc":
				_, _ = fmt.Fprint(w, recordReply)
			case "rrsets/www/A", "rrsets/www.example.org./A":
				_, _ = fmt.Fprint(w, setReply)
			default:
				t.Errorf("lookup %s", path)
			}
			return
		}
		count.Add(1)
		body, _ := io.ReadAll(r.Body)
		want := versionB + ", " + versionA
		switch r.Method + " " + path {
		case "POST records", "PUT records/abc":
			if !strings.Contains(string(body), "192.0.2.2") {
				t.Errorf("body %s", body)
			}
		case "DELETE records/abc":
		case "PUT rrsets", "DELETE rrsets/www/A":
			want = "*"
		default:
			t.Errorf("write %s %s", r.Method, path)
		}
		if r.Header.Get("If-Match") != want {
			t.Errorf("header %s", r.Header.Get("If-Match"))
		}
		w.Header().Set("ETag", versionB)
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		if path == "rrsets" {
			_, _ = fmt.Fprint(w, setReply)
			return
		}
		if r.Method == "POST" {
			w.WriteHeader(201)
		}
		_, _ = fmt.Fprint(w, recordReply)
	})
	ctx := t.Context()
	tags := []string{versionB, versionA}
	rec := c.Record.IfMatch(tags...)
	tags[0] = "*"
	opts := RecordCreateOpts{Name: "www", Type: "A", Content: "192.0.2.2"}
	id, resp, err := rec.Create(ctx, 1, opts)
	if err != nil || id != "abc" || resp.RRSetETag() != versionB {
		t.Fatal(id, err)
	}
	created, _, err := rec.CreateWithComment(ctx, 1, opts, "saved")
	if err != nil || created.Comment == nil || *created.Comment != "saved" {
		t.Fatal(err)
	}
	updated, _, err := rec.Update(ctx, 1, id, RecordUpdateOpts{Content: &opts.Content})
	if err != nil || updated.ID != id {
		t.Fatal(err)
	}
	if _, err = rec.Delete(ctx, 1, id); err != nil {
		t.Fatal(err)
	}
	sets := c.RRSet.IfMatch("*")
	if _, err = sets.Upsert(ctx, 1, RRSetUpsertOpts{Name: "www.example.org.", Type: "A", Records: []RRSetRecord{{Content: opts.Content}}}); err != nil {
		t.Fatal(err)
	}
	if _, err = sets.Delete(ctx, 1, "www", "A"); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 6 {
		t.Fatal(count.Load())
	}
}

func TestIfMatchValidation(t *testing.T) {
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	ctx := t.Context()
	for _, tags := range [][]string{nil, {""}, {"W/" + versionA}, {"*", versionA}, {versionA + "\r\nX: bad"}, {versionA + "," + versionB}} {
		if _, _, err := c.Record.IfMatch(tags...).Create(ctx, 1, RecordCreateOpts{Name: "www", Type: "A"}); err == nil {
			t.Fatal(tags)
		}
	}
	for _, s := range []string{"", "..", "a/b", "a?x", "a#b", "%2f"} {
		if _, _, err := c.Record.IfMatch("*").Update(ctx, 1, s, RecordUpdateOpts{}); err == nil {
			t.Fatal(s)
		}
		if _, err := c.RRSet.IfMatch("*").Delete(ctx, 1, s, "A"); err == nil {
			t.Fatal(s)
		}
	}
	if _, err := c.RRSet.IfMatch("*").Upsert(ctx, 0, RRSetUpsertOpts{}); err == nil {
		t.Fatal("zero zone")
	}
}

func TestIfMatchProbe(t *testing.T) {
	for _, tc := range []struct {
		body, tag string
		status    int
		want      error
	}{
		{setReply, "", 200, ErrIfMatchUnsupported},
		{setReply, versionB, 200, ErrPreconditionFailed},
		{strings.Replace(setReply, "www", "other", 1), versionA, 200, ErrIfMatchUnsupported},
		{recordReply, versionA, 200, ErrIfMatchUnsupported},
		{`{"success":false}`, versionA, 404, nil},
		{`{"success":true,"success":false}`, versionA, 200, nil},
	} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("unexpected mutation")
			}
			w.Header().Set("ETag", tc.tag)
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.body)
		})
		resp, err := c.RRSet.IfMatch(versionA).Delete(t.Context(), 1, "www", "A")
		if err == nil || resp == nil || resp.StatusCode != tc.status || tc.want != nil && !errors.Is(err, tc.want) || IsPreconditionFailed(err) != (tc.want == ErrPreconditionFailed) {
			t.Fatal(resp, err)
		}
	}
}

func TestIfMatchNoReplay(t *testing.T) {
	for _, status := range []int{307, 412, 429, 503} {
		var writes atomic.Int32
		c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				w.Header().Set("ETag", versionA)
				_, _ = fmt.Fprint(w, recordReply)
				return
			}
			n := writes.Add(1)
			if n == 1 {
				if r.Header.Get("If-Match") != versionA {
					t.Error("missing condition")
				}
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, `{"success":false,"message":"failure"}`)
				return
			}
			if r.Header.Get("If-Match") != "" {
				t.Error("leaked condition")
			}
			w.WriteHeader(204)
		}, WithRetry(3))
		resp, err := c.Record.IfMatch(versionA).Delete(t.Context(), 1, "abc")
		if err == nil || resp == nil || resp.StatusCode != status || writes.Load() != 1 || IsPreconditionFailed(fmt.Errorf("wrapped: %w", err)) != (status == 412) {
			t.Fatal(resp, err)
		}
		if _, err = c.Record.Delete(t.Context(), 1, "abc"); err != nil || writes.Load() != 2 {
			t.Fatal(err)
		}
	}
}

func TestIfMatchConcurrent(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("ETag", versionA)
			_, _ = fmt.Fprint(w, recordReply)
			return
		}
		want := ""
		if strings.HasSuffix(r.URL.Path, "/abc") {
			want = versionA
		}
		if r.Header.Get("If-Match") != want {
			t.Error("wrong version")
		}
		w.WriteHeader(204)
	})
	guarded := c.Record.IfMatch(versionA)
	for i := range 10 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			if _, err := guarded.Delete(t.Context(), 1, "abc"); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Record.Delete(t.Context(), 1, "xyz"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIfMatchWrongRecord(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		w.Header().Set("ETag", versionA)
		_, _ = fmt.Fprint(w, recordReply)
	})
	for _, req := range []struct {
		zone int
		id   string
	}{{1, "other"}, {2, "abc"}} {
		resp, err := c.Record.IfMatch("*").Delete(t.Context(), req.zone, req.id)
		if resp == nil || !errors.Is(err, ErrIfMatchUnsupported) {
			t.Fatal(resp, err)
		}
	}
}

func TestIfMatchOwner(t *testing.T) {
	const zone = `{"success":true,"data":{"zone":{"id":1,"name":"example.org"}}}`
	for _, tc := range []struct {
		query, owner, zoneReply string
		allowed                 bool
	}{
		{"www.dev", "www", zone, false},
		{"www.dev", "@", zone, false},
		{"www.dev", "www.dev", zone, true},
		{"www.EXAMPLE.org.", "www", zone, true},
		{"example.org.", "@", zone, true},
		{"example.org.other", "@", zone, false},
		{"www.example.org", "www", strings.Replace(zone, "1", "2", 1), false},
		{"www.example.org", "www", strings.Replace(zone, `"id":1`, `"id":2,"id":1`, 1), false},
	} {
		t.Run(tc.query+"-"+tc.owner, func(t *testing.T) {
			var writes atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "DELETE" {
					writes.Add(1)
					w.WriteHeader(204)
					return
				}
				if r.Header.Get("If-Match") != "" {
					t.Error("header leaked to read")
				}
				if r.URL.Path == "/api/v2/zones/1" {
					_, _ = fmt.Fprint(w, tc.zoneReply)
					return
				}
				w.Header().Set("ETag", versionA)
				_, _ = fmt.Fprint(w, strings.Replace(setReply, "www", tc.owner, 1))
			})
			_, err := c.RRSet.IfMatch("*").Delete(t.Context(), 1, tc.query, "A")
			if tc.allowed {
				if err != nil || writes.Load() != 1 {
					t.Fatal(writes.Load(), err)
				}
			} else if !errors.Is(err, ErrIfMatchUnsupported) || writes.Load() != 0 {
				t.Fatal(writes.Load(), err)
			}
		})
	}
}

func TestIfMatchNestedData(t *testing.T) {
	for _, tc := range []struct{ reply, id string }{
		{strings.Replace(setReply, `[{"content":"192.0.2.1","priority":0,"disabled":false}]`, "[null]", 1), ""},
		{strings.Replace(setReply, `"priority":0`, `"priority":null`, 1), ""},
		{strings.Replace(setReply, `"type":"A"`, `"type":"MX","type":"A"`, 1), ""},
		{strings.Replace(setReply, `"disabled":false`, `"disabled":true,"disabled":false`, 1), ""},
		{strings.Replace(recordReply, `"id":"abc"`, `"id":"wrong","id":"abc"`, 1), "abc"},
		{strings.Replace(recordReply, `"ttl":300,`, "", 1), "abc"},
		{strings.Replace(recordReply, `"zone_id":1`, `"zone_id":null`, 1), "abc"},
		{recordReply, "0abc"},
	} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("unexpected mutation")
			}
			w.Header().Set("ETag", versionA)
			_, _ = fmt.Fprint(w, tc.reply)
		})
		var err error
		if tc.id == "" {
			_, err = c.RRSet.IfMatch("*").Delete(t.Context(), 1, "www", "A")
		} else {
			_, err = c.Record.IfMatch("*").Delete(t.Context(), 1, tc.id)
		}
		if !errors.Is(err, ErrIfMatchUnsupported) {
			t.Fatal(tc.reply, err)
		}
	}
}

func TestIfMatchNumericID(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("ETag", versionA)
			_, _ = fmt.Fprint(w, strings.Replace(recordReply, `"abc"`, "42", 1))
			return
		}
		if r.Method != "DELETE" || r.Header.Get("If-Match") != versionA {
			t.Error("unexpected write")
		}
		w.WriteHeader(204)
	})
	if _, err := c.Record.IfMatch(versionA).Delete(t.Context(), 1, "0042"); err != nil {
		t.Fatal(err)
	}
}

func TestIfMatchUnconfirmed(t *testing.T) {
	for _, tc := range []struct {
		op     string
		status int
		reply  string
	}{
		{"create", 204, ""},
		{"create", 200, recordReply},
		{"create", 201, `{"success":true,"data":null}`},
		{"create", 201, strings.Replace(recordReply, `"abc"`, "null", 1)},
		{"create", 201, strings.Replace(recordReply, `"zone_id":1`, `"zone_id":2`, 1)},
		{"update", 200, strings.Replace(recordReply, "www", "other", 1)},
		{"update", 200, strings.Replace(recordReply, `"id":`, `"id":"bad","id":`, 1)},
		{"update", 200, `{"success":false,"success":true,"data":null}`},
		{"set", 200, recordReply},
		{"set", 200, strings.Replace(setReply, "www", "other", 1)},
		{"set", 200, strings.Replace(setReply, `"content":`, `"content":"bad","content":`, 1)},
		{"delete", 200, `{"success":false,"success":true,"data":null}`},
		{"delete", 200, `{"success":true}`},
	} {
		var writes atomic.Int32
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				w.Header().Set("ETag", versionA)
				if tc.op == "update" {
					_, _ = fmt.Fprint(w, recordReply)
				} else {
					_, _ = fmt.Fprint(w, setReply)
				}
				return
			}
			writes.Add(1)
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.reply)
		})
		ctx := t.Context()
		var resp *Response
		var err error
		switch tc.op {
		case "create":
			_, resp, err = c.Record.IfMatch(versionA).Create(ctx, 1, RecordCreateOpts{Name: "www", Type: "A", Content: "192.0.2.2"})
		case "update":
			_, resp, err = c.Record.IfMatch(versionA).Update(ctx, 1, "abc", RecordUpdateOpts{})
		case "set":
			resp, err = c.RRSet.IfMatch(versionA).Upsert(ctx, 1, RRSetUpsertOpts{Name: "www", Type: "A", Records: []RRSetRecord{{Content: "192.0.2.2"}}})
		case "delete":
			resp, err = c.RRSet.IfMatch(versionA).Delete(ctx, 1, "www", "A")
		}
		if writes.Load() != 1 || resp == nil || resp.StatusCode != tc.status || !errors.Is(err, ErrIfMatchUnconfirmed) {
			t.Fatal(tc, resp, err)
		}
	}
}

func TestIfMatchRename(t *testing.T) {
	for _, mode := range []string{"success", "denied", "disconnected"} {
		t.Run(mode, func(t *testing.T) {
			var writes atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					if r.Header.Get("If-Match") != "" {
						t.Error("header leaked to read")
					}
					if r.URL.Path == "/api/v2/zones/1" {
						if mode == "denied" {
							w.WriteHeader(403)
							_, _ = fmt.Fprint(w, `{"success":false}`)
							return
						}
						_, _ = fmt.Fprint(w, `{"success":true,"data":{"zone":{"id":1,"name":"example.org"}}}`)
						return
					}
					w.Header().Set("ETag", versionA)
					_, _ = fmt.Fprint(w, recordReply)
					return
				}
				writes.Add(1)
				if r.Header.Get("If-Match") != versionA {
					t.Error("lost original version")
				}
				if mode == "disconnected" {
					panic(http.ErrAbortHandler)
				}
				_, _ = fmt.Fprint(w, strings.NewReplacer("www", "next", `"A"`, `"AAAA"`, "192.0.2.2", "2001:db8::1").Replace(recordReply))
			})
			name, typ, content := "next.example.org.", "AAAA", "2001:db8::1"
			rec, resp, err := c.Record.IfMatch(versionA).Update(t.Context(), 1, "abc", RecordUpdateOpts{Name: &name, Type: &typ, Content: &content})
			switch mode {
			case "denied":
				if writes.Load() != 0 || resp == nil || resp.StatusCode != 403 || err == nil {
					t.Fatal(resp, err)
				}
			case "disconnected":
				if writes.Load() != 1 || !errors.Is(err, ErrIfMatchUnconfirmed) {
					t.Fatal(err)
				}
			default:
				if writes.Load() != 1 || err != nil || rec.Name != "next" || rec.Type != typ || resp.RRSetETag() != "" {
					t.Fatal(rec, err)
				}
			}
		})
	}
}
