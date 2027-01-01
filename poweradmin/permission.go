// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"fmt"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// Permission represents a Poweradmin permission.
type Permission struct {
	ID    int
	Name  string
	Descr string
}

// PermissionClient provides access to the permission-related Poweradmin API endpoints.
type PermissionClient struct {
	client *Client
}

// GetByID returns a single [Permission] by ID.
func (p *PermissionClient) GetByID(ctx context.Context, id int) (*Permission, *Response, error) {
	var result schema.PermissionResponse
	resp, err := p.client.get(ctx, fmt.Sprintf("permissions/%d", id), &result)
	if err != nil {
		return nil, resp, err
	}
	perm := PermissionFromSchema(result.Permission)
	return &perm, resp, nil
}

// List returns one page of [Permission]s.
func (p *PermissionClient) List(ctx context.Context, opts ListOpts) ([]*Permission, *Response, error) {
	return p.ListWithOptions(ctx, opts.options())
}

// All returns all [Permission]s across all pages.
func (p *PermissionClient) All(ctx context.Context) ([]*Permission, error) {
	return p.AllWithOptions(ctx, ListOptions{})
}
