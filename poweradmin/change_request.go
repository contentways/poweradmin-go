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
	"strconv"
	"unicode/utf8"
)

// ChangeRequestClient files and reviews proposed changes. Poweradmin returns
// 404 when approval is disabled. Mutations never use SDK retries or redirects.
type ChangeRequestClient struct{ client *Client }

// ChangeRequestListOptions filters requests visible to the caller. Only Page
// and PerPage are supported from ListOptions. Status defaults to pending.
type ChangeRequestListOptions struct {
	ListOptions
	ZoneID int
	Status ChangeStatus
}

func (o ChangeRequestListOptions) query() (url.Values, error) {
	if o.Query != "" || o.Sort != "" || o.ZoneID < 0 || o.Page < 0 || o.PerPage < 0 || o.PerPage > 10000 || o.Page > 1 && o.PerPage == 0 {
		return nil, errors.New("poweradmin: invalid change request filters or pagination")
	}
	v := o.values()
	if o.ZoneID != 0 {
		v.Set("zone_id", strconv.Itoa(o.ZoneID))
	}
	if o.Status != "" {
		if o.Status != ChangeStatusAll && !o.Status.valid() {
			return nil, errors.New("poweradmin: invalid change request status")
		}
		v.Set("status", string(o.Status))
	}
	return v, nil
}

// List retrieves one page, newest first. Without PerPage the server returns
// up to 10000 entries and includes pagination only when the list is truncated.
func (c *ChangeRequestClient) List(ctx context.Context, opts ChangeRequestListOptions) ([]*ChangeRequest, *Response, error) {
	return c.list(ctx, opts, make(map[int]bool))
}

func (c *ChangeRequestClient) list(ctx context.Context, opts ChangeRequestListOptions, seen map[int]bool) ([]*ChangeRequest, *Response, error) {
	v, err := opts.query()
	if err != nil {
		return nil, nil, err
	}
	var data changeRequestEnvelope
	resp, err := c.client.get(ctx, appendQuery("change-requests", v), checkedResult{&data})
	if err != nil {
		return nil, resp, err
	}
	if resp.StatusCode != http.StatusOK || !opts.validPage(resp.Meta.Pagination, len(data.Requests)) {
		return nil, resp, errChangeRequest
	}
	requests, err := decodeChangeRequests(data.Requests, seen)
	if err != nil {
		return nil, resp, err
	}
	status := opts.Status
	if status == "" {
		status = ChangeStatusPending
	}
	for _, req := range requests {
		if opts.ZoneID != 0 && req.ZoneID != opts.ZoneID || status != ChangeStatusAll && req.Status != status {
			return nil, resp, fmt.Errorf("%w: change requests", ErrFilterMismatch)
		}
	}
	return requests, resp, nil
}

func (o ChangeRequestListOptions) validPage(page *Pagination, n int) bool {
	if page == nil {
		return o.PerPage == 0 && n <= 10000
	}
	size := o.PerPage
	if size == 0 {
		size = 10000
	}
	if page.Page != max(o.Page, 1) || page.PerPage != size || page.Total < 0 || page.LastPage != 1+(max(page.Total, 1)-1)/size {
		return false
	}
	if page.Page > page.LastPage {
		return n == 0
	}
	return n == min(size, page.Total-(page.Page-1)*size)
}

// All collects matching requests starting at page one. Use ChangeStatusAll
// to include decided and failed requests as well as pending ones.
func (c *ChangeRequestClient) All(ctx context.Context, opts ChangeRequestListOptions) ([]*ChangeRequest, error) {
	if opts.Page < 0 || opts.PerPage < 0 {
		return nil, errors.New("poweradmin: invalid change request pagination")
	}
	seen := make(map[int]bool)
	return collectPages(&opts.ListOptions, func() ([]*ChangeRequest, *Response, error) { return c.list(ctx, opts, seen) })
}

// GetByID returns the request and its review diagnostics. A deletion snapshot
// can contain a complete BIND zone file and should be treated as sensitive.
func (c *ChangeRequestClient) GetByID(ctx context.Context, id int) (*ChangeRequestDetails, *Response, error) {
	if id <= 0 {
		return nil, nil, errChangeRequestID
	}
	var data struct {
		Request            json.RawMessage `json:"change_request"`
		Snapshot           json.RawMessage `json:"snapshot"`
		StaleActions       []*int          `json:"stale_actions"`
		BaseSerialMismatch *bool           `json:"base_serial_mismatch"`
	}
	resp, err := c.client.get(ctx, fmt.Sprintf("change-requests/%d", id), checkedResult{&data})
	if err != nil {
		return nil, resp, err
	}
	req, err := decodeChangeRequest(data.Request)
	if err != nil || resp.StatusCode != http.StatusOK || req.ID != id || data.StaleActions == nil || data.BaseSerialMismatch == nil {
		return nil, resp, errChangeRequest
	}
	details := &ChangeRequestDetails{ChangeRequest: *req, BaseSerialMismatch: *data.BaseSerialMismatch, StaleActions: make([]int, len(data.StaleActions))}
	if json.Unmarshal(data.Snapshot, &details.Snapshot) != nil {
		return nil, resp, errChangeRequest
	}
	seen := make(map[int]bool)
	for i, index := range data.StaleActions {
		if index == nil || *index < 0 || *index >= len(req.Actions) || seen[*index] {
			return nil, resp, errChangeRequest
		}
		seen[*index] = true
		details.StaleActions[i] = *index
	}
	return details, resp, nil
}

// Create files changes for review without modifying the zone. Adds and
// deletes file separately, edits together. On failure, check
// [APIError.ChangeRequestDetails] for requests that already exist.
func (c *ChangeRequestClient) Create(ctx context.Context, zoneID int, opts ChangeRequestCreateOpts) ([]*ChangeRequest, *Response, error) {
	if zoneID <= 0 {
		return nil, nil, errors.New("poweradmin: a positive zone ID is required")
	}
	count, err := opts.validate()
	if err != nil {
		return nil, nil, err
	}
	var data changeRequestEnvelope
	resp, err := c.client.withoutReplay().post(ctx, fmt.Sprintf("zones/%d/change-requests", zoneID), opts, checkedResult{&data})
	if err != nil {
		return nil, resp, checkChangeDiagnostics(err, func(d *ChangeRequestDiagnostics) bool {
			return d.ChangeRequests != nil && len(d.ChangeRequests) < count && opts.matches(zoneID, d.ChangeRequests)
		})
	}
	if resp.StatusCode != http.StatusCreated || len(data.Requests) != count {
		return nil, resp, errChangeRequest
	}
	requests, err := decodeChangeRequests(data.Requests, make(map[int]bool))
	if err != nil {
		return nil, resp, err
	}
	if !sameChangeRequest(data.Request, data.Requests[0]) || !opts.matches(zoneID, requests) {
		return nil, resp, errChangeRequest
	}
	return requests, resp, nil
}

// Approve applies a pending or failed request. Recheck the request after an
// uncertain outcome before attempting to apply it again.
func (c *ChangeRequestClient) Approve(ctx context.Context, id int, comment string) (*ChangeRequest, *Response, error) {
	return c.decide(ctx, fmt.Sprintf("change-requests/%d/approve", id), id, comment, ChangeStatusApproved)
}

// Reject declines a request without applying it.
func (c *ChangeRequestClient) Reject(ctx context.Context, id int, comment string) (*ChangeRequest, *Response, error) {
	return c.decide(ctx, fmt.Sprintf("change-requests/%d/reject", id), id, comment, ChangeStatusRejected)
}

// Cancel withdraws the caller's own pending request.
func (c *ChangeRequestClient) Cancel(ctx context.Context, id int) (*ChangeRequest, *Response, error) {
	return c.decide(ctx, fmt.Sprintf("change-requests/%d", id), id, "", ChangeStatusCancelled)
}

func (c *ChangeRequestClient) decide(ctx context.Context, path string, id int, comment string, status ChangeStatus) (*ChangeRequest, *Response, error) {
	if id <= 0 {
		return nil, nil, errChangeRequestID
	}
	if !utf8.ValidString(comment) {
		return nil, nil, errors.New("poweradmin: invalid review comment")
	}
	var data changeRequestEnvelope
	client := c.client.withoutReplay()
	var resp *Response
	var err error
	if status == ChangeStatusCancelled {
		resp, err = client.deleteWithBody(ctx, path, nil, checkedResult{&data})
	} else {
		body := struct {
			Comment string `json:"comment,omitempty"`
		}{comment}
		resp, err = client.post(ctx, path, body, checkedResult{&data})
	}
	if err != nil {
		return nil, resp, checkChangeDiagnostics(err, func(d *ChangeRequestDiagnostics) bool {
			return d.ChangeRequest != nil && d.ChangeRequest.ID == id
		})
	}
	request, err := decodeChangeRequest(data.Request)
	if err != nil || resp.StatusCode != http.StatusOK || request.ID != id || request.Status != status || !request.confirmed() {
		return nil, resp, errChangeRequest
	}
	return request, resp, nil
}
