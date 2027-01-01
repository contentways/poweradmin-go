// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package instrumentation

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestErrorReason(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "timeout"},
		{&net.DNSError{IsTimeout: true}, "timeout"},
		{&net.DNSError{IsNotFound: true, Name: "private.example"}, "network"},
		{&net.OpError{Op: "dial", Err: errors.New("connection refused")}, "network"},
		{&tls.CertificateVerificationError{Err: errors.New("invalid certificate")}, "tls"},
		{tls.RecordHeaderError{Msg: "invalid record"}, "tls"},
		{tls.AlertError(40), "tls"},
		{x509.UnknownAuthorityError{}, "tls"},
		{errors.New("opaque failure"), "other"},
	} {
		if got := errorReason(fmt.Errorf("wrapped: %w", tc.err)); got != tc.want {
			t.Errorf("%T: got %q, want %q", tc.err, got, tc.want)
		}
	}
}

type failedTransport struct{ err error }

func (f failedTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, f.err
}

func TestTransport(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()
	m, err := Register(reg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer srv.Close()
	base, err := url.Parse(srv.URL + "/app/api/v2/")
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: m.Transport(nil, base)}
	resp, err := client.Get(base.String() + "zones/123")
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		url string
		err error
	}{
		{"https://foreign.example/app/api/v2/zones/123", &net.DNSError{IsNotFound: true}},
		{srv.URL + "/other/zones/456", context.Canceled},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		_, err := m.Transport(failedTransport{tc.err}, base).RoundTrip(r)
		if err != tc.err {
			t.Errorf("transport changed error: %v", err)
		}
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range families {
		if f.GetName() != "poweradmin_api_requests_total" {
			continue
		}
		for _, sample := range f.Metric {
			labels := map[string]string{}
			for _, l := range sample.Label {
				labels[l.GetName()] = l.GetValue()
			}
			got[labels["code"]] = labels["api_endpoint"]
		}
	}
	if !maps.Equal(got, map[string]string{"204": "/zones/{id}", "error": "unknown", "canceled": "unknown"}) {
		t.Fatalf("unexpected endpoint labels: %v", got)
	}
}
