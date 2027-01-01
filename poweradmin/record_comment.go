// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"fmt"
	"strings"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// RecordWithComment includes the stored comment when the server supplies it.
// Comment is nil for both a missing field and JSON null. PowerDNS API backends
// share the comment across all records in an RRSet.
type RecordWithComment struct {
	Record
	Comment *string
}

// Keep the original v5 Record and schema.Record layouts for positional literals.
type recordWithComment struct {
	schema.Record
	Comment *string `json:"comment"`
}

func (s recordWithComment) record() *RecordWithComment {
	return &RecordWithComment{Record: RecordFromSchema(s.Record), Comment: s.Comment}
}

type recordCommentResponse struct {
	Record recordWithComment `json:"record"`
}

// BulkRecordOperationWithComment attaches a stored comment to a create or update.
// On update, nil preserves the comment and a pointer to "" clears it.
type BulkRecordOperationWithComment struct {
	BulkRecordOperation
	Comment *string
}

// GetByIDWithComment returns the record and its stored comment.
func (r *RecordClient) GetByIDWithComment(ctx context.Context, zoneID int, recordID string) (*RecordWithComment, *Response, error) {
	var result recordCommentResponse
	resp, err := r.client.get(ctx, fmt.Sprintf("zones/%d/records/%s", zoneID, recordID), &result)
	if err != nil {
		return nil, resp, err
	}
	return result.Record.record(), resp, nil
}

type recordCreateWithCommentRequest struct {
	schema.RecordCreateRequest
	Comment string `json:"comment,omitempty"`
}

func (opts RecordCreateOpts) createRequest(comment string) recordCreateWithCommentRequest {
	return recordCreateWithCommentRequest{Comment: comment, RecordCreateRequest: schema.RecordCreateRequest{
		Name:      opts.Name,
		Type:      opts.Type,
		Content:   opts.Content,
		TTL:       opts.TTL,
		Priority:  opts.Priority,
		Disabled:  opts.Disabled,
		CreatePTR: opts.CreatePTR,
	}}
}

// CreateWithComment creates a record with an optional stored comment.
func (r *RecordClient) CreateWithComment(ctx context.Context, zoneID int, opts RecordCreateOpts, comment string) (*RecordWithComment, *Response, error) {
	req := opts.createRequest(comment)
	var result recordCommentResponse
	resp, err := r.client.post(ctx, fmt.Sprintf("zones/%d/records", zoneID), req, &result)
	if err != nil {
		return nil, resp, err
	}
	return result.Record.record(), resp, nil
}

type recordUpdateWithCommentRequest struct {
	schema.RecordUpdateRequest
	Comment *string `json:"comment,omitempty"`
}

func (opts RecordUpdateOpts) updateRequest(comment *string) recordUpdateWithCommentRequest {
	return recordUpdateWithCommentRequest{Comment: comment, RecordUpdateRequest: schema.RecordUpdateRequest{
		Name:      opts.Name,
		Type:      opts.Type,
		Content:   opts.Content,
		TTL:       opts.TTL,
		Priority:  opts.Priority,
		Disabled:  opts.Disabled,
		UpdatePTR: opts.UpdatePTR,
	}}
}

// UpdateWithComment updates a record. A nil comment leaves it unchanged.
// Pass a pointer to an empty string to clear it.
func (r *RecordClient) UpdateWithComment(ctx context.Context, zoneID int, recordID string, opts RecordUpdateOpts, comment *string) (*RecordWithComment, *Response, error) {
	req := opts.updateRequest(comment)
	var result recordCommentResponse
	resp, err := r.client.put(ctx, fmt.Sprintf("zones/%d/records/%s", zoneID, recordID), req, &result)
	if err != nil {
		return nil, resp, err
	}
	return result.Record.record(), resp, nil
}

// ListWithComments returns one page of records including their stored comments.
func (r *RecordClient) ListWithComments(ctx context.Context, zoneID int, opts RecordListOptions) ([]*RecordWithComment, *Response, error) {
	v := recordQuery(opts.ListOptions, opts.Type, opts.Name, opts.Content, opts.Comment)
	path := appendQuery(fmt.Sprintf("zones/%d/records", zoneID), v)
	var result struct {
		Records []recordWithComment `json:"records"`
	}
	resp, err := r.client.get(ctx, path, &result)
	if err != nil {
		return nil, resp, err
	}
	records := make([]*RecordWithComment, len(result.Records))
	for i, s := range result.Records {
		if err := checkRecordFilters(opts.Type, opts.Name, opts.Content, s.Type, s.Name, s.Content); err != nil {
			return nil, resp, err
		}
		if strings.TrimSpace(opts.Comment) != "" && (s.Comment == nil || !matchesSubstring(*s.Comment, opts.Comment)) {
			return nil, resp, fmt.Errorf("%w: comment", ErrFilterMismatch)
		}
		records[i] = s.record()
	}
	return records, resp, nil
}

// AllWithComments collects every matching page including stored comments.
func (r *RecordClient) AllWithComments(ctx context.Context, zoneID int, opts RecordListOptions) ([]*RecordWithComment, error) {
	return collectPages(&opts.ListOptions, func() ([]*RecordWithComment, *Response, error) { return r.ListWithComments(ctx, zoneID, opts) })
}

// BulkWithComments stores per-operation comments independently of the
// audit reason in opts.Comment. Delete operations cannot set a comment.
func (r *RecordClient) BulkWithComments(ctx context.Context, zoneID int, ops []BulkRecordOperationWithComment, opts BulkRecordsOpts) (*BulkRecordsResult, *Response, error) {
	operations := make([]schema.BulkRecordOperationWithOptions, len(ops))
	for i, op := range ops {
		if err := validateBulkComment(i, op.Action, op.Comment); err != nil {
			return nil, nil, err
		}
		operations[i] = op.toSchema(op.Comment, false)
	}
	return r.bulk(ctx, zoneID, operations, opts)
}
