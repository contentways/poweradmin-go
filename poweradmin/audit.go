// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// AuditSource identifies the channel through which a change was made.
type AuditSource string

const (
	AuditSourceWeb    AuditSource = "web"
	AuditSourceAPI    AuditSource = "api"
	AuditSourceCLI    AuditSource = "cli"
	AuditSourceDynDNS AuditSource = "dyndns"
	// AuditSourceUnknown selects historical entries with a nil Source.
	AuditSourceUnknown AuditSource = "unknown"
)

// AuditAction identifies the recorded operation.
type AuditAction string

const (
	AuditActionRecordCreate     AuditAction = "record_create"
	AuditActionRecordEdit       AuditAction = "record_edit"
	AuditActionRecordDelete     AuditAction = "record_delete"
	AuditActionZoneCreate       AuditAction = "zone_create"
	AuditActionZoneDelete       AuditAction = "zone_delete"
	AuditActionZoneMetadataEdit AuditAction = "zone_metadata_edit"
)

// AuditChange is a record or zone change. Timestamp preserves the original
// server text, which may have no time zone. BeforeState and AfterState are
// nil for absent snapshots. They may contain sensitive DNS or user data.
type AuditChange struct {
	ID           int             `json:"id"`
	Timestamp    string          `json:"timestamp"`
	Action       AuditAction     `json:"action"`
	Username     string          `json:"username"`
	UserID       *int            `json:"user_id"`
	Source       *AuditSource    `json:"source"`
	APIKeyID     *int            `json:"api_key_id"`
	LoginMethod  *string         `json:"login_method"`
	ClientIP     *string         `json:"client_ip"`
	ZoneID       *int            `json:"zone_id"`
	RecordID     *string         `json:"record_id"`
	ChangesetID  *int            `json:"changeset_id"`
	ChangeReason *string         `json:"change_reason"`
	BeforeState  json.RawMessage `json:"before_state"`
	AfterState   json.RawMessage `json:"after_state"`
}

// AuditListOptions filters the global change log. Zero values omit filters.
// Only Page and PerPage (up to 100) are supported from [ListOptions].
type AuditListOptions struct {
	ListOptions
	Source   AuditSource
	Action   AuditAction
	User     string // Username at the time of the change.
	ZoneID   int
	APIKeyID int // Also matches changes made by a key that has since been deleted.
}

func (o AuditListOptions) query() (url.Values, error) {
	if o.Query != "" || o.Sort != "" {
		return nil, errors.New("poweradmin: audit changes do not support search or sorting")
	}
	if o.Page < 0 || o.PerPage < 0 || o.PerPage > 100 || o.ZoneID < 0 || o.APIKeyID < 0 {
		return nil, errors.New("poweradmin: invalid audit pagination or ID")
	}
	v := o.values()
	switch o.Source {
	case "":
	case AuditSourceAPI, AuditSourceWeb, AuditSourceCLI, AuditSourceDynDNS, AuditSourceUnknown:
		v.Set("source", string(o.Source))
	default:
		return nil, errors.New("poweradmin: invalid audit source")
	}
	switch o.Action {
	case "":
	case AuditActionRecordCreate, AuditActionRecordEdit, AuditActionRecordDelete, AuditActionZoneCreate, AuditActionZoneDelete, AuditActionZoneMetadataEdit:
		v.Set("action", string(o.Action))
	default:
		return nil, errors.New("poweradmin: invalid audit action")
	}
	if o.User != "" {
		v.Set("user", o.User)
	}
	if o.ZoneID != 0 {
		v.Set("zone_id", strconv.Itoa(o.ZoneID))
	}
	if o.APIKeyID != 0 {
		v.Set("api_key_id", strconv.Itoa(o.APIKeyID))
	}
	return v, nil
}

func (o AuditListOptions) matches(change *AuditChange) bool {
	if o.Source == AuditSourceUnknown {
		if change.Source != nil {
			return false
		}
	} else if o.Source != "" && (change.Source == nil || *change.Source != o.Source) {
		return false
	}
	return (o.Action == "" || change.Action == o.Action) &&
		(o.User == "" || strings.EqualFold(change.Username, o.User)) &&
		(o.ZoneID == 0 || change.ZoneID != nil && *change.ZoneID == o.ZoneID) &&
		(o.APIKeyID == 0 || change.APIKeyID != nil && *change.APIKeyID == o.APIKeyID)
}

// AuditClient reads the global audit log. This requires an administrator.
// Zone-restricted keys cannot read the log, even with a zone filter.
type AuditClient struct {
	client *Client
}

// List returns one page of changes, newest first. The server defaults to 50 entries.
func (a *AuditClient) List(ctx context.Context, opts AuditListOptions) ([]*AuditChange, *Response, error) {
	return a.list(ctx, opts, make(map[int]bool))
}

func (a *AuditClient) list(ctx context.Context, opts AuditListOptions, seen map[int]bool) ([]*AuditChange, *Response, error) {
	v, err := opts.query()
	if err != nil {
		return nil, nil, err
	}
	var result struct {
		Changes []json.RawMessage `json:"changes"`
	}
	resp, err := a.client.get(ctx, appendQuery("audit/changes", v), strictResult{&result})
	if err != nil {
		return nil, resp, err
	}
	if result.Changes == nil || resp.Meta.Pagination == nil {
		return nil, resp, errors.New("poweradmin: missing audit changes or pagination")
	}
	page := resp.Meta.Pagination
	if page.Page != max(1, opts.Page) || page.PerPage < 1 || page.PerPage > 100 || page.Total < 0 || page.LastPage != 1+(max(1, page.Total)-1)/page.PerPage {
		return nil, resp, errors.New("poweradmin: inconsistent audit pagination")
	}
	// A page beyond the end is valid and must be empty.
	expected := 0
	if page.Page <= page.LastPage {
		expected = min(page.PerPage, page.Total-(page.Page-1)*page.PerPage)
	}
	if len(result.Changes) != expected {
		return nil, resp, errors.New("poweradmin: unexpected audit change count")
	}
	changes := make([]*AuditChange, len(result.Changes))
	for i, raw := range result.Changes {
		change, err := decodeAuditChange(raw)
		if err != nil {
			return nil, resp, err
		}
		if seen[change.ID] {
			return nil, resp, errors.New("poweradmin: duplicate audit change ID")
		}
		seen[change.ID] = true
		changes[i] = change
		if !opts.matches(change) {
			return nil, resp, fmt.Errorf("%w: audit changes", ErrFilterMismatch)
		}
	}
	return changes, resp, nil
}

var errAuditChange = errors.New("poweradmin: invalid or incomplete audit change")

func decodeAuditChange(raw json.RawMessage) (*AuditChange, error) {
	var fields map[string]json.RawMessage
	if !decodeUniqueObject(raw, &fields) {
		return nil, errAuditChange
	}
	// Nullable fields must be explicit, particularly source for historical rows.
	for _, k := range []string{"user_id", "source", "api_key_id", "login_method", "client_ip", "zone_id", "record_id", "changeset_id", "change_reason", "before_state", "after_state"} {
		if fields[k] == nil {
			return nil, errAuditChange
		}
	}
	var change AuditChange
	if json.Unmarshal(raw, &change) != nil || change.ID <= 0 || change.Action == "" || change.Timestamp == "" || fields["username"] == nil || string(fields["username"]) == "null" {
		return nil, errAuditChange
	}
	for _, state := range []*json.RawMessage{&change.BeforeState, &change.AfterState} {
		if string(*state) == "null" {
			*state = nil
		} else if (*state)[0] != '{' {
			return nil, errAuditChange
		}
	}
	return &change, nil
}

// All collects matching changes from page one. Offset pagination does not
// guarantee a snapshot. A changing total or duplicate ID aborts collection.
func (a *AuditClient) All(ctx context.Context, opts AuditListOptions) ([]*AuditChange, error) {
	// walkPages resets the page and otherwise defaults a negative page size.
	if _, err := opts.query(); err != nil {
		return nil, err
	}
	seen := make(map[int]bool)
	return collectPages(&opts.ListOptions, func() ([]*AuditChange, *Response, error) {
		return a.list(ctx, opts, seen)
	})
}
