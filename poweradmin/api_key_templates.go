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
	"unicode"
	"unicode/utf8"
)

// PermissionTemplateAPIKey is the dedicated permission ceiling for API keys.
const PermissionTemplateAPIKey = "api_key"

// APIKeyTemplateClient manages API key templates using the lifecycle
// client's HTTPS, redaction and no-replay policy.
type APIKeyTemplateClient struct{ keys *APIKeyClient }

// PermissionTemplates restricts permission template operations to API keys.
// Assign a returned ID via [APIKeyCreateOpts] or [APIKeyUpdateOpts].
func (a *APIKeyClient) PermissionTemplates() APIKeyTemplateClient {
	return APIKeyTemplateClient{keys: a}
}

var errKeyTemplate = errors.New("poweradmin: invalid API key permission template")

// ErrAPIKeyTemplateUnconfirmed means that a mutation may have succeeded.
// Inspect the template before retrying.
var ErrAPIKeyTemplateUnconfirmed = errors.New("poweradmin: API key permission template change unconfirmed")

// ErrAmbiguousAPIKeyTemplate means more than one exact name matched.
// Select a reviewed template ID instead.
var ErrAmbiguousAPIKeyTemplate = errors.New("poweradmin: ambiguous API key template name")

// APIKeyTemplateVerificationError follows an accepted write. ReadError
// describes the subsequent GET only. A nil ReadError means a state mismatch.
type APIKeyTemplateVerificationError struct {
	ID        int
	ReadError error
}

func (e *APIKeyTemplateVerificationError) Error() string {
	if e.ReadError != nil {
		return fmt.Sprintf("%s (ID %d): readback failed", ErrAPIKeyTemplateUnconfirmed, e.ID)
	}
	return fmt.Sprintf("%s (ID %d): stored state differs", ErrAPIKeyTemplateUnconfirmed, e.ID)
}

// Unwrap keeps a failed read distinct from a rejected write.
func (e *APIKeyTemplateVerificationError) Unwrap() error { return ErrAPIKeyTemplateUnconfirmed }

const templatePath = "permission-templates"

func (t APIKeyTemplateClient) request(ctx context.Context, method, path string, body, dst any) (*Response, error) {
	c, err := t.keys.secureClient()
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, method, path, body)
	var meta ResponseMeta
	if err == nil {
		var result json.RawMessage
		emptyResult := method == http.MethodPut || method == http.MethodDelete
		if emptyResult {
			dst = &result
		}
		err = c.parse(resp, checkedResult{dst})
		if err == nil && emptyResult && string(result) != "null" {
			err = errKeyTemplate
		}
		meta = resp.Meta
	}
	status := http.StatusOK
	if method == http.MethodPost {
		status = http.StatusCreated
	}
	resp, err = apiKeyResponse(resp, err, status)
	if err != nil && method != http.MethodGet && (resp == nil || resp.StatusCode < 400 || resp.StatusCode >= 500) {
		return resp, fmt.Errorf("%w: %w", ErrAPIKeyTemplateUnconfirmed, err)
	}
	if err == nil {
		resp.Meta = meta
	}
	return resp, err
}

func decodeKeyTemplate(raw json.RawMessage, id int) (*PermissionTemplate, error) {
	var item struct {
		ID          int               `json:"id"`
		Name        string            `json:"name"`
		Descr       string            `json:"descr"`
		Type        string            `json:"template_type"`
		Permissions []json.RawMessage `json:"permissions"`
	}
	if !decodeUniqueObject(raw, &item) || !validAPIKeyID(item.ID) || !validTemplateName(item.Name) || !validTemplateDescription(item.Descr) || item.Type != PermissionTemplateAPIKey ||
		id != 0 && (item.ID != id || item.Permissions == nil) {
		return nil, errKeyTemplate
	}
	result := &PermissionTemplate{ID: item.ID, Name: item.Name, Descr: item.Descr, TemplateType: item.Type}
	if item.Permissions != nil {
		result.Permissions = make([]Permission, 0, len(item.Permissions))
	}
	seen := make(map[int]bool)
	for _, raw := range item.Permissions {
		var p struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			Descr string `json:"descr"`
		}
		if !decodeUniqueObject(raw, &p) || !validAPIKeyID(p.ID) || seen[p.ID] || p.Name == "" {
			return nil, errKeyTemplate
		}
		seen[p.ID] = true
		result.Permissions = append(result.Permissions, Permission{ID: p.ID, Name: p.Name, Descr: p.Descr})
	}
	return result, nil
}

// List returns one page of API key templates. Use GetByID for permissions.
func (t APIKeyTemplateClient) List(ctx context.Context, opts ListOptions) ([]*PermissionTemplate, *Response, error) {
	q := opts.values()
	q.Set("type", PermissionTemplateAPIKey)
	var data struct {
		Templates []json.RawMessage `json:"templates"`
	}
	resp, err := t.request(ctx, http.MethodGet, appendQuery(templatePath, q), nil, &data)
	if err != nil {
		return nil, resp, err
	}
	if data.Templates == nil {
		return nil, resp, errKeyTemplate
	}
	items := make([]*PermissionTemplate, len(data.Templates))
	for i, raw := range data.Templates {
		items[i], err = decodeKeyTemplate(raw, 0)
		if err != nil {
			return nil, resp, err
		}
	}
	return items, resp, nil
}

// All collects API key templates from all pages.
func (t APIKeyTemplateClient) All(ctx context.Context, opts ListOptions) ([]*PermissionTemplate, error) {
	return collectPages(&opts, func() ([]*PermissionTemplate, *Response, error) { return t.List(ctx, opts) })
}

// GetByID loads a template with its permission list and verifies the type.
func (t APIKeyTemplateClient) GetByID(ctx context.Context, id int) (*PermissionTemplate, *Response, error) {
	if !validAPIKeyID(id) {
		return nil, nil, errAPIKeyID
	}
	var data struct {
		Template json.RawMessage `json:"template"`
	}
	resp, err := t.request(ctx, http.MethodGet, fmt.Sprintf("%s/%d", templatePath, id), nil, &data)
	if err != nil {
		return nil, resp, err
	}
	tpl, err := decodeKeyTemplate(data.Template, id)
	return tpl, resp, err
}

// GetByName loads an exact, unique name across all pages. Ambiguous names
// return [ErrAmbiguousAPIKeyTemplate] without selecting any permissions.
func (t APIKeyTemplateClient) GetByName(ctx context.Context, name string) (*PermissionTemplate, *Response, error) {
	if !validTemplateName(name) {
		return nil, nil, errKeyTemplate
	}
	opts := ListOptions{Query: name, Sort: "id:asc"}
	var id int
	ambiguous := false
	resp, err := walkPages(&opts, func() ([]*PermissionTemplate, *Response, error) { return t.List(ctx, opts) }, func(items []*PermissionTemplate) bool {
		for _, item := range items {
			if item.Name != name {
				continue
			}
			if id != 0 {
				ambiguous = true
				return false
			}
			id = item.ID
		}
		return true
	})
	if err != nil {
		return nil, resp, err
	}
	if ambiguous {
		return nil, resp, ErrAmbiguousAPIKeyTemplate
	}
	if id == 0 {
		return nil, resp, &APIError{StatusCode: http.StatusNotFound, Message: "API key template not found"}
	}
	tpl, resp, err := t.GetByID(ctx, id)
	if err == nil && tpl.Name != name {
		return nil, resp, errKeyTemplate
	}
	return tpl, resp, err
}

func permissionIDs(tpl *PermissionTemplate) []int {
	ids := make([]int, len(tpl.Permissions))
	for i, p := range tpl.Permissions {
		ids[i] = p.ID
	}
	return ids
}

func validTemplateName(name string) bool {
	return utf8.ValidString(name) && name != "" && name != "0" && strings.TrimSpace(name) == name && utf8.RuneCountInString(name) <= 128 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validTemplateDescription(descr string) bool {
	trimmed := strings.TrimSpace(descr)
	return utf8.ValidString(descr) && trimmed != "" && trimmed != "0" && !strings.ContainsRune(descr, 0) && utf8.RuneCountInString(descr) <= 1024
}

func keyTemplateRequest(o PermissionTemplateOpts) (map[string]any, error) {
	if o.TemplateType != "" && o.TemplateType != PermissionTemplateAPIKey || !validTemplateName(o.Name) || !validTemplateDescription(o.Descr) {
		return nil, errKeyTemplate
	}
	req := map[string]any{"name": o.Name, "descr": o.Descr, "template_type": PermissionTemplateAPIKey}
	if o.Permissions != nil {
		seen := make(map[int]bool)
		for _, id := range o.Permissions {
			if !validAPIKeyID(id) || seen[id] {
				return nil, errKeyTemplate
			}
			seen[id] = true
		}
		req["permissions"] = o.Permissions
	}
	return req, nil
}

// Create provisions a dedicated template and verifies the permissions by
// the returned ID. An omitted or empty permission list grants nothing.
func (t APIKeyTemplateClient) Create(ctx context.Context, o PermissionTemplateOpts) (*PermissionTemplate, *Response, error) {
	req, err := keyTemplateRequest(o)
	if err != nil {
		return nil, nil, err
	}
	var fields map[string]json.RawMessage
	resp, err := t.request(ctx, http.MethodPost, templatePath, req, &fields)
	if err != nil {
		return nil, resp, err
	}
	var id int
	if len(fields) != 1 || json.Unmarshal(fields["id"], &id) != nil || !validAPIKeyID(id) {
		return nil, resp, ErrAPIKeyTemplateUnconfirmed
	}
	return t.confirm(ctx, id, o, resp)
}

// Update checks the existing type before writing. Nil Permissions preserve
// existing grants. An explicit empty slice removes all grants.
func (t APIKeyTemplateClient) Update(ctx context.Context, id int, o PermissionTemplateOpts) (*PermissionTemplate, *Response, error) {
	req, err := keyTemplateRequest(o)
	if err != nil {
		return nil, nil, err
	}
	old, resp, err := t.GetByID(ctx, id)
	if err != nil {
		return nil, resp, err
	}
	return t.writeUpdate(ctx, old, o, req)
}

func (t APIKeyTemplateClient) writeUpdate(ctx context.Context, old *PermissionTemplate, o PermissionTemplateOpts, req map[string]any) (*PermissionTemplate, *Response, error) {
	id := old.ID
	if o.Permissions == nil {
		o.Permissions = permissionIDs(old)
	}
	resp, err := t.request(ctx, http.MethodPut, fmt.Sprintf("%s/%d", templatePath, id), req, nil)
	if err != nil {
		return nil, resp, err
	}
	return t.confirm(ctx, id, o, resp)
}

func (t APIKeyTemplateClient) confirm(ctx context.Context, id int, o PermissionTemplateOpts, resp *Response) (*PermissionTemplate, *Response, error) {
	tpl, _, err := t.GetByID(ctx, id)
	if err != nil {
		return nil, resp, &APIKeyTemplateVerificationError{ID: id, ReadError: err}
	}
	if tpl.Name != o.Name || tpl.Descr != o.Descr || !equalScope(permissionIDs(tpl), o.Permissions) {
		return nil, resp, &APIKeyTemplateVerificationError{ID: id}
	}
	return tpl, resp, nil
}

// Delete verifies the template type before deleting it. An assigned
// template can return HTTP 409.
func (t APIKeyTemplateClient) Delete(ctx context.Context, id int) (*Response, error) {
	if _, resp, err := t.GetByID(ctx, id); err != nil {
		return resp, err
	}
	return t.request(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", templatePath, id), nil, nil)
}
