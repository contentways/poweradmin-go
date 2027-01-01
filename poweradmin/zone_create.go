// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// ZoneSigningOutcome is the server's DNSSEC signing result. Future values
// are preserved so callers can distinguish them from an absent result.
type ZoneSigningOutcome string

const (
	ZoneSigningSigned         ZoneSigningOutcome = "signed"
	ZoneSigningUnsigned       ZoneSigningOutcome = "unsigned"
	ZoneSigningServerDisabled ZoneSigningOutcome = "server_disabled"
	ZoneSigningPresigned      ZoneSigningOutcome = "presigned"
	ZoneSigningReadOnlyZone   ZoneSigningOutcome = "read_only_zone"
	ZoneSigningAlreadySigned  ZoneSigningOutcome = "already_signed"
	ZoneSigningNotSigned      ZoneSigningOutcome = "not_signed"
	ZoneSigningInvalidZone    ZoneSigningOutcome = "invalid_zone"
	ZoneSigningSecureFailed   ZoneSigningOutcome = "secure_failed"
	ZoneSigningUnsecureFailed ZoneSigningOutcome = "unsecure_failed"
	ZoneSigningVerifyFailed   ZoneSigningOutcome = "verify_failed"
	ZoneSigningUnreachable    ZoneSigningOutcome = "unreachable"
	ZoneSigningUnconfirmed    ZoneSigningOutcome = "unconfirmed"
)

// ZoneCreateResult reports the new zone ID and optional server diagnostics.
type ZoneCreateResult struct {
	ZoneID int
	// DNSSEC is the signing outcome, e.g. "signed", "server_disabled" or
	// "secure_failed". Nil means the server supplied no outcome.
	DNSSEC *ZoneSigningOutcome
	// ShadowedRecords is present only if records are hidden and the caller
	// may view the parent zone.
	ShadowedRecords *ShadowedRecords
}

// ShadowedRecords identifies records hidden by a newly created child zone.
type ShadowedRecords struct {
	ParentZone string
	Records    []ShadowedRecord
}

// ShadowedRecord identifies one name and type in the parent zone.
type ShadowedRecord struct {
	Name string
	Type string
}

// CreateWithResult creates a zone like [ZoneClient.Create] and also returns
// signing and shadowing information when available. A failed signing outcome
// does not undo zone creation and is not a request error.
func (z *ZoneClient) CreateWithResult(ctx context.Context, opts ZoneCreateOpts) (*ZoneCreateResult, *Response, error) {
	return z.create(ctx, opts, true)
}

func (z *ZoneClient) create(ctx context.Context, opts ZoneCreateOpts, details bool) (*ZoneCreateResult, *Response, error) {
	if opts.WithoutUserOwner && opts.OwnerUserID != nil {
		return nil, nil, errors.New("poweradmin: ZoneCreateOpts: OwnerUserID and WithoutUserOwner are mutually exclusive")
	}
	if opts.WithoutUserOwner && len(opts.GroupIDs) == 0 {
		return nil, nil, errors.New("poweradmin: ZoneCreateOpts: WithoutUserOwner requires GroupIDs")
	}
	req := schema.ZoneCreateRequest{
		Name:         opts.Name,
		Type:         string(opts.Type),
		Master:       opts.Masters,
		Account:      opts.Account,
		Description:  opts.Description,
		Template:     opts.TemplateID,
		EnableDNSSEC: opts.EnableDNSSEC,
		GroupIDs:     opts.GroupIDs,
		SOAEditAPI:   opts.SOAEditAPI,
	}
	switch {
	case opts.WithoutUserOwner:
		req.OwnerUserID = schema.OwnerUserIDNull()
	case opts.OwnerUserID != nil:
		req.OwnerUserID = schema.OwnerUserIDValue(*opts.OwnerUserID)
	}
	var result schema.ZoneCreateResultResponse
	// The original Create method must ignore optional fields of any shape.
	var basic schema.ZoneCreateResponse
	var target any = &basic
	if details {
		target = &result
	}
	resp, err := z.client.post(ctx, "zones", req, target)
	if err != nil {
		return nil, resp, err
	}
	if !details {
		result.ZoneID = basic.ZoneID
	}
	if result.ZoneID <= 0 {
		return nil, resp, errors.New("poweradmin: zone creation response missing a positive zone ID")
	}
	created := ZoneCreateResultFromSchema(result)
	return &created, resp, nil
}
