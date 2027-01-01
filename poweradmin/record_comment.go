// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// RecordWithComment includes the stored comment when the server supplies it.
// Comment is nil for both a missing field and JSON null. PowerDNS API backends
// share the comment across all records in an RRSet.
type RecordWithComment struct {
	Record
	Comment *string
	// CommentPresent distinguishes an explicit null from a server that omitted the field.
	CommentPresent bool `json:"-"`
}

// Keep the original v5 Record and schema.Record layouts for positional literals.
type recordWithComment struct {
	schema.Record
	Comment optionalComment `json:"comment"`
}

type optionalComment struct {
	value   *string
	present bool
}

func (c *optionalComment) UnmarshalJSON(data []byte) error {
	c.present = true
	return json.Unmarshal(data, &c.value)
}

func (s recordWithComment) record() *RecordWithComment {
	return &RecordWithComment{Record: RecordFromSchema(s.Record), Comment: s.Comment.value, CommentPresent: s.Comment.present}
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

// ErrRecordWriteUnconfirmed means a successful HTTP response did not confirm
// the stored record. Check the zone before retrying the write.
var ErrRecordWriteUnconfirmed = errors.New("poweradmin: record write unconfirmed, check the zone before retrying")

type recordWriteResponse struct {
	Record json.RawMessage `json:"record"`
}

func (result recordWriteResponse) written(zoneID int, resp *Response, err error) (*RecordWithComment, *Response, error) {
	if err != nil {
		if resp != nil && resp.Response != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil, resp, fmt.Errorf("%w: %w", ErrRecordWriteUnconfirmed, err)
		}
		return nil, resp, err
	}
	var row recordWithComment
	var fields map[string]json.RawMessage
	if !decodeUniqueObject(result.Record, &fields) || json.Unmarshal(result.Record, &row) != nil {
		return nil, resp, ErrRecordWriteUnconfirmed
	}
	// SQL backends return positive integers. Opaque PowerDNS IDs are strings.
	if id := fields["id"]; len(id) > 0 && id[0] != '"' {
		if _, err := strconv.ParseUint(string(id), 10, 64); err != nil {
			return nil, resp, ErrRecordWriteUnconfirmed
		}
	}
	rec := row.record()
	// PowerDNS can change the ID during an update. Accept opaque IDs but
	// reject invalid path segments and a conflicting zone when supplied.
	if !validSegment(rec.ID) || strings.IndexFunc(rec.ID, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 ||
		normalizedRecordID(rec.ID) == "0" || (fields["zone_id"] != nil && rec.ZoneID != zoneID) {
		return nil, resp, ErrRecordWriteUnconfirmed
	}
	return rec, resp, nil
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
	var result recordWriteResponse
	resp, err := r.client.post(ctx, fmt.Sprintf("zones/%d/records", zoneID), req, strictResult{&result})
	return result.written(zoneID, resp, err)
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
	var result recordWriteResponse
	resp, err := r.client.put(ctx, fmt.Sprintf("zones/%d/records/%s", zoneID, recordID), req, strictResult{&result})
	return result.written(zoneID, resp, err)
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
		if strings.TrimSpace(opts.Comment) != "" && (s.Comment.value == nil || !matchesSubstring(*s.Comment.value, opts.Comment)) {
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
