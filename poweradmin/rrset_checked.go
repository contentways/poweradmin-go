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
)

// ErrRRSetUnconfirmed means a write may have taken effect. Read back before retrying.
var ErrRRSetUnconfirmed = errors.New("poweradmin: RRSet write unconfirmed, read back before retrying")

// CheckedRRSets requires complete Poweradmin v2 responses and disables redirects
// and retries. Dotted owners require zone read access for normalization.
type CheckedRRSets struct{ client *Client }

// Checked opts into strict validation without changing legacy RRSet methods.
func (r *RRSetClient) Checked() CheckedRRSets { return CheckedRRSets{r.client.withoutReplay()} }

// Get checks the owner, type and every member before returning a version.
func (r CheckedRRSets) Get(ctx context.Context, zoneID int, name, typ string) (*RRSet, *Response, error) {
	if zoneID <= 0 || !validSegment(name) || !validSegment(typ) {
		return nil, nil, errors.New("poweradmin: invalid RRSet target")
	}
	owner, resp, err := relativeOwner(ctx, r.client, zoneID, name)
	if err != nil {
		return nil, resp, err
	}
	var d matchData
	resp, err = r.client.get(ctx, fmt.Sprintf("zones/%d/rrsets/%s/%s", zoneID, name, typ), checkedResult{&d})
	if err != nil {
		return nil, resp, err
	}
	set := d.decodeSet()
	if len(resp.Header.Values("ETag")) > 0 && resp.RRSetETag() == "" {
		return nil, resp, errors.New("poweradmin: invalid RRSet version")
	}
	if resp.StatusCode != http.StatusOK || set == nil || !strings.EqualFold(set.Name, owner) || !strings.EqualFold(set.Type, typ) {
		return nil, resp, errors.New("poweradmin: invalid or mismatched RRSet response")
	}
	return set, resp, nil
}

// ListWithOptions distinguishes an empty array from a missing or null collection.
func (r CheckedRRSets) ListWithOptions(ctx context.Context, zoneID int, opts RRSetListOptions) ([]*RRSet, *Response, error) {
	var d struct {
		RRSets []json.RawMessage `json:"rrsets"`
	}
	q := recordQuery(opts.ListOptions, opts.Type, opts.Name, opts.Content, "")
	resp, err := r.client.get(ctx, appendQuery(fmt.Sprintf("zones/%d/rrsets", zoneID), q), checkedResult{&d})
	if err != nil {
		return nil, resp, err
	}
	if resp.StatusCode != http.StatusOK || d.RRSets == nil {
		return nil, resp, errors.New("poweradmin: incomplete RRSet list")
	}
	sets := make([]*RRSet, len(d.RRSets))
	for i, raw := range d.RRSets {
		set := matchData{RRSet: raw}.decodeSet()
		if set == nil {
			return nil, resp, fmt.Errorf("poweradmin: invalid RRSet at index %d", i)
		}
		if err := checkSetFilters(opts, set); err != nil {
			return nil, resp, err
		}
		sets[i] = set
	}
	return sets, resp, nil
}

// AllWithOptions validates every page of the requested collection.
func (r CheckedRRSets) AllWithOptions(ctx context.Context, zoneID int, opts RRSetListOptions) ([]*RRSet, error) {
	return collectPages(&opts.ListOptions, func() ([]*RRSet, *Response, error) { return r.ListWithOptions(ctx, zoneID, opts) })
}

// DryRun uses the same server capability probe as RRSetClient.DryRun.
func (r CheckedRRSets) DryRun(ctx context.Context, zoneID int, opts RRSetUpsertOpts) (*RRSetDryRunResult, *Response, error) {
	return (&RRSetClient{client: r.client}).DryRun(ctx, zoneID, opts)
}

// IfMatch preserves the conditional preflight and additionally verifies the
// returned membership against the requested replacement.
func (r CheckedRRSets) IfMatch(tags ...string) CheckedRRSetWrites {
	c := (&RRSetClient{client: r.client}).IfMatch(tags...)
	return CheckedRRSetWrites{client: r.client, condition: &c.condition}
}

// CheckedRRSetWrites supports conditional mutations only.
type CheckedRRSetWrites struct {
	client    *Client
	condition *condition
}

// Upsert requires a matching 200 response with the entire requested RRSet.
func (r CheckedRRSets) Upsert(ctx context.Context, zoneID int, opts RRSetUpsertOpts) (*Response, error) {
	return CheckedRRSetWrites{client: r.client}.Upsert(ctx, zoneID, opts)
}

// Delete requires a 204 response.
func (r CheckedRRSets) Delete(ctx context.Context, zoneID int, name, typ string) (*Response, error) {
	return CheckedRRSetWrites{client: r.client}.Delete(ctx, zoneID, name, typ)
}

func (r CheckedRRSetWrites) prepare(ctx context.Context, zoneID int, name, typ string) (*guardedWrite, *Response, error) {
	if r.condition != nil {
		return r.condition.prepare(ctx, zoneID, "", name, typ)
	}
	if zoneID <= 0 || !validSegment(name) || !validSegment(typ) {
		return nil, nil, errors.New("poweradmin: invalid RRSet target")
	}
	return &guardedWrite{client: r.client.withoutReplay(), zoneID: zoneID, name: name, typ: typ}, nil, nil
}

// Upsert validates the replacement and checks the returned members in any order.
func (r CheckedRRSetWrites) Upsert(ctx context.Context, zoneID int, opts RRSetUpsertOpts) (*Response, error) {
	if !validTTL(opts.TTL) || len(opts.Records) == 0 {
		return nil, errors.New("poweradmin: invalid RRSet replacement")
	}
	for _, record := range opts.Records {
		if !validPriority(record.Priority) || strings.TrimSpace(record.Content) == "" {
			return nil, errors.New("poweradmin: invalid RRSet member")
		}
	}
	g, resp, err := r.prepare(ctx, zoneID, opts.Name, opts.Type)
	if err != nil {
		return resp, err
	}
	if r.condition == nil {
		g.name, resp, err = relativeOwner(ctx, g.client, zoneID, opts.Name)
		if err != nil {
			return resp, err
		}
	}
	g.expected = &opts
	_, resp, err = g.write(ctx, http.MethodPut, fmt.Sprintf("zones/%d/rrsets", zoneID), opts.toSchema())
	return resp, err
}

// Delete verifies the server's acknowledgement of deletion.
func (r CheckedRRSetWrites) Delete(ctx context.Context, zoneID int, name, typ string) (*Response, error) {
	g, resp, err := r.prepare(ctx, zoneID, name, typ)
	if err != nil {
		return resp, err
	}
	_, resp, err = g.write(ctx, http.MethodDelete, fmt.Sprintf("zones/%d/rrsets/%s/%s", zoneID, name, typ), nil)
	return resp, err
}

func (s *RRSet) matches(opts RRSetUpsertOpts) bool {
	var result RRSetDryRunResult
	for _, rec := range s.Records {
		result.Unchanged = append(result.Unchanged, RRSetChangeRecord{Content: rec.Content, Priority: rec.Priority, Disabled: rec.Disabled, TTL: s.TTL})
	}
	return result.matches(opts)
}
