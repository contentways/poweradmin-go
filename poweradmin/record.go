// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"fmt"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// Record represents a DNS record in Poweradmin.
type Record struct {
	ID       string
	ZoneID   int
	Name     string
	Type     string
	Content  string
	TTL      int
	Priority int
	Disabled bool
	Auth     bool // authoritative flag (managed by PowerDNS)

	// PTRCreated reports whether [RecordCreateOpts.CreatePTR] created a PTR
	// record; only set on the result of [RecordClient.CreateWithResult]
	// (Poweradmin 4.5+).
	PTRCreated bool
	// PTRUpdated reports whether [RecordUpdateOpts.UpdatePTR] updated the
	// matching PTR record; only set on the result of [RecordClient.Update]
	// (Poweradmin 4.5+).
	PTRUpdated bool
}

// RecordCreateOpts configures a record creation request.
type RecordCreateOpts struct {
	Name      string
	Type      string
	Content   string
	TTL       int
	Priority  int
	Disabled  bool
	CreatePTR bool
}

// RecordUpdateOpts configures a record update request.
// Only non-nil fields are sent; omitted fields keep their current value.
type RecordUpdateOpts struct {
	Name     *string
	Type     *string
	Content  *string
	TTL      *int
	Priority *int
	Disabled *bool
	// UpdatePTR keeps the matching PTR record in sync with an A or AAAA
	// record (Poweradmin 4.5+); see [Record.PTRUpdated].
	UpdatePTR bool
}

// BulkRecordsOpts configures a bulk records request.
type BulkRecordsOpts struct {
	// Comment is the reason for the change, recorded in the change log
	// (Poweradmin 4.5+). Servers with logging.require_change_comment refuse
	// a bulk request without it with 400.
	Comment string
}

// BulkRecordOperation represents a single operation in a bulk records request.
// Action is one of "create", "update", "delete". RecordID is required for
// update/delete; Name/Type/Content are required for create.
type BulkRecordOperation struct {
	Action   string
	RecordID string
	Name     string
	Type     string
	Content  string
	TTL      int
	Priority int
	Disabled bool
	// Set these flags to send a zero value explicitly. Otherwise zero values
	// are omitted so a partial update leaves the corresponding fields alone.
	SetTTL, SetPriority, SetDisabled bool
}

// BulkRecordsResult is the outcome of a bulk records call. The API reports
// per-action counts rather than a single success/failure tally.
type BulkRecordsResult struct {
	Created int
	Updated int
	Deleted int
	Failed  int
	Errors  []string
}

// RecordClient provides access to the record-related Poweradmin API endpoints.
type RecordClient struct {
	client *Client
}

// GetByID returns a single [Record] by zone and record ID.
func (r *RecordClient) GetByID(ctx context.Context, zoneID int, recordID string) (*Record, *Response, error) {
	rec, resp, err := r.GetByIDWithComment(ctx, zoneID, recordID)
	if err != nil {
		return nil, resp, err
	}
	return &rec.Record, resp, nil
}

// RecordListOpts adds a record-type filter on top of the standard pagination options.
type RecordListOpts struct {
	ListOpts
	Type string // optional record-type filter (e.g. "A", "MX")
}

// List returns one page of [Record]s for the given zone.
// Use [RecordListOpts] with Type set to filter by record type.
func (r *RecordClient) List(ctx context.Context, zoneID int, opts RecordListOpts) ([]*Record, *Response, error) {
	return r.ListWithOptions(ctx, zoneID, RecordListOptions{ListOptions: opts.options(), Type: opts.Type})
}

// All returns all [Record]s in a zone across all pages.
func (r *RecordClient) All(ctx context.Context, zoneID int) ([]*Record, error) {
	return r.AllWithOptions(ctx, zoneID, RecordListOptions{})
}

// Create creates a new [Record] in the given zone and returns the new ID.
func (r *RecordClient) Create(ctx context.Context, zoneID int, opts RecordCreateOpts) (string, *Response, error) {
	rec, resp, err := r.CreateWithResult(ctx, zoneID, opts)
	if err != nil {
		return "", resp, err
	}
	return rec.ID, resp, nil
}

// CreateWithResult creates a new [Record] like [RecordClient.Create] and
// returns the stored record, including [Record.PTRCreated].
func (r *RecordClient) CreateWithResult(ctx context.Context, zoneID int, opts RecordCreateOpts) (*Record, *Response, error) {
	rec, resp, err := r.CreateWithComment(ctx, zoneID, opts, "")
	if err != nil {
		return nil, resp, err
	}
	return &rec.Record, resp, nil
}

// Update updates an existing [Record] and returns the updated state.
func (r *RecordClient) Update(ctx context.Context, zoneID int, recordID string, opts RecordUpdateOpts) (*Record, *Response, error) {
	rec, resp, err := r.UpdateWithComment(ctx, zoneID, recordID, opts, nil)
	if err != nil {
		return nil, resp, err
	}
	return &rec.Record, resp, nil
}

// Delete deletes the [Record] with the given ID.
func (r *RecordClient) Delete(ctx context.Context, zoneID int, recordID string) (*Response, error) {
	return r.client.delete(ctx, fmt.Sprintf("zones/%d/records/%s", zoneID, recordID))
}

// Bulk executes multiple record operations against the given zone.
// Local SQL transactions roll back on failure. With the PowerDNS API backend,
// earlier writes may persist. Use [RecordClient.BulkWithResult] for warnings.
func (r *RecordClient) Bulk(ctx context.Context, zoneID int, ops []BulkRecordOperation) (*BulkRecordsResult, *Response, error) {
	return r.BulkWithOpts(ctx, zoneID, ops, BulkRecordsOpts{})
}

// BulkWithOpts is [RecordClient.Bulk] with a change comment; see [BulkRecordsOpts].
func (r *RecordClient) BulkWithOpts(ctx context.Context, zoneID int, ops []BulkRecordOperation, opts BulkRecordsOpts) (*BulkRecordsResult, *Response, error) {
	operations := make([]schema.BulkRecordOperationWithOptions, len(ops))
	for i, op := range ops {
		operations[i] = op.toSchema(nil, false)
	}
	return r.bulk(ctx, zoneID, operations, opts)
}

func (op BulkRecordOperation) toSchema(comment *string, createPTR bool) schema.BulkRecordOperationWithOptions {
	return schema.BulkRecordOperationWithOptions{
		Comment:   comment,
		CreatePTR: createPTR,
		BulkRecordOperation: schema.BulkRecordOperation{
			Action:      op.Action,
			ID:          op.RecordID,
			SetTTL:      op.SetTTL,
			SetPriority: op.SetPriority,
			SetDisabled: op.SetDisabled,
			Name:        op.Name,
			Type:        op.Type,
			Content:     op.Content,
			TTL:         op.TTL,
			Priority:    op.Priority,
			Disabled:    op.Disabled,
		},
	}
}

func (r *RecordClient) bulk(ctx context.Context, zoneID int, ops []schema.BulkRecordOperationWithOptions, opts BulkRecordsOpts) (*BulkRecordsResult, *Response, error) {
	var result schema.BulkRecordsResponse
	resp, err := r.postBulk(ctx, zoneID, ops, opts, &result)
	if err != nil {
		return nil, resp, err
	}
	return &BulkRecordsResult{
		Created: result.Created,
		Updated: result.Updated,
		Deleted: result.Deleted,
		Failed:  result.Failed,
		Errors:  result.Errors,
	}, resp, nil
}
