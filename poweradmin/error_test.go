// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAPIErrorMessage(t *testing.T) {
	tests := []struct {
		name string
		err  *APIError
		want string
	}{
		{
			name: "without details",
			err:  &APIError{StatusCode: 404, Message: "not found"},
			want: "poweradmin: HTTP 404: not found",
		},
		{
			name: "with details",
			err:  &APIError{StatusCode: 422, Message: "invalid", Details: "bad name"},
			want: "poweradmin: HTTP 422: invalid (bad name)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsNotFound(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain 404", &APIError{StatusCode: 404}, true},
		{"plain 500", &APIError{StatusCode: 500}, false},
		{"wrapped 404", fmt.Errorf("wrap: %w", &APIError{StatusCode: 404}), true},
		{"non-api error", errors.New("oops"), false},
		{"string fallback HTTP 404", errors.New("got HTTP 404 oops"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsNotFound(tt.err); got != tt.want {
				t.Errorf("IsNotFound(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestNewAPIError(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantMessage string
		wantDetails string
	}{
		{
			name:        "poweradmin v2 error envelope",
			body:        `{"success":false,"message":"Zone already exists","data":null}`,
			wantMessage: "Zone already exists",
		},
		{
			name:        "error object takes precedence",
			body:        `{"success":false,"message":"Request failed","error":{"message":"Invalid name","details":"label too long"}}`,
			wantMessage: "Invalid name",
			wantDetails: "label too long",
		},
		{
			name:        "non-JSON body from proxy",
			body:        "<html>502 Bad Gateway</html>\n",
			wantMessage: "<html>502 Bad Gateway</html>",
		},
		{
			name:        "envelope without any message",
			body:        `{"success":false}`,
			wantMessage: `{"success":false}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newAPIError(409, []byte(tt.body))
			if got.StatusCode != 409 {
				t.Errorf("StatusCode = %d, want 409", got.StatusCode)
			}
			if got.Message != tt.wantMessage {
				t.Errorf("Message = %q, want %q", got.Message, tt.wantMessage)
			}
			if got.Details != tt.wantDetails {
				t.Errorf("Details = %q, want %q", got.Details, tt.wantDetails)
			}
		})
	}
}

func TestIsConflict(t *testing.T) {
	if !IsConflict(&APIError{StatusCode: 409, Message: "conflict"}) {
		t.Error("IsConflict(409) = false, want true")
	}
	if IsConflict(&APIError{StatusCode: 404, Message: "not found"}) {
		t.Error("IsConflict(404) = true, want false")
	}
	if !IsConflict(fmt.Errorf("wrapped: %w", &APIError{StatusCode: 409})) {
		t.Error("IsConflict(wrapped 409) = false, want true")
	}
	if IsConflict(nil) {
		t.Error("IsConflict(nil) = true, want false")
	}
	if IsConflict(errors.New("boom")) {
		t.Error("IsConflict(plain error) = true, want false")
	}
}

func TestBulkErrorData(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"message":"Bulk operations failed","data":{"errors":["Operation 1: invalid content"],"failed":1}}`))
	})
	result, resp, err := client.Record.Bulk(t.Context(), 5, []BulkRecordOperation{{Action: "delete", RecordID: "42"}})
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok || result != nil || resp == nil || apiErr.StatusCode != 400 {
		t.Fatalf("unexpected bulk response: %v", err)
	}
	var data struct {
		Errors []string
		Failed int
	}
	if err := json.Unmarshal(apiErr.Data(), &data); err != nil {
		t.Fatal(err)
	}
	if data.Failed != 1 || len(data.Errors) != 1 || data.Errors[0] != "Operation 1: invalid content" {
		t.Fatalf("data = %+v", data)
	}
	if err.Error() != "poweradmin: HTTP 400: Bulk operations failed" {
		t.Fatal(err)
	}
}
func TestAPIErrorData(t *testing.T) {
	for _, body := range []string{`{"success":false}`, `{"data":null}`, "plain text"} {
		if e := newAPIError(500, []byte(body)); e.Data() != nil {
			t.Errorf("unexpected data for %s", body)
		}
	}
	for _, body := range []string{`{"data":["private"]}`, `{"error":{"message":"denied","details":"reason"},"data":["private"]}`} {
		e := newAPIError(403, []byte(body))
		if strings.Contains(e.Error(), "private") || string(e.Data()) != `["private"]` {
			t.Errorf("unexpected error: %v", e)
		}
	}
}
