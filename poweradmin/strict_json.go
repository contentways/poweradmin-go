// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// encoding/json normally accepts duplicate keys and case-insensitive
// aliases. Require unambiguous lowercase ASCII keys for security-sensitive responses.
func decodeUniqueObject(raw []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || seen[key] {
			return false
		}
		for _, ch := range key {
			if ch > 127 || (ch >= 'A' && ch <= 'Z') {
				return false
			}
		}
		seen[key] = true
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return false
		}
	}
	// Unmarshal also checks the closing delimiter and rejects trailing data.
	return utf8.Valid(raw) && json.Unmarshal(raw, dst) == nil
}

// strictResult opts new endpoints into envelope validation before encoding/json
// can collapse duplicate fields. Dynamic audit snapshots remain opaque.
type strictResult struct{ dst any }

// checkedResult also requires an unambiguous failure envelope on HTTP errors.
type checkedResult strictResult

func validEnvelope(body []byte, rejectPreview bool) bool {
	var fields map[string]json.RawMessage
	if !decodeUniqueObject(body, &fields) {
		return false
	}
	if string(fields["success"]) != "true" {
		return true // Preserve API errors for the regular error decoder.
	}
	if rejectPreview && (fields["dry_run"] != nil || fields["changes"] != nil) {
		return false
	}
	if e := fields["error"]; e != nil && string(e) != "null" {
		return false
	}
	if page := fields["pagination"]; page != nil && string(page) != "null" {
		var p map[string]json.RawMessage
		if !decodeUniqueObject(page, &p) {
			return false
		}
		for _, k := range []string{"current_page", "last_page", "per_page", "total"} {
			if p[k] == nil || string(p[k]) == "null" {
				return false
			}
		}
	}
	return true
}

// Validate before newAPIError collapses duplicate data or success keys.
func newCheckedAPIError(status int, body []byte) *APIError {
	var env struct {
		Success *bool `json:"success"`
	}
	if !decodeUniqueObject(body, &env) || env.Success == nil || *env.Success {
		return &APIError{StatusCode: status, Message: "invalid error response", invalidData: true}
	}
	return newAPIError(status, body)
}
