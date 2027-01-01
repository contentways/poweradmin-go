# Client configuration and observability

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Authentication

**SDK v5.0.0** · Poweradmin 4.3.0+

Two authentication methods are supported:

```go
// API key (recommended) — sent as an Authorization: Bearer token.
poweradmin.WithAPIKey(os.Getenv("POWERADMIN_API_KEY"))

// HTTP Basic auth.
// Requires api.basic_auth_enabled = true in Poweradmin.
// Disabled by default.
poweradmin.WithBasicAuth(os.Getenv("POWERADMIN_USER"), os.Getenv("POWERADMIN_PASSWORD"))
```

## Client options

**SDK v5.0.0** · Poweradmin 4.3.0+

| Option                  | Purpose                                              |
| ----------------------- | ---------------------------------------------------- |
| `WithBaseURL`           | Base URL of the Poweradmin instance                  |
| `WithAPIKey`            | Bearer token authentication                          |
| `WithBasicAuth`         | HTTP Basic authentication                            |
| `WithAPIVersion`        | Override API version prefix (default `v2`)           |
| `WithHTTPClient`        | Inject a custom `*http.Client`                       |
| `WithTimeout`           | HTTP timeout (default 30s)                           |
| `WithRetry`             | Retry transient failures by [method](#retries)                |
| `WithRetryBackoff`      | Custom backoff strategy (defaults to exp + jitter)   |
| `WithDebugWriter`       | Log requests to an `io.Writer` (e.g. `os.Stderr`)    |
| `WithInsecure()` | Disable TLS certificate verification for isolated tests only |
| `WithInstrumentation`   | **Unreleased** · Record [Prometheus metrics](#prometheus-metrics) in a supplied registry |

Use a trusted CA for private servers. With `WithInsecure()`, an attacker can
impersonate the server and capture credentials. Never use real keys in this mode.

## Retries

**SDK v5.0.0** · Poweradmin 4.3.0+

`WithRetry(n)` enables automatic replays on transient failures with
exponential backoff and jitter. `n` is the total number of attempts including
the first one; values below 2 disable retrying.

**Unreleased** methods disable retries and redirects for DNSSEC key imports, bulk and
RRSet dry runs, conditional writes, change request mutations, API key management, NOTIFY and
Retrieve. This also applies to HTTP 429.

Other requests retry HTTP 429. Network errors and 5xx responses are
only retried for idempotent methods (GET, PUT, DELETE): a POST or PATCH that
failed with a 502 may already have been applied by the server, and replaying
it could create a duplicate zone or record.

```go
poweradmin.WithRetry(5)
poweradmin.WithRetryBackoff(func(attempt int) time.Duration {
    return time.Duration(attempt) * time.Second
})
```

## Debug logging

**SDK v5.0.0** · Poweradmin 4.3.0+

```go
poweradmin.WithDebugWriter(os.Stderr)
```

Debug output includes request paths, status codes, durations and retry attempts.
Unreleased builds omit query strings from debug output and redact
transport failures for requests with query parameters. The original cause
remains available to `errors.Is` and `errors.As`. Avoid logging unwrapped
errors or raw request URLs, which may contain names, email addresses or DNS data.

## Prometheus metrics

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

Pass a `prometheus.Registerer` to enable client metrics. For example, use
`prometheus` and `prometheus/promhttp` from `github.com/prometheus/client_golang`
to expose a private registry on your application's HTTP mux.

```go
reg := prometheus.NewRegistry()
client, err := poweradmin.NewClient(
    poweradmin.WithBaseURL(os.Getenv("POWERADMIN_URL")),
    poweradmin.WithAPIKey(os.Getenv("POWERADMIN_API_KEY")),
    poweradmin.WithInstrumentation(reg),
)
if err != nil {
    return err
}
mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
```

Instrumentation is off by default. The SDK never starts a server or chooses a
global registry. Clients sharing a registry aggregate their metrics. Use
`prometheus.WrapRegistererWithPrefix` to separate clients if needed.
Passing `nil` disables instrumentation. A typed nil registerer or a conflicting
registration causes `NewClient` to return an error. The SDK wraps the transport
on a shallow copy of the HTTP client, preserving the caller's transport.

| Metric | Type | Labels |
| --- | --- | --- |
| `poweradmin_api_requests_total` | Counter | `api_endpoint`, `method`, `code` |
| `poweradmin_api_request_duration_seconds` | Histogram | `method` |
| `poweradmin_api_in_flight_requests` | Gauge | None |
| `poweradmin_api_retries_total` | Counter | `method`, `reason` |
| `poweradmin_api_transport_errors_total` | Counter | `method`, `reason` |

Each HTTP round trip counts separately, including followed redirects and SDK
retries. Duration and in-flight requests cover the wait for response headers
or an error, excluding retry backoff and body decoding. A rejected redirect
records its HTTP status and stops the request. Only SDK retries increment
the retry counter, with reason `rate_limit` (429), `server_error` (5xx) or
`transport_error`.

A context canceled before the request starts produces no HTTP metrics.
Canceling a running request records `code="canceled"` without a transport
error. Other transport failures use `code="error"` and increment the error
counter with reason `timeout`, `network`, `tls` or `other`.

Methods are lowercase. Endpoint labels use fixed templates such as
`/zones/{id}/records/{record_id}`. Unknown paths and redirects outside the
configured API use `unknown`. Query parameters, identifiers, credentials
and error messages are never copied into labels.

From the repository root, run [the Prometheus example](../examples/prometheus/main.go) with
`POWERADMIN_URL` and `POWERADMIN_API_KEY` set to print a sample scrape.

```sh
go run ./examples/prometheus
```
