// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
)

// APIKeyTemplatePatch describes only the intended changes. Nil fields preserve
// their values. An explicit empty Permissions slice clears all grants.
// Expected optionally guards against changes since a previous GetByID.
type APIKeyTemplatePatch struct {
	Name, Descr *string
	Permissions []int
	Expected    *PermissionTemplate
}

// ErrAPIKeyTemplateConflict indicates a changed snapshot. No PUT was sent.
var ErrAPIKeyTemplateConflict = errors.New("poweradmin: API key template changed, review it again")

// Patch merges changes against one fresh read and verifies the PUT result.
// The server has no conditional update for templates. A concurrent change
// between the read and PUT cannot be excluded.
func (t APIKeyTemplateClient) Patch(ctx context.Context, id int, patch APIKeyTemplatePatch) (*PermissionTemplate, *Response, error) {
	if patch.Name == nil && patch.Descr == nil && patch.Permissions == nil {
		return nil, nil, errKeyTemplate
	}
	old, resp, err := t.GetByID(ctx, id)
	if err != nil {
		return nil, resp, err
	}
	if prev := patch.Expected; prev != nil && (prev.ID != id || prev.TemplateType != old.TemplateType || prev.Name != old.Name || prev.Descr != old.Descr || prev.Permissions == nil || !equalScope(permissionIDs(prev), permissionIDs(old))) {
		return nil, resp, ErrAPIKeyTemplateConflict
	}
	opts := PermissionTemplateOpts{Name: old.Name, Descr: old.Descr, TemplateType: PermissionTemplateAPIKey, Permissions: patch.Permissions}
	if patch.Name != nil {
		opts.Name = *patch.Name
	}
	if patch.Descr != nil {
		opts.Descr = *patch.Descr
	}
	req, err := keyTemplateRequest(opts)
	if err != nil {
		return nil, resp, err
	}
	return t.writeUpdate(ctx, old, opts, req)
}
