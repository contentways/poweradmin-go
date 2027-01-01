// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// BulkRecordOperationWithOptions adds optional fields to a [BulkRecordOperation].
type BulkRecordOperationWithOptions struct {
	BulkRecordOperation
	// Comment sets the stored record comment on create or update.
	// Use nil to omit it or a pointer to "" to clear it.
	Comment *string
	// CreatePTR asks the server to create a matching PTR on A or AAAA creation.
	CreatePTR bool
}

// BulkRecordsReport describes a successful batch or the diagnostics of a failed one.
type BulkRecordsReport struct {
	BulkRecordsResult
	TotalOperations int `json:"total_operations"`
	// Warnings contains the original server messages in order. Older
	// servers can ignore CreatePTR and omit warnings entirely.
	Warnings []string
}

// BulkWithResult executes one batch and returns server warnings, including
// failures to create companion PTRs. Created excludes companion PTRs.
// As with [RecordClient.BulkWithComments], opts.Comment is the audit reason.
// On failure the report is nil. Use [APIError.BulkReport] for diagnostics.
// Earlier writes can persist on the PowerDNS API backend. Check the records
// before retrying a failed batch or one with an invalid response.
func (r *RecordClient) BulkWithResult(ctx context.Context, zoneID int, ops []BulkRecordOperationWithOptions, opts BulkRecordsOpts) (*BulkRecordsReport, *Response, error) {
	return r.bulkWithResult(ctx, zoneID, ops, opts, false)
}

func (r *RecordClient) bulkWithResult(ctx context.Context, zoneID int, ops []BulkRecordOperationWithOptions, opts BulkRecordsOpts, dryRun bool) (*BulkRecordsReport, *Response, error) {
	operations := make([]schema.BulkRecordOperationWithOptions, len(ops))
	var created, updated, deleted int
	for i, op := range ops {
		action := strings.ToLower(op.Action)
		if err := validateBulkComment(i, action, op.Comment); err != nil {
			return nil, nil, err
		}
		if op.CreatePTR {
			typ := strings.ToUpper(strings.TrimSpace(op.Type))
			if action != "create" || (typ != "A" && typ != "AAAA") {
				return nil, nil, fmt.Errorf("poweradmin: operation %d requires an A or AAAA create for create_ptr", i)
			}
		}
		switch action {
		case "create":
			created++
		case "update":
			updated++
		case "delete":
			deleted++
		default:
			return nil, nil, fmt.Errorf("poweradmin: invalid bulk action at operation %d", i)
		}
		operations[i] = op.toSchema(op.Comment, op.CreatePTR)
	}
	var data bulkReportData
	var resp *Response
	var err error
	if dryRun {
		resp, err = r.previewBulk(ctx, zoneID, operations, opts, &data)
	} else {
		resp, err = r.postBulk(ctx, zoneID, operations, opts, &data)
	}
	if err != nil {
		return nil, resp, err
	}
	if !dryRun && data.isDryRun() {
		return nil, resp, errors.New("poweradmin: server reported a dry run for a write request")
	}
	report, err := data.report()
	if err == nil && (report.TotalOperations != len(ops) || report.Failed != 0 || len(report.Errors) > 0 ||
		report.Created != created || report.Updated != updated || report.Deleted != deleted) {
		err = errors.New("poweradmin: bulk response does not match requested operations")
	}
	if err != nil {
		if dryRun {
			err = fmt.Errorf("%w: %w", ErrBulkDryRunUnconfirmed, err)
		}
		return nil, resp, err
	}
	return report, resp, nil
}

func validateBulkComment(index int, action string, comment *string) error {
	if action == "delete" && comment != nil {
		return fmt.Errorf("poweradmin: delete operation %d cannot set a record comment", index)
	}
	return nil
}

type bulkRequest struct {
	Operations []schema.BulkRecordOperationWithOptions `json:"operations"`
	Comment    string                                  `json:"comment,omitempty"`
	DryRun     bool                                    `json:"dry_run,omitempty"`
}

func (r *RecordClient) postBulk(ctx context.Context, zoneID int, ops []schema.BulkRecordOperationWithOptions, opts BulkRecordsOpts, result any) (*Response, error) {
	req := bulkRequest{Operations: ops, Comment: opts.Comment}
	return r.client.post(ctx, fmt.Sprintf("zones/%d/records/bulk", zoneID), req, result)
}

// Pointers distinguish missing or null counters from explicit zeroes.
type bulkReportData struct {
	DryRun   json.RawMessage `json:"dry_run"`
	Total    *int            `json:"total_operations"`
	Created  *int            `json:"created"`
	Updated  *int            `json:"updated"`
	Deleted  *int            `json:"deleted"`
	Failed   *int            `json:"failed"`
	Errors   []string        `json:"errors"`
	Warnings []string        `json:"warnings"`
}

func (d bulkReportData) report() (*BulkRecordsReport, error) {
	if d.Total == nil || *d.Total <= 0 {
		return nil, errors.New("poweradmin: missing or invalid bulk operation total")
	}
	// Failed batches may stop early or roll back. Subtract to avoid overflow.
	remaining := *d.Total
	for _, count := range []*int{d.Created, d.Updated, d.Deleted, d.Failed} {
		if count == nil || *count < 0 || *count > remaining {
			return nil, errors.New("poweradmin: missing or invalid bulk counters")
		}
		remaining -= *count
	}
	// encoding/json decodes null array elements as empty strings.
	if slices.Contains(d.Warnings, "") || slices.Contains(d.Errors, "") {
		return nil, errors.New("poweradmin: invalid bulk diagnostic")
	}
	return &BulkRecordsReport{
		BulkRecordsResult: BulkRecordsResult{
			Created: *d.Created,
			Updated: *d.Updated,
			Deleted: *d.Deleted,
			Failed:  *d.Failed,
			Errors:  d.Errors,
		},
		TotalOperations: *d.Total,
		Warnings:        d.Warnings,
	}, nil
}

// BulkReport decodes diagnostics from a failed bulk request. It returns
// (nil, nil) when the server supplied no data. Counts can reflect a rollback
// or earlier operations that persisted. The original request still failed.
func (e *APIError) BulkReport() (*BulkRecordsReport, error) {
	data := e.Data()
	if data == nil {
		return nil, nil
	}
	var result bulkReportData
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("poweradmin: decode bulk error data: %w", err)
	}
	return result.report()
}
