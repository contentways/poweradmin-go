// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// APIError represents an error returned by the Poweradmin API.
type APIError struct {
	StatusCode  int
	Message     string
	Details     string
	data        string
	invalidData bool // Ambiguous or unrelated diagnostics have been discarded.
}

// Data returns a copy of the JSON data from an error envelope, or nil
// when absent, null or discarded after validation. It may contain sensitive input. Avoid logging it.
func (e *APIError) Data() json.RawMessage {
	if e.data == "" {
		return nil
	}
	return json.RawMessage(e.data)
}

func (e *APIError) Error() string {
	if e.Details != "" {
		return fmt.Sprintf("poweradmin: HTTP %d: %s (%s)", e.StatusCode, e.Message, e.Details)
	}
	return fmt.Sprintf("poweradmin: HTTP %d: %s", e.StatusCode, e.Message)
}

// IsNotFound reports whether err is a 404 Not Found API error.
func IsNotFound(err error) bool {
	if err == nil {
		return false
	}
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr.StatusCode == 404
	}
	// Fallback for string-wrapped errors.
	return strings.Contains(err.Error(), "HTTP 404")
}

// newAPIError builds an [APIError] from an error response body.
//
// Poweradmin's v2 API reports errors as {"success": false, "message": "...",
// "data": null} without an "error" object. An "error" object is still honoured
// when present. If the body is not a JSON envelope at all (e.g. an HTML error
// page from a reverse proxy), the raw body is used as the message.
func newAPIError(status int, body []byte) *APIError {
	var env schema.APIResponse
	if err := json.Unmarshal(body, &env); err != nil {
		return &APIError{StatusCode: status, Message: strings.TrimSpace(string(body))}
	}
	apiErr := &APIError{StatusCode: status, Message: env.Message}
	if len(env.Data) > 0 && string(env.Data) != "null" {
		apiErr.data = string(env.Data)
	}
	if env.Error != nil && env.Error.Message != "" {
		apiErr.Message, apiErr.Details = env.Error.Message, env.Error.Details
	}
	if apiErr.Message == "" {
		if apiErr.data != "" {
			apiErr.Message = "API request failed"
		} else {
			apiErr.Message = strings.TrimSpace(string(body))
		}
	}
	return apiErr
}

// IsServiceUnavailable reports whether err is a 503 Service Unavailable API
// error, e.g. from [ServerClient.Status] when PowerDNS is not reachable.
func IsServiceUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr.StatusCode == 503
	}
	return strings.Contains(err.Error(), "HTTP 503")
}

// IsConflict reports whether err is a 409 Conflict API error, e.g. from
// [GroupClient.Delete] for a group that still owns zones or from
// [DynamicDNSClient.Update] when no matching records exist.
func IsConflict(err error) bool {
	if err == nil {
		return false
	}
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr.StatusCode == 409
	}
	return strings.Contains(err.Error(), "HTTP 409")
}
