// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"net/http"

	"strings"
	"unicode/utf8"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// ErrRRSetDryRunUnsupported means the SDK could not establish preview
// support. It did not send the requested RRSet.
var ErrRRSetDryRunUnsupported = errors.New("poweradmin: RRSet dry run support could not be verified")

// ErrRRSetDryRunUnconfirmed means the replacement may have reached the
// server without confirmation of dry_run. Verify the RRSet before retrying.
var ErrRRSetDryRunUnconfirmed = errors.New("poweradmin: RRSet dry run unconfirmed, records may have changed")

// RRSetChangeRecord includes the individual TTL of a stored or proposed record.
type RRSetChangeRecord struct {
	Content  string
	TTL      int
	Priority int
	Disabled bool
}

// RRSetDryRunResult preserves the server's diff, including duplicate stored
// records. A modification appears as a removal and an addition.
type RRSetDryRunResult struct {
	Added     []RRSetChangeRecord
	Removed   []RRSetChangeRecord
	Unchanged []RRSetChangeRecord
}

// DryRun previews [RRSetClient.Upsert] without persisting the replacement.
// A scoped key needs view, create and update permissions, plus delete when
// shrinking the set. PowerDNS write-time checks are skipped.
//
// All replicas must support dry_run. Older versions ignore the flag and can
// replace records. Each call checks support before sending the RRSet. Neither
// request follows redirects or uses SDK retries.
func (r *RRSetClient) DryRun(ctx context.Context, zoneID int, opts RRSetUpsertOpts) (*RRSetDryRunResult, *Response, error) {
	if zoneID <= 0 || strings.TrimSpace(opts.Type) == "" || len(opts.Records) == 0 || !validTTL(opts.TTL) || !utf8.ValidString(opts.Name) || !utf8.ValidString(opts.Type) {
		return nil, nil, errors.New("poweradmin: RRSet dry run requires a positive zone ID, type, records and valid TTL and UTF-8 names")
	}
	for _, record := range opts.Records {
		if !validPriority(record.Priority) || !utf8.ValidString(record.Content) {
			return nil, nil, errors.New("poweradmin: invalid RRSet priority or content")
		}
	}
	c := r.client.withoutReplay()
	path := fmt.Sprintf("zones/%d/rrsets", zoneID)
	if resp, err := checkRRSetDryRun(ctx, c, path); err != nil {
		return nil, resp, err
	}

	req := struct {
		schema.RRSetUpsertRequest
		DryRun bool `json:"dry_run"`
	}{opts.toSchema(), true}
	resp, body, err := doDryRun(ctx, c, http.MethodPut, path, req)
	if err != nil {
		return nil, resp, fmt.Errorf("%w: %w", ErrRRSetDryRunUnconfirmed, err)
	}
	if resp.StatusCode != http.StatusOK {
		api := newCheckedAPIError(resp.StatusCode, body)
		if rejectedBeforeWrite(resp.StatusCode, body) {
			return nil, resp, api
		}
		return nil, resp, fmt.Errorf("%w: %w", ErrRRSetDryRunUnconfirmed, api)
	}
	result := decodeRRSetDryRun(body)
	if result == nil || !result.matches(opts) {
		return nil, resp, ErrRRSetDryRunUnconfirmed
	}
	return result, resp, nil
}

// Plain RRSet support says nothing about dry_run. The preview controller
// validates dry_run before required fields. An older controller cannot
// replace anything because this probe omits name, type and records.
func checkRRSetDryRun(ctx context.Context, c *Client, path string) (*Response, error) {
	resp, body, err := doDryRun(ctx, c, http.MethodPut, path, map[string]string{"dry_run": "invalid"})
	if err != nil {
		return resp, fmt.Errorf("poweradmin: RRSet dry run check: %w", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		if resp.StatusCode >= 300 {
			return resp, fmt.Errorf("poweradmin: RRSet dry run check: %w", newCheckedAPIError(resp.StatusCode, body))
		}
		return resp, ErrRRSetDryRunUnsupported
	}
	var env struct {
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
		Message string          `json:"message"`
		Error   json.RawMessage `json:"error"`
		DryRun  json.RawMessage `json:"dry_run"`
	}
	if !decodeUniqueObject(body, &env) || env.Success == nil || *env.Success || string(env.Data) != "null" ||
		env.DryRun != nil || env.Message != "Field 'dry_run' must be a boolean" || (env.Error != nil && string(env.Error) != "null") {
		return resp, ErrRRSetDryRunUnsupported
	}
	return resp, nil
}

func decodeRRSetDryRun(body []byte) *RRSetDryRunResult {
	var env schema.APIResponse
	var data struct {
		DryRun  bool            `json:"dry_run"`
		Changes json.RawMessage `json:"changes"`
		RRSet   json.RawMessage `json:"rrset"`
	}
	var changes struct {
		Added     []json.RawMessage `json:"added"`
		Removed   []json.RawMessage `json:"removed"`
		Unchanged []json.RawMessage `json:"unchanged"`
	}
	if !decodeUniqueObject(body, &env) || !env.Success || env.Error != nil ||
		!decodeUniqueObject(env.Data, &data) || !data.DryRun || data.RRSet != nil ||
		!decodeUniqueObject(data.Changes, &changes) {
		return nil
	}
	result := &RRSetDryRunResult{
		Added:     decodeRRSetChanges(changes.Added),
		Removed:   decodeRRSetChanges(changes.Removed),
		Unchanged: decodeRRSetChanges(changes.Unchanged),
	}
	if result.Added == nil || result.Removed == nil || result.Unchanged == nil {
		return nil
	}
	return result
}

func decodeRRSetChanges(rows []json.RawMessage) []RRSetChangeRecord {
	if rows == nil {
		return nil
	}
	records := make([]RRSetChangeRecord, len(rows))
	for i, raw := range rows {
		var row struct {
			Content  *string `json:"content"`
			TTL      *int    `json:"ttl"`
			Priority *int    `json:"priority"`
			Disabled *bool   `json:"disabled"`
		}
		if !decodeUniqueObject(raw, &row) || row.Content == nil || row.TTL == nil || !validTTL(*row.TTL) || row.Priority == nil || !validPriority(*row.Priority) || row.Disabled == nil {
			return nil
		}
		records[i] = RRSetChangeRecord{Content: *row.Content, TTL: *row.TTL, Priority: *row.Priority, Disabled: *row.Disabled}
	}
	return records
}

// The target is a multiset. The server may reorder records or return
// normalized content and old duplicates in Removed.
func (result *RRSetDryRunResult) matches(opts RRSetUpsertOpts) bool {
	if len(result.Added)+len(result.Unchanged) != len(opts.Records) {
		return false
	}
	wanted := make(map[RRSetChangeRecord]int, len(opts.Records))
	for _, r := range opts.Records {
		k := RRSetChangeRecord{Content: dnsContent(opts.Type, r.Content), TTL: opts.TTL, Priority: r.Priority, Disabled: r.Disabled}
		wanted[k]++
	}
	for _, group := range [][]RRSetChangeRecord{result.Added, result.Unchanged} {
		for _, r := range group {
			r.Content = dnsContent(opts.Type, r.Content)
			if wanted[r] == 0 {
				return false
			}
			wanted[r]--
		}
	}
	return true
}
