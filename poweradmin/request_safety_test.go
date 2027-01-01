// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestQueryDiagnostics(t *testing.T) {
	var debug bytes.Buffer
	const secret = "private-query-value"
	opts := RecordListOptions{ListOptions: ListOptions{Query: secret}, Content: secret, Comment: secret}
	c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
		for _, field := range []string{"q", "comment", "content"} {
			if r.URL.Query().Get(field) != secret {
				t.Error("filter missing on wire")
			}
		}
		writeEnvelope(t, w, 200, map[string]any{"records": []any{}})
	}, WithDebugWriter(&debug))
	if _, _, err := c.Record.ListWithComments(t.Context(), 7, opts); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("transport echoed " + secret)
	hc := &http.Client{Transport: metricsTransport(func(*http.Request) (*http.Response, error) { return nil, cause })}
	c, err := NewClient(WithBaseURL("https://example.test"), WithAPIKey("key"), WithHTTPClient(hc), WithDebugWriter(&debug))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Record.ListWithComments(t.Context(), 7, opts)
	var urlErr *url.Error
	if !errors.Is(err, cause) || !errors.As(err, &urlErr) {
		t.Fatalf("missing transport cause: %v", err)
	}
	if strings.Contains(err.Error()+debug.String(), secret) || !strings.Contains(debug.String(), "GET zones/7/records -> 200") {
		t.Errorf("unexpected diagnostics: %s %v", debug.String(), err)
	}
}

func TestRecordWritesRequireConfirmation(t *testing.T) {
	for _, body := range []string{`{}`, `{"record":null}`, `{"record":{}}`, `{"record":{"id":" "}}`, `{"record":{"id":0}}`, `{"record":{"id":-5}}`, `{"record":{"id":1.5}}`, `{"record":{"id":1,"id":2}}`, `{"record":{"id":1,"zone_id":2}}`, `{"record":{"id":"x/y"}}`} {
		var calls atomic.Int32
		c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_, _ = fmt.Fprintf(w, `{"success":true,"data":%s}`, body)
		}, WithRetry(3))
		id, resp, err := c.Record.Create(t.Context(), 1, RecordCreateOpts{})
		if id != "" || resp == nil || !errors.Is(err, ErrRecordWriteUnconfirmed) {
			t.Fatalf("create %s: %q, %v", body, id, err)
		}
		rec, resp, err := c.Record.UpdateWithComment(t.Context(), 1, "abc", RecordUpdateOpts{}, new(""))
		if rec != nil || resp == nil || !errors.Is(err, ErrRecordWriteUnconfirmed) || calls.Load() != 2 {
			t.Fatalf("update %s: %+v, %v, %d calls", body, rec, err, calls.Load())
		}
	}
}
