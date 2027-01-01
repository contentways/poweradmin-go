// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"strings"
	"unicode/utf8"
)

// ChangeStatus is the state of a change request.
type ChangeStatus string

const (
	ChangeStatusPending   ChangeStatus = "pending"
	ChangeStatusApproved  ChangeStatus = "approved"
	ChangeStatusRejected  ChangeStatus = "rejected"
	ChangeStatusCancelled ChangeStatus = "cancelled"
	ChangeStatusFailed    ChangeStatus = "failed"
	// ChangeStatusAll is a list filter only.
	ChangeStatusAll ChangeStatus = "all"
)

func (s ChangeStatus) valid() bool {
	switch s {
	case ChangeStatusPending, ChangeStatusApproved, ChangeStatusRejected, ChangeStatusCancelled, ChangeStatusFailed:
		return true
	}
	return false
}

// ChangeOp identifies a proposed change.
type ChangeOp string

const (
	ChangeOpAdd        ChangeOp = "add"
	ChangeOpEdit       ChangeOp = "edit"
	ChangeOpDelete     ChangeOp = "delete"
	ChangeOpZoneDelete ChangeOp = "zone_delete"
)

// ChangeRequestRecord supplies the proposed record fields. Nil fields on
// edits keep the stored value. A pointer to an empty comment clears it.
type ChangeRequestRecord struct {
	Name     *string `json:"name,omitempty"`
	Type     *string `json:"type,omitempty"`
	Content  *string `json:"content,omitempty"`
	TTL      *int    `json:"ttl,omitempty"`
	Priority *int    `json:"priority,omitempty"`
	Disabled *bool   `json:"disabled,omitempty"`
	Comment  *string `json:"comment,omitempty"`
}

// ChangeRequestAction proposes one change. Edits and deletes need a record
// ID. Adds and edits need a record. A zone deletion must stand alone.
type ChangeRequestAction struct {
	Op       ChangeOp             `json:"op"`
	RecordID string               `json:"record_id,omitempty"`
	Record   *ChangeRequestRecord `json:"record,omitempty"`
}

// ChangeRequestCreateOpts supplies actions and an optional reason for review.
type ChangeRequestCreateOpts struct {
	Actions []ChangeRequestAction `json:"actions"`
	Comment string                `json:"comment,omitempty"`
}

// Validate the entire batch before filing. Poweradmin can persist earlier
// requests when validation of a later record fails.
func (o ChangeRequestCreateOpts) validate() (int, error) {
	if len(o.Actions) == 0 || !utf8.ValidString(o.Comment) {
		return 0, errors.New("poweradmin: missing actions or invalid request comment")
	}
	var edits int
	for i, a := range o.Actions {
		if !a.valid(len(o.Actions)) {
			return 0, fmt.Errorf("poweradmin: invalid change request action %d", i+1)
		}
		if a.Op == ChangeOpEdit {
			edits++
		}
	}
	return len(o.Actions) - max(0, edits-1), nil
}

func (a ChangeRequestAction) valid(n int) bool {
	id := strings.TrimSpace(a.RecordID) != "" && utf8.ValidString(a.RecordID)
	r := a.Record
	switch a.Op {
	case ChangeOpZoneDelete:
		return n == 1 && a.RecordID == "" && r == nil
	case ChangeOpDelete:
		return id && r == nil
	case ChangeOpEdit:
		if !id || r == nil || *r == (ChangeRequestRecord{}) {
			return false
		}
	case ChangeOpAdd:
		if a.RecordID != "" || r == nil || r.Name == nil || r.Type == nil || r.Content == nil {
			return false
		}
	default:
		return false
	}
	for _, field := range []*string{r.Name, r.Type, r.Content} {
		if field != nil && (strings.TrimSpace(*field) == "" || !utf8.ValidString(*field)) {
			return false
		}
	}
	return (r.Comment == nil || utf8.ValidString(*r.Comment)) && (r.TTL == nil || validTTL(*r.TTL)) && (r.Priority == nil || validPriority(*r.Priority))
}

// ChangeRequestActor is the recorded requester or reviewer.
type ChangeRequestActor struct {
	ID       *int   `json:"id"`
	Username string `json:"username"`
}

// StoredChangeAction contains the normalized snapshots for review.
// Before and After preserve Poweradmin's distinct record formats.
type StoredChangeAction struct {
	Op       ChangeOp        `json:"op"`
	RecordID string          `json:"record_id,omitempty"`
	Before   json.RawMessage `json:"before,omitempty"`
	After    json.RawMessage `json:"after,omitempty"`
}

// ChangeRequest describes a filed request. ZoneID can be zero when the zone
// has been deleted. Timestamps preserve server text,
// which may not carry a time zone. Error explains failed applications.
type ChangeRequest struct {
	ID             int                  `json:"id"`
	ZoneID         int                  `json:"zone_id"`
	ZoneName       string               `json:"zone_name"`
	Kind           string               `json:"kind"`
	Status         ChangeStatus         `json:"status"`
	Requester      ChangeRequestActor   `json:"requester"`
	RequestComment *string              `json:"request_comment"`
	BaseSerial     *string              `json:"base_serial"`
	Actions        []StoredChangeAction `json:"actions"`
	ZoneComment    *string              `json:"zone_comment"`
	Reviewer       *ChangeRequestActor  `json:"reviewer"`
	ReviewComment  *string              `json:"review_comment"`
	CreatedAt      string               `json:"created_at"`
	ReviewedAt     *string              `json:"reviewed_at"`
	AppliedAt      *string              `json:"applied_at"`
	Error          *string              `json:"error"`
}

// ChangeRequestDetails includes the optional zone snapshot and zero-based
// indexes of actions that no longer match the zone at the time of lookup.
type ChangeRequestDetails struct {
	ChangeRequest
	Snapshot           *string
	StaleActions       []int
	BaseSerialMismatch bool
}

// ChangeRequestDiagnostics contains previously filed requests and validation
// errors on creation, or the latest request state after an unsuccessful decision.
type ChangeRequestDiagnostics struct {
	ChangeRequests []*ChangeRequest
	Errors         []string
	ChangeRequest  *ChangeRequest
}

type changeRequestEnvelope struct {
	Request  json.RawMessage   `json:"change_request"`
	Requests []json.RawMessage `json:"change_requests"`
	Errors   []string          `json:"errors"`
}

var (
	errChangeRequestID = errors.New("poweradmin: a positive change request ID is required")
	errChangeRequest   = errors.New("poweradmin: invalid or incomplete change request response")
)

// ErrInvalidChangeRequestDiagnostics indicates that the SDK could not relate
// a failure response to the submitted actions. Check server state before retrying.
var ErrInvalidChangeRequestDiagnostics = errors.New("poweradmin: invalid change request diagnostics")

// Retain the HTTP status but never expose unverified IDs for cleanup.
func checkChangeDiagnostics(err error, matches func(*ChangeRequestDiagnostics) bool) error {
	api, ok := errors.AsType[*APIError](err)
	if !ok {
		return err
	}
	d, decodeErr := api.ChangeRequestDetails()
	if decodeErr != nil || d != nil && !matches(d) {
		return &APIError{StatusCode: api.StatusCode, Message: "invalid change request diagnostics", invalidData: true}
	}
	return err
}

// ChangeRequestDetails decodes partial filing and decision diagnostics.
// It returns (nil, nil) when the server provided no data.
func (e *APIError) ChangeRequestDetails() (*ChangeRequestDiagnostics, error) {
	if e.invalidData {
		return nil, ErrInvalidChangeRequestDiagnostics
	}
	raw := e.Data()
	if raw == nil {
		return nil, nil
	}
	var data changeRequestEnvelope
	if !decodeUniqueObject(raw, &data) {
		return nil, errChangeRequest
	}
	if data.Request != nil {
		req, err := decodeChangeRequest(data.Request)
		if err != nil || data.Requests != nil || data.Errors != nil {
			return nil, errChangeRequest
		}
		return &ChangeRequestDiagnostics{ChangeRequest: req}, nil
	}
	requests, err := decodeChangeRequests(data.Requests, make(map[int]bool))
	if err != nil || data.Errors == nil || slices.Contains(data.Errors, "") {
		return nil, errChangeRequest
	}
	return &ChangeRequestDiagnostics{ChangeRequests: requests, Errors: data.Errors}, nil
}

func decodeChangeRequests(rows []json.RawMessage, seen map[int]bool) ([]*ChangeRequest, error) {
	if rows == nil {
		return nil, errChangeRequest
	}
	out := make([]*ChangeRequest, len(rows))
	for i, raw := range rows {
		req, err := decodeChangeRequest(raw)
		if err != nil || seen[req.ID] {
			return nil, errChangeRequest
		}
		seen[req.ID] = true
		out[i] = req
	}
	return out, nil
}

func decodeChangeRequest(raw json.RawMessage) (*ChangeRequest, error) {
	// Deleting a zone can leave an explicit zero ID. A missing or null
	// zone_id is malformed. Decode nested objects separately to check keys.
	var wire struct {
		ChangeRequest
		ZoneID    *int              `json:"zone_id"`
		Requester json.RawMessage   `json:"requester"`
		Reviewer  json.RawMessage   `json:"reviewer"`
		Actions   []json.RawMessage `json:"actions"`
	}
	if !decodeUniqueObject(raw, &wire) || wire.ZoneID == nil || *wire.ZoneID < 0 || wire.ID <= 0 || wire.ZoneName == "" || !wire.Status.valid() || wire.CreatedAt == "" || wire.Actions == nil {
		return nil, errChangeRequest
	}
	req := wire.ChangeRequest
	req.ZoneID = *wire.ZoneID
	if !req.Requester.decode(wire.Requester) || wire.Reviewer == nil {
		return nil, errChangeRequest
	}
	if string(wire.Reviewer) != "null" {
		req.Reviewer = new(ChangeRequestActor)
		if !req.Reviewer.decode(wire.Reviewer) {
			return nil, errChangeRequest
		}
	}
	if (req.Status == ChangeStatusApproved && req.Error != nil) || (req.Status != ChangeStatusApproved && req.AppliedAt != nil) {
		return nil, errChangeRequest
	}
	req.Actions = make([]StoredChangeAction, len(wire.Actions))
	for i, item := range wire.Actions {
		action := &req.Actions[i]
		if !decodeUniqueObject(item, action) || !action.valid(req.Kind, len(wire.Actions)) {
			return nil, errChangeRequest
		}
	}
	if len(req.Actions) == 0 && (req.Kind != "records" || req.ZoneComment == nil) {
		return nil, errChangeRequest
	}
	return &req, nil
}

func (a StoredChangeAction) valid(kind string, n int) bool {
	if kind == "zone_delete" {
		return a.Op == ChangeOpZoneDelete && n == 1 && a.RecordID == "" && a.Before == nil && a.After == nil
	}
	if kind != "records" {
		return false
	}
	before, after := a.Op == ChangeOpEdit || a.Op == ChangeOpDelete, a.Op == ChangeOpEdit || a.Op == ChangeOpAdd
	if !before && !after || before != (a.RecordID != "") || before != (a.Before != nil) || after != (a.After != nil) {
		return false
	}
	for _, raw := range []json.RawMessage{a.Before, a.After} {
		if raw == nil {
			continue
		}
		var fields map[string]json.RawMessage
		if !decodeUniqueObject(raw, &fields) || len(fields) == 0 {
			return false
		}
	}
	return true
}

// Deleted accounts retain their recorded name and an explicit null ID.
func (a *ChangeRequestActor) decode(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return decodeUniqueObject(raw, &fields) && fields["id"] != nil && json.Unmarshal(raw, a) == nil &&
		(a.ID == nil || *a.ID > 0) && strings.TrimSpace(a.Username) != ""
}

// A successful approval must confirm application. Reads can also observe
// the interval between a review and the backend write.
func (r *ChangeRequest) confirmed() bool {
	if r.ReviewedAt == nil || strings.TrimSpace(*r.ReviewedAt) == "" || r.Error != nil {
		return false
	}
	if r.Status == ChangeStatusCancelled {
		return true
	}
	return r.Reviewer != nil && (r.Status != ChangeStatusApproved || r.AppliedAt != nil && strings.TrimSpace(*r.AppliedAt) != "")
}
