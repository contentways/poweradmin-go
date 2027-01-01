// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"fmt"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// PermissionTemplate represents a named bundle of permissions that can be
// assigned to a user, group or API key on servers that support key templates.
type PermissionTemplate struct {
	ID           int
	Name         string
	Descr        string
	TemplateType string // "user", "group" or "api_key"
	Permissions  []Permission
}

// PermissionTemplateOpts configures a create or update request.
type PermissionTemplateOpts struct {
	Name         string
	Descr        string
	TemplateType string // "user" (default), "group" or "api_key"
	Permissions  []int  // permission IDs to assign
}

// PermissionTemplateClient provides access to the permission-template endpoints.
type PermissionTemplateClient struct {
	client *Client
}

// GetByName returns a single [PermissionTemplate] by name.
// Searches by substring and verifies the exact name on each page.
// Note: list responses do not include the full permission list — call
// [PermissionTemplateClient.GetByID] on the result to get permissions.
func (c *PermissionTemplateClient) GetByName(ctx context.Context, name string) (*PermissionTemplate, *Response, error) {
	opts := ListOptions{Query: name}
	return findOne(&opts, func() ([]*PermissionTemplate, *Response, error) {
		return c.ListWithOptions(ctx, PermissionTemplateListOptions{ListOptions: opts})
	}, func(item *PermissionTemplate) bool { return item.Name == name }, "permission template", name)
}

// GetByID returns a single [PermissionTemplate] with its full permission list.
func (c *PermissionTemplateClient) GetByID(ctx context.Context, id int) (*PermissionTemplate, *Response, error) {
	var result schema.PermissionTemplateResponse
	resp, err := c.client.get(ctx, fmt.Sprintf("permission-templates/%d", id), &result)
	if err != nil {
		return nil, resp, err
	}
	tpl := PermissionTemplateFromSchema(result.Template)
	return &tpl, resp, nil
}

// List returns all [PermissionTemplate]s. The permission list is typically not
// populated in list responses — use [PermissionTemplateClient.GetByID] for that.
func (c *PermissionTemplateClient) List(ctx context.Context) ([]*PermissionTemplate, *Response, error) {
	return c.ListWithOptions(ctx, PermissionTemplateListOptions{})
}

// Create creates a new [PermissionTemplate].
func (c *PermissionTemplateClient) Create(ctx context.Context, opts PermissionTemplateOpts) (*PermissionTemplate, *Response, error) {
	req := schema.PermissionTemplateRequest{
		Name:         opts.Name,
		Descr:        opts.Descr,
		TemplateType: opts.TemplateType,
		Permissions:  opts.Permissions,
	}
	// The create endpoint returns an empty body, so look the new template up by
	// name. That list lookup omits the permission list — call GetByID on the
	// result if you need it.
	resp, err := c.client.post(ctx, "permission-templates", req, nil)
	if err != nil {
		return nil, resp, err
	}
	tpl, _, err := c.GetByName(ctx, opts.Name)
	if err != nil {
		return nil, resp, err
	}
	return tpl, resp, nil
}

// Update updates an existing [PermissionTemplate].
func (c *PermissionTemplateClient) Update(ctx context.Context, id int, opts PermissionTemplateOpts) (*PermissionTemplate, *Response, error) {
	req := schema.PermissionTemplateRequest{
		Name:         opts.Name,
		Descr:        opts.Descr,
		TemplateType: opts.TemplateType,
		Permissions:  opts.Permissions,
	}
	// The update endpoint returns an empty body; read the updated template back
	// by ID so callers get the persisted state, including its permissions.
	resp, err := c.client.put(ctx, fmt.Sprintf("permission-templates/%d", id), req, nil)
	if err != nil {
		return nil, resp, err
	}
	tpl, _, err := c.GetByID(ctx, id)
	if err != nil {
		return nil, resp, err
	}
	return tpl, resp, nil
}

// Delete deletes a [PermissionTemplate].
func (c *PermissionTemplateClient) Delete(ctx context.Context, id int) (*Response, error) {
	return c.client.delete(ctx, fmt.Sprintf("permission-templates/%d", id))
}
