// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package instrumentation

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

// Metrics groups the SDK collectors for atomic registration and reuse.
type Metrics struct {
	requests        *prometheus.CounterVec
	duration        *prometheus.HistogramVec
	inFlight        prometheus.Gauge
	retries         *prometheus.CounterVec
	transportErrors *prometheus.CounterVec
}

// Register installs all metrics together or returns the existing SDK collector.
func Register(reg prometheus.Registerer) (*Metrics, error) {
	if reg == nil {
		return nil, errors.New("poweradmin: missing Prometheus registerer")
	}
	v := reflect.ValueOf(reg)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		if v.IsNil() {
			return nil, fmt.Errorf("poweradmin: nil Prometheus registerer of type %T", reg)
		}
	}
	m := &Metrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "poweradmin_api_requests_total",
			Help: "HTTP attempts by endpoint, method and status code, or error if the request failed.",
		}, []string{"api_endpoint", "method", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "poweradmin_api_request_duration_seconds",
			Help: "Time spent in each HTTP attempt until response headers or an error.",
		}, []string{"method"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "poweradmin_api_in_flight_requests",
			Help: "HTTP attempts currently awaiting a response.",
		}),
		retries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "poweradmin_api_retries_total",
			Help: "Retry attempts started by the SDK.",
		}, []string{"method", "reason"}),
		transportErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "poweradmin_api_transport_errors_total",
			Help: "HTTP transport failures by reason, excluding explicit cancellations.",
		}, []string{"method", "reason"}),
	}
	if err := reg.Register(m); err != nil {
		if duplicate, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); ok {
			if existing, ok := duplicate.ExistingCollector.(*Metrics); ok {
				return existing, nil
			}
		}
		return nil, fmt.Errorf("poweradmin: register API metrics: %w", err)
	}
	return m, nil
}

func (m *Metrics) collectors() []prometheus.Collector {
	return []prometheus.Collector{m.requests, m.duration, m.inFlight, m.retries, m.transportErrors}
}

func (m *Metrics) Describe(ch chan<- *prometheus.Desc) {
	for _, c := range m.collectors() {
		c.Describe(ch)
	}
}

func (m *Metrics) Collect(ch chan<- prometheus.Metric) {
	for _, c := range m.collectors() {
		c.Collect(ch)
	}
}

// Retry counts an SDK retry after backoff has completed.
func (m *Metrics) Retry(method, reason string) {
	m.retries.WithLabelValues(strings.ToLower(method), reason).Inc()
}
