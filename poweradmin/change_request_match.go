// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
)

// Poweradmin files individual adds and deletes first, followed by one
// group of edits. An error may return only the prefix already filed.
func (o ChangeRequestCreateOpts) matches(zoneID int, rows []*ChangeRequest) bool {
	i := 0
	var edits []ChangeRequestAction
	for _, a := range o.Actions {
		if a.Op == ChangeOpEdit {
			edits = append(edits, a)
			continue
		}
		if i == len(rows) {
			return true
		}
		r := rows[i]
		if !r.pendingFor(zoneID) || len(r.Actions) != 1 || !a.matches(r.Actions[0], r.ZoneName) {
			return false
		}
		i++
	}
	if i == len(rows) {
		return true
	}
	group := rows[i]
	if i+1 != len(rows) || !group.pendingFor(zoneID) || len(group.Actions) == 0 {
		return false
	}
	// Unchanged edits are skipped. The remaining IDs must be a subsequence.
	for _, action := range group.Actions {
		for len(edits) > 0 && !edits[0].matches(action, group.ZoneName) {
			edits = edits[1:]
		}
		if len(edits) == 0 {
			return false
		}
		edits = edits[1:]
	}
	return true
}

func (r *ChangeRequest) pendingFor(zoneID int) bool {
	return r.ZoneID == zoneID && r.ZoneComment == nil && r.Status == ChangeStatusPending && r.Reviewer == nil && r.ReviewedAt == nil && r.Error == nil
}

func (a ChangeRequestAction) matches(stored StoredChangeAction, zone string) bool {
	id := a.RecordID
	// Poweradmin normalizes all-digit SQL IDs. Other IDs are opaque.
	if n, err := strconv.ParseUint(id, 10, 64); err == nil {
		id = strconv.FormatUint(n, 10)
	}
	if a.Op != stored.Op || id != stored.RecordID {
		return false
	}
	if stored.Before != nil {
		var before struct {
			ID *string `json:"id"`
		}
		if json.Unmarshal(stored.Before, &before) != nil || before.ID != nil && *before.ID != id {
			return false
		}
	}
	if a.Record == nil {
		return true
	}
	return a.Record.matches(stored.After, zone)
}

func (r *ChangeRequestRecord) matches(raw json.RawMessage, zone string) bool {
	var after struct {
		Name, Type, Content *string
		TTL, Prio, Disabled *int
		Comment             *string
	}
	if json.Unmarshal(raw, &after) != nil {
		return false
	}
	if r.Name != nil {
		if after.Name == nil || ownerName(*r.Name, zone) != ownerName(*after.Name, zone) {
			return false
		}
	}
	if r.Type != nil && (after.Type == nil || !strings.EqualFold(strings.TrimSpace(*r.Type), *after.Type)) {
		return false
	}
	if r.Content != nil {
		if after.Content == nil || after.Type == nil || dnsContent(*after.Type, *r.Content) != dnsContent(*after.Type, *after.Content) {
			return false
		}
	}
	return (r.TTL == nil || after.TTL != nil && *r.TTL == *after.TTL) &&
		(r.Priority == nil || after.Prio != nil && *r.Priority == *after.Prio) &&
		(r.Disabled == nil || after.Disabled != nil && (*after.Disabled == 0 || *after.Disabled == 1) && *r.Disabled == (*after.Disabled == 1)) &&
		(r.Comment == nil || after.Comment != nil && strings.TrimSpace(*r.Comment) == *after.Comment)
}

// Both copies must describe the same request, independent of JSON key order.
// Keep large IDs exact when comparing snapshots.
func sameChangeRequest(first, row json.RawMessage) bool {
	if bytes.Equal(first, row) {
		return true
	}
	if _, err := decodeChangeRequest(first); err != nil {
		return false
	}
	var a, b any
	left, right := json.NewDecoder(bytes.NewReader(first)), json.NewDecoder(bytes.NewReader(row))
	left.UseNumber()
	right.UseNumber()
	return left.Decode(&a) == nil && right.Decode(&b) == nil && reflect.DeepEqual(a, b)
}
