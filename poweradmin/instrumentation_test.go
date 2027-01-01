// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Compare the entire scrape, including all label values. For histograms
// check the sample count rather than the wall-clock duration.
func checkMetrics(t *testing.T, reg *prometheus.Registry, want map[string]float64) {
	t.Helper()
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]float64)
	for _, family := range families {
		for _, metric := range family.Metric {
			var key strings.Builder
			key.WriteString(family.GetName())
			for _, label := range metric.Label {
				key.WriteString(" " + label.GetName() + "=" + label.GetValue())
			}
			switch {
			case metric.Counter != nil:
				got[key.String()] = metric.Counter.GetValue()
			case metric.Histogram != nil:
				got[key.String()] = float64(metric.Histogram.GetSampleCount())
			case metric.Gauge != nil:
				got[key.String()] = metric.Gauge.GetValue()
			default:
				t.Fatalf("unexpected metric type for %s", key.String())
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("metrics = %v, want %v", got, want)
	}
}

func TestInstrumentationOptIn(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInstrumentation(nil)}, {WithInstrumentation(prometheus.NewRegistry()), WithInstrumentation(nil)}} {
		c, err := NewClient(append([]Option{WithBaseURL("https://example.org"), WithAPIKey("key")}, opts...)...)
		if err != nil || c.metrics != nil {
			t.Fatalf("expected uninstrumented client, got %v, %v", c, err)
		}
	}
}

func TestInstrumentationRegistrationError(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGauge(prometheus.GaugeOpts{Name: "poweradmin_api_in_flight_requests", Help: "Incompatible metric."}))
	c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"), WithInstrumentation(reg))
	if err == nil || c != nil || !strings.Contains(err.Error(), "register API metrics") {
		t.Fatalf("expected registration error, got %v, %v", c, err)
	}
	checkMetrics(t, reg, map[string]float64{"poweradmin_api_in_flight_requests": 0})
}

type metricsTransport func(*http.Request) (*http.Response, error)

func (f metricsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestInstrumentationRetries(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()
	attempt := 0
	hc := &http.Client{Transport: metricsTransport(func(req *http.Request) (*http.Response, error) {
		attempt++
		if attempt == 1 {
			return nil, errors.New("dial 192.0.2.1")
		}
		code := []int{0, 0, 429, 503, 204}[attempt]
		return &http.Response{StatusCode: code, Body: http.NoBody}, nil
	})}
	c, err := NewClient(WithBaseURL("https://example.org/subdir"), WithAPIKey("secret"), WithAPIVersion("v3"),
		WithInstrumentation(reg), WithHTTPClient(hc), WithRetry(4), WithRetryBackoff(func(int) time.Duration { return 0 }))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Record.Delete(t.Context(), 42, "opaque-private-id"); err != nil {
		t.Fatal(err)
	}
	if _, ok := hc.Transport.(metricsTransport); !ok {
		t.Fatal("instrumentation replaced the caller's transport")
	}
	checkMetrics(t, reg, map[string]float64{
		"poweradmin_api_in_flight_requests":                                                                   0,
		"poweradmin_api_request_duration_seconds method=delete":                                               4,
		"poweradmin_api_transport_errors_total method=delete reason=other":                                    1,
		"poweradmin_api_retries_total method=delete reason=transport_error":                                   1,
		"poweradmin_api_retries_total method=delete reason=rate_limit":                                        1,
		"poweradmin_api_retries_total method=delete reason=server_error":                                      1,
		"poweradmin_api_requests_total api_endpoint=/zones/{id}/records/{record_id} code=error method=delete": 1,
		"poweradmin_api_requests_total api_endpoint=/zones/{id}/records/{record_id} code=429 method=delete":   1,
		"poweradmin_api_requests_total api_endpoint=/zones/{id}/records/{record_id} code=503 method=delete":   1,
		"poweradmin_api_requests_total api_endpoint=/zones/{id}/records/{record_id} code=204 method=delete":   1,
	})
}

func TestInstrumentationCanceledBackoff(t *testing.T) {
	reg := prometheus.NewRegistry()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}, WithInstrumentation(reg), WithRetry(2), WithRetryBackoff(func(int) time.Duration {
		cancel()
		return time.Hour
	}))
	if _, _, err := c.Zone.List(ctx, ListOpts{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	checkMetrics(t, reg, map[string]float64{
		"poweradmin_api_in_flight_requests":                                     0,
		"poweradmin_api_request_duration_seconds method=get":                    1,
		"poweradmin_api_requests_total api_endpoint=/zones code=429 method=get": 1,
	})
}

func TestInstrumentationSharedRegistry(t *testing.T) {
	const clients = 8
	reg := prometheus.NewPedanticRegistry()
	started := make(chan struct{}, clients)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	hc := &http.Client{Transport: metricsTransport(func(*http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-release
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"data":{"zones":[]}}`))}, nil
	})}
	var wg sync.WaitGroup
	for range clients {
		wg.Go(func() {
			c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"),
				WithHTTPClient(hc), WithInstrumentation(prometheus.WrapRegistererWithPrefix("test_", reg)))
			if err != nil {
				t.Error(err)
				return
			}
			if _, _, err := c.Zone.List(t.Context(), ListOpts{Page: 3}); err != nil {
				t.Error(err)
			}
		})
	}
	timeout := time.After(5 * time.Second)
	for range clients {
		select {
		case <-started:
		case <-timeout:
			t.Fatal("timed out waiting for concurrent requests")
		}
	}
	checkMetrics(t, reg, map[string]float64{"test_poweradmin_api_in_flight_requests": clients})
	unblock()
	wg.Wait()
	checkMetrics(t, reg, map[string]float64{
		"test_poweradmin_api_in_flight_requests":                                     0,
		"test_poweradmin_api_request_duration_seconds method=get":                    clients,
		"test_poweradmin_api_requests_total api_endpoint=/zones code=200 method=get": clients,
	})
}

func TestInstrumentationScrape(t *testing.T) {
	reg := prometheus.NewRegistry()
	c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}, WithAPIKey(""), WithBasicAuth("private-user", "secret"), WithRetry(3), WithInstrumentation(reg))
	_, _, err := c.Zone.Create(t.Context(), ZoneCreateOpts{Name: "private.example"})
	if err == nil {
		t.Fatal("expected a failed POST")
	}

	w := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "poweradmin_api_requests_total{api_endpoint=\"/zones\",code=\"502\",method=\"post\"} 1\n") {
		t.Fatalf("unexpected scrape: %d %s", w.Code, body)
	}
	for _, value := range []string{"private.example", "test-token", "private-user", "secret", "poweradmin_api_retries_total"} {
		if strings.Contains(body, value) {
			t.Errorf("unexpected %q in scrape", value)
		}
	}
}

func TestInstrumentationTypedNil(t *testing.T) {
	var reg *prometheus.Registry
	c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"), WithInstrumentation(reg))
	if c != nil || err == nil || !strings.Contains(err.Error(), "nil Prometheus registerer") {
		t.Fatalf("expected a configuration error, got %v, %v", c, err)
	}
}

func TestInstrumentationCancellation(t *testing.T) {
	for _, when := range []string{"before", "during"} {
		t.Run(when, func(t *testing.T) {
			reg := prometheus.NewRegistry()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := map[string]float64{"poweradmin_api_in_flight_requests": 0}
			if when == "before" {
				cancel()
			} else {
				want["poweradmin_api_requests_total api_endpoint=/zones code=canceled method=get"] = 1
				want["poweradmin_api_request_duration_seconds method=get"] = 1
			}
			c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
				cancel()
				<-r.Context().Done()
			}, WithInstrumentation(reg), WithRetry(3))
			if _, _, err := c.Zone.List(ctx, ListOpts{}); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
			checkMetrics(t, reg, want)
		})
	}
}

func TestInstrumentationRedirects(t *testing.T) {
	for _, policy := range []string{"follow", "reject"} {
		t.Run(policy, func(t *testing.T) {
			reg := prometheus.NewRegistry()
			blocked := errors.New("redirect denied")
			hc := &http.Client{}
			if policy == "reject" {
				hc.CheckRedirect = func(*http.Request, []*http.Request) error { return blocked }
			}
			c, _ := newTestClientWithOpts(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v2/zones" {
					http.Redirect(w, r, "/api/v2/redirect/private.example?key=secret", http.StatusFound)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}, WithHTTPClient(hc), WithRetry(2), WithInstrumentation(reg))
			_, _, err := c.Zone.List(t.Context(), ListOpts{})
			want := map[string]float64{
				"poweradmin_api_in_flight_requests":                                     0,
				"poweradmin_api_requests_total api_endpoint=/zones code=302 method=get": 1,
				"poweradmin_api_request_duration_seconds method=get":                    1,
			}
			if policy == "reject" {
				if !errors.Is(err, blocked) {
					t.Fatalf("expected redirect error, got %v", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				want["poweradmin_api_requests_total api_endpoint=unknown code=204 method=get"] = 1
				want["poweradmin_api_request_duration_seconds method=get"] = 2
			}
			checkMetrics(t, reg, want)
		})
	}
}

func TestInstrumentationTransportPanic(t *testing.T) {
	reg := prometheus.NewRegistry()
	hc := &http.Client{Transport: metricsTransport(func(*http.Request) (*http.Response, error) { panic("transport panic") })}
	c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"), WithHTTPClient(hc), WithInstrumentation(reg))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if got := recover(); got != "transport panic" {
			t.Fatalf("unexpected panic: %v", got)
		}
		checkMetrics(t, reg, map[string]float64{"poweradmin_api_in_flight_requests": 0})
	}()
	_, _, _ = c.Zone.List(t.Context(), ListOpts{})
}

func TestInstrumentationIndependentRegistries(t *testing.T) {
	hc := &http.Client{Transport: metricsTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})}
	regs := []*prometheus.Registry{prometheus.NewRegistry(), prometheus.NewRegistry()}
	for _, reg := range regs {
		c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"), WithHTTPClient(hc), WithInstrumentation(reg))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = c.Zone.List(t.Context(), ListOpts{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, reg := range regs {
		checkMetrics(t, reg, map[string]float64{
			"poweradmin_api_in_flight_requests":                                     0,
			"poweradmin_api_requests_total api_endpoint=/zones code=204 method=get": 1,
			"poweradmin_api_request_duration_seconds method=get":                    1,
		})
	}
}

func TestInstrumentationTimeout(t *testing.T) {
	reg := prometheus.NewRegistry()
	hc := &http.Client{Timeout: 20 * time.Millisecond, Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	c, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"), WithHTTPClient(hc), WithInstrumentation(reg))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = c.Zone.List(t.Context(), ListOpts{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
	checkMetrics(t, reg, map[string]float64{
		"poweradmin_api_in_flight_requests":                                       0,
		"poweradmin_api_requests_total api_endpoint=/zones code=error method=get": 1,
		"poweradmin_api_request_duration_seconds method=get":                      1,
		"poweradmin_api_transport_errors_total method=get reason=timeout":         1,
	})
}

func BenchmarkInstrumentation(b *testing.B) {
	for _, mode := range []string{"disabled", "enabled"} {
		b.Run(mode, func(b *testing.B) {
			hc := &http.Client{Transport: metricsTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
			})}
			opts := []Option{WithBaseURL("https://example.org"), WithAPIKey("key"), WithHTTPClient(hc)}
			if mode == "enabled" {
				opts = append(opts, WithInstrumentation(prometheus.NewRegistry()))
			}
			c, err := NewClient(opts...)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := c.Record.Delete(b.Context(), 42, "opaque-id"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestInstrumentationInvalidClient(t *testing.T) {
	for _, opt := range []Option{WithHTTPClient(nil), WithAPIVersion("%invalid")} {
		reg := prometheus.NewRegistry()
		if _, err := NewClient(WithBaseURL("https://example.org"), WithAPIKey("key"), WithInstrumentation(reg), opt); err == nil {
			t.Fatal("expected invalid client configuration to fail")
		}
		checkMetrics(t, reg, nil)
	}
}
