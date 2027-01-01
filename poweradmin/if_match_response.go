// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// Decode nested resources separately so duplicate fields and JSON null
// cannot silently turn into usable zero values.
type matchData struct {
	Record  json.RawMessage `json:"record"`
	RRSet   json.RawMessage `json:"rrset"`
	DryRun  json.RawMessage `json:"dry_run"`
	Changes json.RawMessage `json:"changes"`
}

func requiredObject(raw json.RawMessage, dst any, keys ...string) bool {
	var fields map[string]json.RawMessage
	if !decodeUniqueObject(raw, &fields) {
		return false
	}
	for _, key := range keys {
		if fields[key] == nil || string(fields[key]) == "null" {
			return false
		}
	}
	return json.Unmarshal(raw, dst) == nil
}

func (d matchData) record(zoneID int) *RecordWithComment {
	var row recordWithComment
	if d.RRSet != nil || !requiredObject(d.Record, &row, "id", "zone_id", "name", "type", "content", "ttl", "priority", "disabled", "auth") ||
		row.ZoneID != zoneID || !validSegment(string(row.ID)) || normalizedRecordID(string(row.ID)) == "0" ||
		!validSegment(row.Name) || !validSegment(row.Type) || !validTTL(row.TTL) || !validPriority(row.Priority) {
		return nil
	}
	return row.record()
}

func (d matchData) validSet(name, typ string) bool {
	set := d.decodeSet()
	return set != nil && strings.EqualFold(set.Name, name) && strings.EqualFold(set.Type, typ)
}

func (d matchData) decodeSet() *RRSet {
	var set struct {
		Name    string            `json:"name"`
		Type    string            `json:"type"`
		TTL     int               `json:"ttl"`
		Records []json.RawMessage `json:"records"`
	}
	if d.Record != nil || d.DryRun != nil || d.Changes != nil || !requiredObject(d.RRSet, &set, "name", "type", "ttl", "records") ||
		!validSegment(set.Name) || !validSegment(set.Type) || !validTTL(set.TTL) || len(set.Records) == 0 {
		return nil
	}
	result := &RRSet{Name: set.Name, Type: set.Type, TTL: set.TTL, Records: make([]RRSetRecord, 0, len(set.Records))}
	for _, raw := range set.Records {
		var record struct {
			Content  string `json:"content"`
			Priority int    `json:"priority"`
			Disabled bool   `json:"disabled"`
		}
		if !requiredObject(raw, &record, "content", "priority", "disabled") || !validPriority(record.Priority) {
			return nil
		}
		result.Records = append(result.Records, RRSetRecord(record))
	}
	return result
}

// Poweradmin returns relative owners. Resolve dotted input against the actual
// zone before comparing it, including when it denotes the apex itself.
func relativeOwner(ctx context.Context, c *Client, zoneID int, name string) (string, *Response, error) {
	query := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if !strings.Contains(query, ".") {
		return query, nil, nil
	}
	var data struct {
		Zone json.RawMessage `json:"zone"`
	}
	resp, err := c.get(ctx, fmt.Sprintf("zones/%d", zoneID), checkedResult{&data})
	if err != nil {
		return "", resp, err
	}
	var z struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	if resp.StatusCode != http.StatusOK || !decodeUniqueObject(data.Zone, &z) || z.ID != zoneID || !validSegment(z.Name) {
		return "", resp, ErrIfMatchUnsupported
	}
	zone := strings.ToLower(strings.TrimSuffix(z.Name, "."))
	if query == zone {
		return "@", nil, nil
	}
	return strings.TrimSuffix(query, "."+zone), nil, nil
}

type guardedWrite struct {
	expected          *RRSetUpsertOpts
	client            *Client
	zoneID            int
	name, typ, header string
}

// A successful HTTP exchange alone cannot confirm a mutation. Keep the
// existing APIError on rejection and distinguish uncertain write outcomes.
func (g *guardedWrite) write(ctx context.Context, method, path string, body any) (*RecordWithComment, *Response, error) {
	unconfirmed := ErrIfMatchUnconfirmed
	if g.header == "" {
		unconfirmed = ErrRRSetUnconfirmed
	}
	g.client.ifMatch = g.header
	resp, err := g.client.do(ctx, method, path, body)
	if err != nil {
		return nil, resp, fmt.Errorf("%w: %w", unconfirmed, err)
	}
	var data matchData
	err = g.client.parse(resp, checkedResult{&data})
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp, err
	}
	if err != nil {
		return nil, resp, unconfirmed
	}
	if method == http.MethodDelete {
		if resp.StatusCode != http.StatusNoContent {
			return nil, resp, unconfirmed
		}
		return nil, resp, nil
	}
	if _, ok := body.(schema.RRSetUpsertRequest); ok {
		set := data.decodeSet()
		if resp.StatusCode != http.StatusOK || set == nil || !strings.EqualFold(set.Name, g.name) || !strings.EqualFold(set.Type, g.typ) || (g.expected != nil && !set.matches(*g.expected)) {
			return nil, resp, unconfirmed
		}
		return nil, resp, nil
	}
	want := http.StatusOK
	if method == http.MethodPost {
		want = http.StatusCreated
	}
	rec := data.record(g.zoneID)
	if resp.StatusCode != want || rec == nil || !strings.EqualFold(rec.Name, g.name) || !strings.EqualFold(rec.Type, g.typ) {
		return nil, resp, unconfirmed
	}
	return rec, resp, nil
}
