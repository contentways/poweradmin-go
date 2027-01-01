// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// APIKey contains public metadata only. A nil AllowedOperations or empty
// ZoneIDs means that dimension is unrestricted, subject to the owner's
// permissions, read-only flag and permission template.
type APIKey struct {
	ID                   int        `json:"id"`
	Name                 string     `json:"name"`
	OwnerID              *int       `json:"owner_id"`
	CreatedAt            time.Time  `json:"created_at"`
	LastUsedAt           *time.Time `json:"last_used_at"`
	ExpiresAt            *time.Time `json:"expires_at"`
	Disabled             bool       `json:"disabled"`
	ReadOnly             bool       `json:"read_only"`
	AllowedOperations    []string   `json:"allowed_operations"`
	ZoneIDs              []int      `json:"zone_ids"`
	PermissionTemplateID *int       `json:"permission_template_id"`
	Status               string     `json:"status"`
}

// APIKeySecret protects a newly issued credential from accidental logging.
type APIKeySecret struct{ value string }

// Reveal returns the credential for authentication or secure storage.
func (s APIKeySecret) Reveal() string { return s.value }

// Format redacts the credential for all fmt verbs.
func (APIKeySecret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[REDACTED]")) }

// APIKeyCreateResult includes the one-time credential. Store it securely
// before discarding the result. JSON encoding excludes SecretKey.
type APIKeyCreateResult struct {
	APIKey
	SecretKey APIKeySecret `json:"-"`
}

// APIKeyClient manages credentials over HTTPS. Lifecycle requests do not
// follow redirects or use SDK retries. Responses expose only HTTP status
// and API errors retain the status but omit server-supplied content.
type APIKeyClient struct{ client *Client }

func (a *APIKeyClient) secureClient() (*Client, error) {
	u, err := url.Parse(a.client.baseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("poweradmin: API key management requires an HTTPS base URL without user info, query or fragment")
	}
	c := a.client.withoutReplay()
	c.debugWriter = nil
	return c, nil
}

// Proxies and transports may echo credentials in errors, headers or URLs.
// Never return the original request, response body or transport error.
func apiKeyResponse(resp *Response, err error, want int) (*Response, error) {
	if resp != nil {
		status := resp.StatusCode
		resp = &Response{Response: &http.Response{
			StatusCode: status,
			Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Body:       http.NoBody,
		}}
	}
	if err != nil {
		if api, ok := errors.AsType[*APIError](err); ok {
			return resp, &APIError{StatusCode: api.StatusCode, Message: "API key request failed"}
		}
		if errors.Is(err, context.Canceled) {
			return resp, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return resp, context.DeadlineExceeded
		}
		return resp, errors.New("poweradmin: API key request failed")
	}
	if resp == nil || resp.StatusCode != want {
		return resp, errors.New("poweradmin: unexpected API key response status")
	}
	return resp, nil
}

// ErrAPIKeyScopeUnknown means a lifecycle response contains metadata
// outside the supported contract. Inspect the key before retrying a write.
// No credential or potentially incomplete scope is returned.
var ErrAPIKeyScopeUnknown = errors.New("poweradmin: cannot verify API key scope")

var errAPIKeyMetadata = errors.New("poweradmin: invalid API key metadata")

// Keep missing restrictions distinct from explicit null or false. A
// partial response must not make a scoped credential look unrestricted.
func decodeAPIKey(raw json.RawMessage, id int) (*APIKey, error) {
	var fields map[string]json.RawMessage
	if !decodeUniqueObject(raw, &fields) {
		return nil, errAPIKeyMetadata
	}
	for _, field := range []string{"owner_id", "last_used_at", "expires_at", "allowed_operations", "permission_template_id"} {
		if fields[field] == nil {
			return nil, errAPIKeyMetadata
		}
	}
	for _, field := range []string{"disabled", "read_only"} {
		if fields[field] == nil || string(fields[field]) == "null" {
			return nil, errAPIKeyMetadata
		}
	}
	var key APIKey
	if json.Unmarshal(raw, &key) != nil || !validAPIKeyID(key.ID) || (id != 0 && key.ID != id) ||
		key.Name == "" || key.CreatedAt.IsZero() || key.ZoneIDs == nil {
		return nil, errAPIKeyMetadata
	}
	// Additional metadata could limit the credential. Do not silently drop
	// restrictions or expose unknown fields (which can include secrets).
	for field := range fields {
		switch field {
		case "id", "name", "owner_id", "created_at", "last_used_at", "expires_at", "disabled", "read_only", "allowed_operations", "zone_ids", "permission_template_id", "status", "secret_key":
		default:
			return nil, fmt.Errorf("%w (ID %d)", ErrAPIKeyScopeUnknown, key.ID)
		}
	}
	// Disabled takes precedence over expiry. The server owns the clock.
	switch key.Status {
	case "active", "disabled", "expired":
		if (key.Status == "disabled") != key.Disabled || (key.Status == "expired" && key.ExpiresAt == nil) {
			return nil, &APIKeyMismatchError{ID: key.ID}
		}
	default:
		return nil, errAPIKeyMetadata
	}
	for _, value := range []*int{key.OwnerID, key.PermissionTemplateID} {
		if value != nil && !validAPIKeyID(*value) {
			return nil, errAPIKeyMetadata
		}
	}
	for _, zoneID := range key.ZoneIDs {
		if !validAPIKeyID(zoneID) {
			return nil, errAPIKeyMetadata
		}
	}
	for _, op := range key.AllowedOperations {
		if !validAPIKeyOperation(op) {
			return nil, errAPIKeyMetadata
		}
	}
	return &key, nil
}

// List returns all manageable keys in one unpaginated response.
func (a *APIKeyClient) List(ctx context.Context) ([]*APIKey, *Response, error) {
	c, err := a.secureClient()
	if err != nil {
		return nil, nil, err
	}
	var raw []json.RawMessage
	resp, err := c.get(ctx, "api-keys", strictResult{&raw})
	resp, err = apiKeyResponse(resp, err, http.StatusOK)
	if err != nil {
		return nil, resp, err
	}
	if raw == nil {
		return nil, resp, errAPIKeyMetadata
	}
	keys := make([]*APIKey, len(raw))
	for i, item := range raw {
		key, err := decodeAPIKey(item, 0)
		if err != nil {
			return nil, resp, err
		}
		keys[i] = key
	}
	return keys, resp, nil
}

// GetByID returns metadata for a manageable key.
func (a *APIKeyClient) GetByID(ctx context.Context, id int) (*APIKey, *Response, error) {
	if !validAPIKeyID(id) {
		return nil, nil, errAPIKeyID
	}
	c, err := a.secureClient()
	if err != nil {
		return nil, nil, err
	}
	var raw json.RawMessage
	resp, err := c.get(ctx, fmt.Sprintf("api-keys/%d", id), strictResult{&raw})
	resp, err = apiKeyResponse(resp, err, http.StatusOK)
	if err != nil {
		return nil, resp, err
	}
	key, err := decodeAPIKey(raw, id)
	return key, resp, err
}

// Create provisions a key. On an uncertain outcome, check List before
// retrying. An existing key's secret cannot be retrieved again.
func (a *APIKeyClient) Create(ctx context.Context, opts APIKeyCreateOpts) (*APIKeyCreateResult, *Response, error) {
	req, err := opts.request()
	if err != nil {
		return nil, nil, err
	}
	c, err := a.secureClient()
	if err != nil {
		return nil, nil, err
	}
	var raw json.RawMessage
	resp, err := c.post(ctx, "api-keys", req, strictResult{&raw})
	resp, err = apiKeyResponse(resp, err, http.StatusCreated)
	if err != nil {
		return nil, resp, err
	}
	key, err := decodeAPIKey(raw, 0)
	if err != nil {
		return nil, resp, err
	}
	if !key.matchesRequest(req) || key.Status != "active" {
		return nil, resp, &APIKeyMismatchError{ID: key.ID}
	}
	var result struct {
		Secret string `json:"secret_key"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Secret == "" || strings.IndexFunc(result.Secret, unicode.IsControl) >= 0 || strings.IndexFunc(result.Secret, unicode.IsSpace) >= 0 {
		return nil, resp, errors.New("poweradmin: missing or invalid one-time credential")
	}
	return &APIKeyCreateResult{APIKey: *key, SecretKey: APIKeySecret{value: result.Secret}}, resp, nil
}

// Update renames, narrows or disables a key. Poweradmin rejects scope
// expansion, owner changes and re-enabling a disabled key.
func (a *APIKeyClient) Update(ctx context.Context, id int, opts APIKeyUpdateOpts) (*APIKey, *Response, error) {
	if !validAPIKeyID(id) {
		return nil, nil, errAPIKeyID
	}
	req, err := opts.request()
	if err != nil {
		return nil, nil, err
	}
	c, err := a.secureClient()
	if err != nil {
		return nil, nil, err
	}
	var raw json.RawMessage
	resp, err := c.patch(ctx, fmt.Sprintf("api-keys/%d", id), req, strictResult{&raw})
	resp, err = apiKeyResponse(resp, err, http.StatusOK)
	if err != nil {
		return nil, resp, err
	}
	key, err := decodeAPIKey(raw, id)
	if err == nil && !key.matchesRequest(req) {
		return nil, resp, &APIKeyMismatchError{ID: key.ID}
	}
	return key, resp, err
}

// Revoke permanently deletes a key.
func (a *APIKeyClient) Revoke(ctx context.Context, id int) (*Response, error) {
	if !validAPIKeyID(id) {
		return nil, errAPIKeyID
	}
	c, err := a.secureClient()
	if err != nil {
		return nil, err
	}
	resp, err := c.delete(ctx, fmt.Sprintf("api-keys/%d", id))
	return apiKeyResponse(resp, err, http.StatusNoContent)
}

// APIKeyMismatchError means the server reported success but the key state
// is inconsistent or differs from the request. Inspect ID before retrying or revoking.
type APIKeyMismatchError struct{ ID int }

func (e *APIKeyMismatchError) Error() string {
	return fmt.Sprintf("poweradmin: API key %d has unexpected metadata", e.ID)
}
