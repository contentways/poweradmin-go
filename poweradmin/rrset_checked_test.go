// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCheckedRRSetReads(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		list, ok    bool
	}{
		{"valid", setReply, false, true},
		{"wrong name", strings.Replace(setReply, "www", "other", 1), false, false},
		{"wrong type", strings.Replace(setReply, `"A"`, `"MX"`, 1), false, false},
		{"null priority", strings.Replace(setReply, `"priority":0`, `"priority":null`, 1), false, false},
		{"duplicate", strings.Replace(setReply, `"ttl":300`, `"ttl":1,"ttl":300`, 1), false, false},
		{"no collection", `{"success":true,"data":{}}`, true, false},
		{"null collection", `{"success":true,"data":{"rrsets":null}}`, true, false},
		{"null member", `{"success":true,"data":{"rrsets":[null]}}`, true, false},
		{"empty", `{"success":true,"data":{"rrsets":[]}}`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v2/zones/1" {
					_, _ = fmt.Fprint(w, `{"success":true,"data":{"zone":{"id":1,"name":"example.org"}}}`)
					return
				}
				_, _ = fmt.Fprint(w, tc.reply)
			})
			var err error
			if tc.list {
				_, err = c.RRSet.Checked().AllWithOptions(t.Context(), 1, RRSetListOptions{})
			} else {
				_, _, err = c.RRSet.Checked().Get(t.Context(), 1, "www.example.org.", "A")
			}
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
		})
	}
}

func TestCheckedRRSetMutations(t *testing.T) {
	opts := RRSetUpsertOpts{Name: "www", Type: "A", TTL: 300, Records: []RRSetRecord{{Content: "192.0.2.1"}}}
	for _, tc := range []struct {
		name       string
		status     int
		reply      string
		remove, ok bool
	}{
		{"valid", 200, setReply, false, true},
		{"preview", 200, strings.Replace(setReply, `"rrset":`, `"dry_run":true,"rrset":`, 1), false, false},
		{"preview envelope", 200, strings.Replace(setReply, `"success":`, `"dry_run":true,"success":`, 1), false, false},
		{"missing", 204, "", false, false},
		{"wrong ttl", 200, strings.Replace(setReply, "300", "301", 1), false, false},
		{"wrong member", 200, strings.Replace(setReply, "192.0.2.1", "192.0.2.2", 1), false, false},
		{"unexpected status", 201, setReply, false, false},
		{"deleted", 204, "", true, true},
		{"delete body", 200, setReply, true, false},
		{"put redirect", 303, "", false, false},
		{"delete redirect", 307, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.status >= 300 {
					w.Header().Set("Location", "/other")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.reply)
			})
			var err error
			if tc.remove {
				_, err = c.RRSet.Checked().Delete(t.Context(), 1, "www", "A")
			} else {
				_, err = c.RRSet.Checked().Upsert(t.Context(), 1, opts)
			}
			if calls.Load() != 1 || (err == nil) != tc.ok || (!tc.ok && tc.status < 300 && !errors.Is(err, ErrRRSetUnconfirmed)) {
				t.Fatal(calls.Load(), err)
			}
		})
	}
}

func TestCheckedRRSetConditionalMismatch(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", versionA)
		if r.Method == "PUT" && r.Header.Get("If-Match") != versionA {
			t.Error("missing condition")
		}
		_, _ = fmt.Fprint(w, setReply)
	})
	opts := RRSetUpsertOpts{Name: "www", Type: "A", TTL: 300, Records: []RRSetRecord{{Content: "192.0.2.2"}}}
	_, err := c.RRSet.Checked().IfMatch(versionA).Upsert(t.Context(), 1, opts)
	if !errors.Is(err, ErrIfMatchUnconfirmed) {
		t.Fatal(err)
	}
}
