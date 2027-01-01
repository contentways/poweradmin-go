// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/contentways/poweradmin-go/v5/poweradmin/internal/instrumentation"
	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	defaultAPIVersion = "v2"
	defaultTimeout    = 30 * time.Second
	userAgent         = "poweradmin-go/" + Version
)

// Client is the Poweradmin API client.
// Create one via [NewClient].
type Client struct {
	baseURL     string
	apiVersion  string
	ifMatch     string // Set only on a private copy for one conditional write.
	apiKey      string
	username    string
	password    string
	httpClient  *http.Client
	retry       *retryConfig
	debugWriter io.Writer
	registerer  prometheus.Registerer
	metrics     *instrumentation.Metrics

	// Per-resource clients
	Capabilities       CapabilitiesClient
	ChangeRequest      ChangeRequestClient
	Audit              AuditClient
	APIKey             APIKeyClient
	Zone               ZoneClient
	DNSSEC             DNSSECClient
	ZoneTemplate       ZoneTemplateClient
	Record             RecordClient
	RRSet              RRSetClient
	User               UserClient
	Group              GroupClient
	Permission         PermissionClient
	PermissionTemplate PermissionTemplateClient
	Server             ServerClient
	DynamicDNS         DynamicDNSClient
}

// NewClient creates a new Poweradmin API client.
// At minimum, [WithBaseURL] and either [WithAPIKey] or [WithBasicAuth] must be provided.
func NewClient(opts ...Option) (*Client, error) {
	c := &Client{
		apiVersion: defaultAPIVersion,
		httpClient: &http.Client{
			Timeout: defaultTimeout,
		},
	}

	for _, opt := range opts {
		opt(c)
	}

	if c.baseURL == "" {
		return nil, fmt.Errorf("poweradmin: base URL is required (use WithBaseURL)")
	}
	if _, err := url.Parse(c.baseURL); err != nil {
		return nil, fmt.Errorf("poweradmin: invalid base URL: %w", err)
	}
	if c.apiKey == "" && c.username == "" {
		return nil, fmt.Errorf("poweradmin: authentication is required (use WithAPIKey or WithBasicAuth)")
	}

	if c.httpClient == nil {
		return nil, fmt.Errorf("poweradmin: HTTP client must not be nil")
	}
	if c.registerer != nil {
		base, err := url.Parse(c.buildURL(""))
		if err != nil {
			return nil, fmt.Errorf("poweradmin: invalid API URL: %w", err)
		}
		metrics, err := instrumentation.Register(c.registerer)
		if err != nil {
			return nil, err
		}
		c.metrics = metrics
		// Keep the caller's transport and other clients using it untouched.
		hc := *c.httpClient
		hc.Transport = metrics.Transport(hc.Transport, base)
		c.httpClient = &hc
	}

	c.Capabilities = CapabilitiesClient{client: c}
	c.ChangeRequest = ChangeRequestClient{client: c}
	c.Audit = AuditClient{client: c}
	c.APIKey = APIKeyClient{client: c}
	c.Zone = ZoneClient{client: c}
	c.ZoneTemplate = ZoneTemplateClient{client: c}
	c.Record = RecordClient{client: c}
	c.RRSet = RRSetClient{client: c}
	c.User = UserClient{client: c}
	c.Group = GroupClient{client: c}
	c.Permission = PermissionClient{client: c}
	c.PermissionTemplate = PermissionTemplateClient{client: c}
	c.DNSSEC = DNSSECClient{client: c}
	c.Server = ServerClient{client: c}
	c.DynamicDNS = DynamicDNSClient{client: c}

	return c, nil
}

// withoutReplay isolates redirect and retry policy for requests whose
// bodies or effects must not be replayed, including after HTTP 429.
func (c *Client) withoutReplay() *Client {
	local := *c
	hc := *c.httpClient
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	local.httpClient = &hc
	local.retry = nil
	return &local
}

// buildURL constructs the full URL for an API endpoint path.
func (c *Client) buildURL(path string) string {
	path = strings.TrimLeft(path, "/")
	return fmt.Sprintf("%s/api/%s/%s", c.baseURL, c.apiVersion, path)
}

// A transport or redirect error can repeat the entire URL, including filters.
// Keep the cause available to errors.Is and errors.As without printing it.
type queryRequestError struct{ cause error }

func (e *queryRequestError) Unwrap() error { return e.cause }
func (e *queryRequestError) Error() string {
	switch {
	case errors.Is(e.cause, context.Canceled):
		return "poweradmin: request canceled"
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "poweradmin: request timed out"
	default:
		return "poweradmin: request failed (query redacted)"
	}
}

// do executes an HTTP request and returns the raw [http.Response] wrapped in a
// [Response]. The caller is responsible for closing the body — typically via
// the [Client.parse] helper. When retry is configured, transient failures
// (network errors, HTTP 429, 5xx) trigger replays with backoff up to the
// configured attempt limit.
func (c *Client) do(ctx context.Context, method, path string, body any) (*Response, error) {
	var reqBody []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("poweradmin: marshal request body: %w", err)
		}
		reqBody = b
	}

	reqURL := c.buildURL(path)
	logPath, _, hasQuery := strings.Cut(path, "?")
	maxAttempts := 1
	if c.retry != nil {
		maxAttempts = c.retry.maxAttempts
	}

	var retryReason string
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			delay := c.retry.backoff(attempt - 1)
			c.debugf("retry attempt %d after %s", attempt, delay)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		var rdr io.Reader
		if reqBody != nil {
			rdr = bytes.NewReader(reqBody)
		}
		req, err := http.NewRequestWithContext(ctx, method, reqURL, rdr)
		if err != nil {
			if hasQuery {
				return nil, &queryRequestError{err}
			}
			return nil, fmt.Errorf("poweradmin: create request: %w", err)
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", userAgent)
		if c.ifMatch != "" {
			req.Header.Set("If-Match", c.ifMatch)
		}

		if c.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
		} else {
			req.SetBasicAuth(c.username, c.password)
		}

		if attempt > 0 && c.metrics != nil {
			c.metrics.Retry(method, retryReason)
		}
		start := time.Now()
		httpResp, err := c.httpClient.Do(req)
		dur := time.Since(start)

		if err != nil {
			if hasQuery {
				err = &queryRequestError{err}
			}
			c.debugf("%s %s -> ERR (%s)", method, logPath, dur)
			// A non-nil response with an error means CheckRedirect refused the redirect.
			if httpResp != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			if !shouldRetryError(method) {
				return nil, err
			}
			lastErr = err
			retryReason = "transport_error"
			continue
		}

		c.debugf("%s %s -> %d (%s)", method, logPath, httpResp.StatusCode, dur)

		if shouldRetryStatus(method, httpResp.StatusCode) && attempt+1 < maxAttempts {
			if err := httpResp.Body.Close(); err != nil {
				c.debugf("failed to close response body")
			}
			lastErr = fmt.Errorf("poweradmin: HTTP %d", httpResp.StatusCode)
			retryReason = "server_error"
			if httpResp.StatusCode == http.StatusTooManyRequests {
				retryReason = "rate_limit"
			}
			continue
		}
		return &Response{Response: httpResp}, nil
	}
	return nil, lastErr
}

func (c *Client) debugf(format string, args ...any) {
	if c.debugWriter == nil {
		return
	}
	_, _ = fmt.Fprintf(c.debugWriter, "[poweradmin] "+format+"\n", args...)
}

// parse reads the response body, validates the envelope, and unmarshals the
// inner data into result. A nil result is valid for operations that return no
// data (e.g. DELETE). Envelope-level pagination is attached to
// resp.Meta.Pagination; error responses become an [APIError].
func (c *Client) parse(resp *Response, result any) error {
	defer func() {
		if err := resp.Body.Close(); err != nil {
			c.debugf("failed to close response body")
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("poweradmin: read response body: %w", err)
	}

	if resp.StatusCode == http.StatusNoContent {
		return nil
	}

	decodeFailure := newAPIError
	if checked, ok := result.(checkedResult); ok {
		decodeFailure = newCheckedAPIError
		result = strictResult(checked)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeFailure(resp.StatusCode, body)
	}

	strict, check := result.(strictResult)
	if check {
		_, matchResponse := strict.dst.(*matchData)
		if !validEnvelope(body, matchResponse) {
			return errors.New("poweradmin: ambiguous or incomplete API response")
		}
		result = strict.dst
	}
	var apiResp schema.APIResponse
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return fmt.Errorf("poweradmin: parse API response: %w", err)
	}
	if !apiResp.Success {
		return decodeFailure(resp.StatusCode, body)
	}

	if apiResp.Pagination != nil {
		resp.Meta.Pagination = &Pagination{
			Page:     apiResp.Pagination.CurrentPage,
			PerPage:  apiResp.Pagination.PerPage,
			Total:    apiResp.Pagination.Total,
			LastPage: apiResp.Pagination.LastPage,
		}
	}

	if result != nil && len(apiResp.Data) > 0 {
		if check && apiResp.Data[0] == '{' {
			if !decodeUniqueObject(apiResp.Data, result) {
				return errors.New("poweradmin: invalid response data")
			}
		} else if err := json.Unmarshal(apiResp.Data, result); err != nil {
			return fmt.Errorf("poweradmin: unmarshal response data: %w", err)
		}
	}

	return nil
}

func (c *Client) get(ctx context.Context, path string, result any) (*Response, error) {
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if err := c.parse(resp, result); err != nil {
		return resp, err
	}
	return resp, nil
}

func (c *Client) post(ctx context.Context, path string, body, result any) (*Response, error) {
	resp, err := c.do(ctx, http.MethodPost, path, body)
	if err != nil {
		return nil, err
	}
	if err := c.parse(resp, result); err != nil {
		return resp, err
	}
	return resp, nil
}

func (c *Client) put(ctx context.Context, path string, body, result any) (*Response, error) {
	resp, err := c.do(ctx, http.MethodPut, path, body)
	if err != nil {
		return nil, err
	}
	if err := c.parse(resp, result); err != nil {
		return resp, err
	}
	return resp, nil
}

func (c *Client) patch(ctx context.Context, path string, body, result any) (*Response, error) {
	resp, err := c.do(ctx, http.MethodPatch, path, body)
	if err != nil {
		return nil, err
	}
	if err := c.parse(resp, result); err != nil {
		return resp, err
	}
	return resp, nil
}

func (c *Client) delete(ctx context.Context, path string) (*Response, error) {
	return c.deleteWithBody(ctx, path, nil, nil)
}

// deleteWithBody sends a DELETE with an optional JSON body. A few endpoints
// (e.g. DELETE /v2/users/{id}) take options in the request body.
func (c *Client) deleteWithBody(ctx context.Context, path string, body, result any) (*Response, error) {
	resp, err := c.do(ctx, http.MethodDelete, path, body)
	if err != nil {
		return nil, err
	}
	if err := c.parse(resp, result); err != nil {
		return resp, err
	}
	return resp, nil
}
