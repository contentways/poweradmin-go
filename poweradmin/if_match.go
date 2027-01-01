// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Poweradmin returns a quoted lowercase SHA-256 digest. Reject generic cache
// validators on installations that do not implement RRSet preconditions.
var rrsetTag = regexp.MustCompile(`^"[0-9a-f]{64}"$`)

// RRSetETag returns the quoted DNS version from a record or RRSet response.
// An absent, weak, ambiguous or unknown version yields an empty string.
func (r *Response) RRSetETag() string {
	if r != nil && r.Response != nil && r.StatusCode >= 200 && r.StatusCode < 300 {
		if tags := r.Header.Values("ETag"); len(tags) == 1 && rrsetTag.MatchString(tags[0]) {
			return tags[0]
		}
	}
	return ""
}

var (
	// ErrIfMatchUnconfirmed indicates an ambiguous write. Read back before retrying.
	ErrIfMatchUnconfirmed = errors.New("poweradmin: conditional write unconfirmed, records may have changed")
	// ErrIfMatchUnsupported means the lookup did not confirm RRSet version support.
	ErrIfMatchUnsupported = errors.New("poweradmin: no usable RRSet version, conditional write withheld")
	// ErrPreconditionFailed indicates a version mismatch during the preliminary read.
	ErrPreconditionFailed = errors.New("poweradmin: RRSet version mismatch")
)

// IsPreconditionFailed recognizes local version mismatches and HTTP 412 responses.
func IsPreconditionFailed(err error) bool {
	api, ok := errors.AsType[*APIError](err)
	return errors.Is(err, ErrPreconditionFailed) || (ok && api != nil && api.StatusCode == http.StatusPreconditionFailed)
}

type condition struct {
	client *Client
	tags   []string
}

// ConditionalRecords exposes only single-record writes with If-Match.
type ConditionalRecords struct{ condition }

// ConditionalRRSets exposes only RRSet writes with If-Match.
type ConditionalRRSets struct{ condition }

// IfMatch requires one of the quoted versions from [Response.RRSetETag],
// or "*" alone for existence. Each write first reads the original record
// (the target RRSet for creates) and requires a versioned response.
// Renames protect only the original RRSet. Comments and PTRs are excluded.
func (r *RecordClient) IfMatch(tags ...string) ConditionalRecords {
	return ConditionalRecords{condition{r.client, slices.Clone(tags)}}
}

// IfMatch requires one of the quoted versions from [Response.RRSetETag],
// or "*" alone for existence. Each write first reads the target RRSet.
// All replicas must enforce If-Match. The server check is not atomic.
func (r *RRSetClient) IfMatch(tags ...string) ConditionalRRSets {
	return ConditionalRRSets{condition{r.client, slices.Clone(tags)}}
}

func validSegment(s string) bool {
	return strings.TrimSpace(s) != "" && s != "." && s != ".." && utf8.ValidString(s) && !strings.ContainsAny(s, "/\\?#%\r\n\x00")
}

// prepare confines the header to a private, non-replaying client. Keep the
// server-side precondition even after a matching read to detect intervening edits.
func (c condition) prepare(ctx context.Context, zoneID int, id, name, typ string) (*guardedWrite, *Response, error) {
	if c.client == nil || zoneID <= 0 || len(c.tags) == 0 {
		return nil, nil, errors.New("poweradmin: conditional writes require a zone and a version")
	}
	for _, tag := range c.tags {
		if !rrsetTag.MatchString(tag) && (len(c.tags) != 1 || tag != "*") {
			return nil, nil, errors.New("poweradmin: expected quoted RRSet versions or a single *")
		}
	}
	local := c.client.withoutReplay()
	var path string
	if id != "" {
		if !validSegment(id) {
			return nil, nil, errors.New("poweradmin: invalid record ID")
		}
		path = fmt.Sprintf("zones/%d/records/%s", zoneID, id)
	} else {
		if !validSegment(name) || !validSegment(typ) {
			return nil, nil, errors.New("poweradmin: invalid RRSet name or type, use @ for the apex")
		}
		path = fmt.Sprintf("zones/%d/rrsets/%s/%s", zoneID, name, typ)
	}
	var data matchData
	resp, err := local.get(ctx, path, checkedResult{&data})
	if err != nil {
		return nil, resp, err
	}
	tag := resp.RRSetETag()
	if resp.StatusCode != http.StatusOK || tag == "" {
		return nil, resp, ErrIfMatchUnsupported
	}
	if id != "" {
		rec := data.record(zoneID)
		if rec == nil || normalizedRecordID(rec.ID) != normalizedRecordID(id) {
			return nil, resp, ErrIfMatchUnsupported
		}
		name, typ = rec.Name, rec.Type
	} else {
		owner, lookup, err := relativeOwner(ctx, local, zoneID, name)
		if err != nil {
			return nil, lookup, err
		}
		if !data.validSet(owner, typ) {
			return nil, resp, ErrIfMatchUnsupported
		}
		name = owner
	}
	if c.tags[0] != "*" && !slices.Contains(c.tags, tag) {
		return nil, resp, ErrPreconditionFailed
	}
	return &guardedWrite{client: local, zoneID: zoneID, name: name, typ: typ, header: strings.Join(c.tags, ", ")}, nil, nil
}

// Create appends a record to an existing RRSet and returns its ID.
func (r ConditionalRecords) Create(ctx context.Context, zoneID int, opts RecordCreateOpts) (string, *Response, error) {
	rec, resp, err := r.CreateWithResult(ctx, zoneID, opts)
	if err != nil {
		return "", resp, err
	}
	return rec.ID, resp, nil
}

// CreateWithResult returns the created record including PTR status.
func (r ConditionalRecords) CreateWithResult(ctx context.Context, zoneID int, opts RecordCreateOpts) (*Record, *Response, error) {
	rec, resp, err := r.CreateWithComment(ctx, zoneID, opts, "")
	if err != nil {
		return nil, resp, err
	}
	return &rec.Record, resp, nil
}

// CreateWithComment appends a record with an optional stored comment.
func (r ConditionalRecords) CreateWithComment(ctx context.Context, zoneID int, opts RecordCreateOpts, comment string) (*RecordWithComment, *Response, error) {
	c, resp, err := r.prepare(ctx, zoneID, "", opts.Name, opts.Type)
	if err != nil {
		return nil, resp, err
	}
	return c.write(ctx, http.MethodPost, fmt.Sprintf("zones/%d/records", zoneID), opts.createRequest(comment))
}

// Update checks the original RRSet and returns the updated record.
func (r ConditionalRecords) Update(ctx context.Context, zoneID int, id string, opts RecordUpdateOpts) (*Record, *Response, error) {
	rec, resp, err := r.UpdateWithComment(ctx, zoneID, id, opts, nil)
	if err != nil {
		return nil, resp, err
	}
	return &rec.Record, resp, nil
}

// UpdateWithComment preserves the stored comment when comment is nil.
func (r ConditionalRecords) UpdateWithComment(ctx context.Context, zoneID int, id string, opts RecordUpdateOpts, comment *string) (*RecordWithComment, *Response, error) {
	c, resp, err := r.prepare(ctx, zoneID, id, "", "")
	if err != nil {
		return nil, resp, err
	}
	if opts.Name != nil {
		owner, lookup, err := relativeOwner(ctx, c.client, zoneID, *opts.Name)
		if err != nil {
			return nil, lookup, err
		}
		c.name = owner
	}
	if opts.Type != nil {
		c.typ = *opts.Type
	}
	return c.write(ctx, http.MethodPut, fmt.Sprintf("zones/%d/records/%s", zoneID, id), opts.updateRequest(comment))
}

// Delete removes one record after checking its RRSet version.
func (r ConditionalRecords) Delete(ctx context.Context, zoneID int, id string) (*Response, error) {
	c, resp, err := r.prepare(ctx, zoneID, id, "", "")
	if err != nil {
		return resp, err
	}
	_, resp, err = c.write(ctx, http.MethodDelete, fmt.Sprintf("zones/%d/records/%s", zoneID, id), nil)
	return resp, err
}

// Upsert replaces an existing RRSet. If-Match cannot create an absent set.
func (r ConditionalRRSets) Upsert(ctx context.Context, zoneID int, opts RRSetUpsertOpts) (*Response, error) {
	c, resp, err := r.prepare(ctx, zoneID, "", opts.Name, opts.Type)
	if err != nil {
		return resp, err
	}
	_, resp, err = c.write(ctx, http.MethodPut, fmt.Sprintf("zones/%d/rrsets", zoneID), opts.toSchema())
	return resp, err
}

// Delete removes a matching RRSet.
func (r ConditionalRRSets) Delete(ctx context.Context, zoneID int, name, typ string) (*Response, error) {
	c, resp, err := r.prepare(ctx, zoneID, "", name, typ)
	if err != nil {
		return resp, err
	}
	_, resp, err = c.write(ctx, http.MethodDelete, fmt.Sprintf("zones/%d/rrsets/%s/%s", zoneID, name, typ), nil)
	return resp, err
}
