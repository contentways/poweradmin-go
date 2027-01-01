// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package instrumentation

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type transport struct {
	next    http.RoundTripper
	metrics *Metrics
	base    *url.URL
}

// Transport measures each HTTP exchange, including redirects.
func (m *Metrics) Transport(next http.RoundTripper, base *url.URL) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return &transport{next: next, metrics: m, base: base}
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	m := t.metrics
	method := strings.ToLower(req.Method)
	endpoint := "unknown"
	if req.URL.Host == t.base.Host && req.URL.Scheme == t.base.Scheme {
		if path, ok := strings.CutPrefix(req.URL.EscapedPath(), t.base.EscapedPath()); ok {
			endpoint = metricEndpoint(path)
		}
	}

	m.inFlight.Inc()
	defer m.inFlight.Dec()
	start := time.Now()
	resp, err := t.next.RoundTrip(req)
	m.duration.WithLabelValues(method).Observe(time.Since(start).Seconds())

	code := "error"
	switch {
	case err == nil && resp != nil:
		code = strconv.Itoa(resp.StatusCode)
	case errors.Is(err, context.Canceled) || req.Context().Err() == context.Canceled:
		code = "canceled"
	default:
		m.transportErrors.WithLabelValues(method, errorReason(err)).Inc()
	}
	m.requests.WithLabelValues(endpoint, method, code).Inc()
	return resp, err
}

func errorReason(err error) string {
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) {
		return "timeout"
	}
	var verification *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &verification) || errors.As(err, &record) || errors.As(err, &alert) || errors.As(err, &authority) ||
		errors.As(err, &hostname) || errors.As(err, &invalid) {
		return "tls"
	}
	if network != nil {
		return "network"
	}
	return "other"
}
