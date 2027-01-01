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
	"strings"
	"unicode/utf8"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// ErrBulkDryRunUnsupported means the capability check failed to establish
// support for dry_run. The SDK did not send the requested operations.
var ErrBulkDryRunUnsupported = errors.New("poweradmin: bulk dry run support could not be verified")

// ErrBulkDryRunUnconfirmed means the server did not confirm dry_run after
// receiving the batch. Check both zones for writes before retrying.
var ErrBulkDryRunUnconfirmed = errors.New("poweradmin: dry run unconfirmed, records may have changed")

// BulkDryRun asks Poweradmin to validate a batch without persisting it.
// Counts describe planned operations. The PowerDNS API backend cannot
// simulate every interaction between operations or every backend check.
//
// Older servers silently execute requests containing dry_run. Each call
// first probes the same zone with an incomplete operation and requires
// explicit support. Neither request follows redirects or uses SDK retries.
// All replicas must support dry_run during the call.
// See [ErrBulkDryRunUnsupported] and [ErrBulkDryRunUnconfirmed].
func (r *RecordClient) BulkDryRun(ctx context.Context, zoneID int, ops []BulkRecordOperationWithOptions, opts BulkRecordsOpts) (*BulkRecordsReport, *Response, error) {
	return r.bulkWithResult(ctx, zoneID, ops, opts, true)
}

// Accept only the JSON boolean. Older responses can omit this field.
func (d bulkReportData) isDryRun() bool {
	return string(d.DryRun) == "true"
}

// The probe must never carry an ID or record data. Reuse the first action
// so scoped keys need no extra permissions, and keep the required reason.
func (r *RecordClient) previewBulk(ctx context.Context, zoneID int, ops []schema.BulkRecordOperationWithOptions, opts BulkRecordsOpts, data *bulkReportData) (*Response, error) {
	if len(ops) == 0 {
		return nil, errors.New("poweradmin: bulk dry run requires at least one operation")
	}

	// A redirect or a retry can send the batch to an unchecked server.
	// Keep the caller's transport and the shared client's policy intact.
	c := *r.client
	hc := *c.httpClient
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.httpClient = &hc
	c.retry = nil

	path := fmt.Sprintf("zones/%d/records/bulk", zoneID)
	probe := schema.BulkRecordOperationWithOptions{BulkRecordOperation: schema.BulkRecordOperation{Action: ops[0].Action}}
	req := bulkRequest{Operations: []schema.BulkRecordOperationWithOptions{probe}, Comment: opts.Comment, DryRun: true}
	resp, body, err := postDryRun(ctx, &c, path, req)
	if err != nil {
		return resp, fmt.Errorf("poweradmin: bulk dry run check: %w", err)
	}
	if resp.StatusCode != http.StatusBadRequest || rejectedBeforeBulk(resp.StatusCode, body) {
		if resp.StatusCode >= 300 {
			return resp, fmt.Errorf("poweradmin: bulk dry run check: %w", newAPIError(resp.StatusCode, body))
		}
		return resp, ErrBulkDryRunUnsupported
	}
	var check bulkReportData
	if !decodeDryRun(body, false, &check) || !check.validFailure(1) || len(check.Warnings) != 0 {
		return resp, ErrBulkDryRunUnsupported
	}

	req.Operations = ops
	resp, body, err = postDryRun(ctx, &c, path, req)
	if err != nil {
		return resp, fmt.Errorf("%w: %w", ErrBulkDryRunUnconfirmed, err)
	}
	if resp.StatusCode == http.StatusOK && decodeDryRun(body, true, data) {
		return resp, nil
	}
	api := newAPIError(resp.StatusCode, body)
	if resp.StatusCode >= 400 && decodeDryRun(body, false, data) && data.validFailure(len(ops)) {
		return resp, api
	}
	if rejectedBeforeBulk(resp.StatusCode, body) {
		return resp, api
	}
	return resp, fmt.Errorf("%w: %w", ErrBulkDryRunUnconfirmed, api)
}

// Inspect the original envelope before the regular API error decoder
// discards success and collapses duplicate fields.
func postDryRun(ctx context.Context, c *Client, path string, req bulkRequest) (*Response, []byte, error) {
	resp, err := c.do(ctx, http.MethodPost, path, req)
	if err != nil {
		return nil, nil, err
	}
	body, err := io.ReadAll(resp.Body)
	return resp, body, errors.Join(err, resp.Body.Close())
}

func (d bulkReportData) validFailure(total int) bool {
	report, err := d.report()
	return err == nil && report.TotalOperations == total && report.Failed == 1 && len(report.Errors) == 1
}

func decodeDryRun(body []byte, success bool, data *bulkReportData) bool {
	var env struct {
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
		Error   json.RawMessage `json:"error"`
	}
	return decodeDryRunObject(body, &env) && env.Success != nil && *env.Success == success &&
		(!success || len(env.Error) == 0 || string(env.Error) == "null") &&
		decodeDryRunObject(env.Data, data) && data.isDryRun()
}

// A structured client rejection can precede batch processing. Missing
// diagnostics on a server error, redirect or malformed reply prove nothing.
func rejectedBeforeBulk(status int, body []byte) bool {
	switch status {
	case 400, 401, 403, 404, 405, 413, 415, 422, 429:
		var env struct {
			Success *bool           `json:"success"`
			Data    json.RawMessage `json:"data"`
			Message string          `json:"message"`
		}
		return decodeDryRunObject(body, &env) && env.Success != nil && !*env.Success &&
			strings.TrimSpace(env.Message) != "" && string(env.Data) == "null"
	}
	return false
}

// encoding/json normally accepts duplicate keys and case-insensitive
// aliases. Require unambiguous lowercase ASCII keys in the envelope and report.
func decodeDryRunObject(raw []byte, dst any) bool {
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
