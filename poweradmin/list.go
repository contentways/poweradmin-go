// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// Keep the optional list extensions separate from the generated v5 client
// interfaces so existing implementations and test doubles remain compatible.

// ListWithOptions returns one page of filtered and sorted [Zone] values.
func (z *ZoneClient) ListWithOptions(ctx context.Context, opts ListOptions) ([]*Zone, *Response, error) {
	return z.list(ctx, opts.values())
}

// AllWithOptions collects matching [Zone] values from page one, preserving filters and sort order.
func (z *ZoneClient) AllWithOptions(ctx context.Context, opts ListOptions) ([]*Zone, error) {
	return collectPages(&opts, func() ([]*Zone, *Response, error) { return z.ListWithOptions(ctx, opts) })
}

// GetByEmail looks up a user by email address, ignoring case.
func (u *UserClient) GetByEmail(ctx context.Context, email string) (*User, *Response, error) {
	if strings.TrimSpace(email) == "" {
		return nil, nil, fmt.Errorf("poweradmin: email must not be empty")
	}
	opts := ListOptions{}
	match := func(item *User) bool { return strings.EqualFold(item.Email, email) }
	return findOne(&opts, func() ([]*User, *Response, error) {
		if opts.Query != "" {
			return u.ListWithOptions(ctx, opts)
		}
		q := opts.values()
		q.Set("email", email)
		users, resp, err := u.list(ctx, q)
		// Older servers can match email case-sensitively. Retry an empty
		// exact lookup via q, keeping the local full-address comparison.
		if err == nil && opts.Page == 1 && len(users) == 0 && resp.Meta.Pagination == nil {
			opts.Query = email
			return u.ListWithOptions(ctx, opts)
		}
		return users, resp, err
	}, match, "user", email)
}

// ListWithOptions returns one page of filtered and sorted [User] values.
func (u *UserClient) ListWithOptions(ctx context.Context, opts ListOptions) ([]*User, *Response, error) {
	return u.list(ctx, opts.values())
}

// AllWithOptions collects matching [User] values from page one, preserving filters and sort order.
func (u *UserClient) AllWithOptions(ctx context.Context, opts ListOptions) ([]*User, error) {
	return collectPages(&opts, func() ([]*User, *Response, error) { return u.ListWithOptions(ctx, opts) })
}

// MembersWithOptions returns one page of filtered and sorted [GroupMember] values.
func (g *GroupClient) MembersWithOptions(ctx context.Context, id int, opts ListOptions) ([]*GroupMember, *Response, error) {
	var result schema.GroupMemberListResponse
	resp, err := g.client.get(ctx, appendQuery(fmt.Sprintf("groups/%d/members", id), opts.values()), &result)
	if err != nil {
		return nil, resp, err
	}
	members := make([]*GroupMember, len(result.Members))
	for i, s := range result.Members {
		m := GroupMemberFromSchema(s)
		members[i] = &m
	}
	return members, resp, nil
}

// AllMembers collects matching [GroupMember] values from page one, preserving filters and sort order.
func (g *GroupClient) AllMembers(ctx context.Context, id int, opts ListOptions) ([]*GroupMember, error) {
	return collectPages(&opts, func() ([]*GroupMember, *Response, error) { return g.MembersWithOptions(ctx, id, opts) })
}

// ZonesWithOptions returns one page of filtered and sorted [GroupZone] values.
func (g *GroupClient) ZonesWithOptions(ctx context.Context, id int, opts ListOptions) ([]*GroupZone, *Response, error) {
	var result schema.GroupZoneListResponse
	resp, err := g.client.get(ctx, appendQuery(fmt.Sprintf("groups/%d/zones", id), opts.values()), &result)
	if err != nil {
		return nil, resp, err
	}
	zones := make([]*GroupZone, len(result.Zones))
	for i, s := range result.Zones {
		z := GroupZoneFromSchema(s)
		zones[i] = &z
	}
	return zones, resp, nil
}

// AllZones collects matching [GroupZone] values from page one, preserving filters and sort order.
func (g *GroupClient) AllZones(ctx context.Context, id int, opts ListOptions) ([]*GroupZone, error) {
	return collectPages(&opts, func() ([]*GroupZone, *Response, error) { return g.ZonesWithOptions(ctx, id, opts) })
}

// ListWithOptions returns one page of filtered and sorted [Group] values.
func (g *GroupClient) ListWithOptions(ctx context.Context, opts ListOptions) ([]*Group, *Response, error) {
	path := appendQuery("groups", opts.values())
	var result schema.GroupListResponse
	resp, err := g.client.get(ctx, path, &result)
	if err != nil {
		return nil, resp, err
	}
	groups := make([]*Group, len(result.Groups))
	for i, s := range result.Groups {
		group := GroupFromSchema(s)
		groups[i] = &group
	}
	return groups, resp, nil
}

// AllWithOptions collects matching [Group] values from page one, preserving filters and sort order.
func (g *GroupClient) AllWithOptions(ctx context.Context, opts ListOptions) ([]*Group, error) {
	return collectPages(&opts, func() ([]*Group, *Response, error) { return g.ListWithOptions(ctx, opts) })
}

// ListWithOptions returns one page of filtered and sorted [Permission] values.
func (p *PermissionClient) ListWithOptions(ctx context.Context, opts ListOptions) ([]*Permission, *Response, error) {
	path := appendQuery("permissions", opts.values())
	var result schema.PermissionListResponse
	resp, err := p.client.get(ctx, path, &result)
	if err != nil {
		return nil, resp, err
	}
	perms := make([]*Permission, len(result.Permissions))
	for i, s := range result.Permissions {
		perm := PermissionFromSchema(s)
		perms[i] = &perm
	}
	return perms, resp, nil
}

// AllWithOptions collects matching [Permission] values from page one, preserving filters and sort order.
func (p *PermissionClient) AllWithOptions(ctx context.Context, opts ListOptions) ([]*Permission, error) {
	return collectPages(&opts, func() ([]*Permission, *Response, error) { return p.ListWithOptions(ctx, opts) })
}

// ListWithOptions returns one page of filtered and sorted [Record] values.
func (r *RecordClient) ListWithOptions(ctx context.Context, zoneID int, opts RecordListOptions) ([]*Record, *Response, error) {
	v := recordQuery(opts.ListOptions, opts.Type, opts.Name, opts.Content, opts.Comment)
	path := appendQuery(fmt.Sprintf("zones/%d/records", zoneID), v)
	// Decode the comment for validation without changing the public v5 schema.
	var result struct {
		Records []struct {
			schema.Record
			Comment string `json:"comment"`
		} `json:"records"`
	}
	resp, err := r.client.get(ctx, path, &result)
	if err != nil {
		return nil, resp, err
	}
	records := make([]*Record, len(result.Records))
	for i, s := range result.Records {
		if err := checkRecordFilters(opts.Type, opts.Name, opts.Content, s.Type, s.Name, s.Content); err != nil {
			return nil, resp, err
		}
		if !matchesSubstring(s.Comment, opts.Comment) {
			return nil, resp, fmt.Errorf("%w: comment", ErrFilterMismatch)
		}
		rec := RecordFromSchema(s.Record)
		records[i] = &rec
	}
	return records, resp, nil
}

// AllWithOptions collects matching [Record] values from page one, preserving filters and sort order.
func (r *RecordClient) AllWithOptions(ctx context.Context, zoneID int, opts RecordListOptions) ([]*Record, error) {
	return collectPages(&opts.ListOptions, func() ([]*Record, *Response, error) { return r.ListWithOptions(ctx, zoneID, opts) })
}

// ListWithOptions returns one page of filtered and sorted [RRSet] values.
func (r *RRSetClient) ListWithOptions(ctx context.Context, zoneID int, opts RRSetListOptions) ([]*RRSet, *Response, error) {
	var result schema.RRSetListResponse
	q := recordQuery(opts.ListOptions, opts.Type, opts.Name, opts.Content, "")
	resp, err := r.client.get(ctx, appendQuery(fmt.Sprintf("zones/%d/rrsets", zoneID), q), &result)
	if err != nil {
		return nil, resp, err
	}
	rrsets := make([]*RRSet, len(result.RRSets))
	for i, s := range result.RRSets {
		if err := checkRecordFilters(opts.Type, opts.Name, "", s.Type, s.Name, ""); err != nil {
			return nil, resp, err
		}
		if strings.TrimSpace(opts.Content) != "" && !slices.ContainsFunc(s.Records, func(record schema.RRSetRecord) bool {
			return matchesSubstring(record.Content, opts.Content)
		}) {
			return nil, resp, fmt.Errorf("%w: content", ErrFilterMismatch)
		}
		rr := RRSetFromSchema(s)
		rrsets[i] = &rr
	}
	return rrsets, resp, nil
}

// All collects every [RRSet] across all pages.
func (r *RRSetClient) All(ctx context.Context, zoneID int) ([]*RRSet, error) {
	return r.AllWithOptions(ctx, zoneID, RRSetListOptions{})
}

// AllWithOptions collects matching [RRSet] values from page one, preserving filters and sort order.
func (r *RRSetClient) AllWithOptions(ctx context.Context, zoneID int, opts RRSetListOptions) ([]*RRSet, error) {
	return collectPages(&opts.ListOptions, func() ([]*RRSet, *Response, error) { return r.ListWithOptions(ctx, zoneID, opts) })
}

// ListWithOptions returns one page of filtered and sorted [PermissionTemplate] values.
func (c *PermissionTemplateClient) ListWithOptions(ctx context.Context, opts PermissionTemplateListOptions) ([]*PermissionTemplate, *Response, error) {
	q := opts.values()
	if opts.Type != "" {
		q.Set("type", opts.Type)
	}
	var result schema.PermissionTemplateListResponse
	resp, err := c.client.get(ctx, appendQuery("permission-templates", q), &result)
	if err != nil {
		return nil, resp, err
	}
	templates := make([]*PermissionTemplate, len(result.Templates))
	for i, s := range result.Templates {
		if err := checkType(opts.Type, s.TemplateType); err != nil {
			return nil, resp, err
		}
		tpl := PermissionTemplateFromSchema(s)
		templates[i] = &tpl
	}
	return templates, resp, nil
}

// All collects every [PermissionTemplate] across all pages.
func (c *PermissionTemplateClient) All(ctx context.Context) ([]*PermissionTemplate, error) {
	return c.AllWithOptions(ctx, PermissionTemplateListOptions{})
}

// AllWithOptions collects matching [PermissionTemplate] values from page one, preserving filters and sort order.
func (c *PermissionTemplateClient) AllWithOptions(ctx context.Context, opts PermissionTemplateListOptions) ([]*PermissionTemplate, error) {
	return collectPages(&opts.ListOptions, func() ([]*PermissionTemplate, *Response, error) { return c.ListWithOptions(ctx, opts) })
}

// ListWithOptions returns one page of filtered and sorted [ZoneTemplate] values.
func (c *ZoneTemplateClient) ListWithOptions(ctx context.Context, opts ListOptions) ([]*ZoneTemplate, *Response, error) {
	var result schema.ZoneTemplateListResponse
	resp, err := c.client.get(ctx, appendQuery("zone-templates", opts.values()), &result)
	if err != nil {
		return nil, resp, err
	}
	templates := make([]*ZoneTemplate, len(result.Templates))
	for i, s := range result.Templates {
		tpl := ZoneTemplateFromSchema(s)
		templates[i] = &tpl
	}
	return templates, resp, nil
}

// RecordsWithOptions returns one page of filtered and sorted [ZoneTemplateRecord] values.
func (c *ZoneTemplateClient) RecordsWithOptions(ctx context.Context, templateID int, opts ZoneTemplateRecordListOptions) ([]*ZoneTemplateRecord, *Response, error) {
	var result schema.ZoneTemplateRecordListResponse
	q := recordQuery(opts.ListOptions, opts.Type, opts.Name, opts.Content, "")
	resp, err := c.client.get(ctx, appendQuery(fmt.Sprintf("zone-templates/%d/records", templateID), q), &result)
	if err != nil {
		return nil, resp, err
	}
	records := make([]*ZoneTemplateRecord, len(result.Records))
	for i, s := range result.Records {
		if err := checkRecordFilters(opts.Type, opts.Name, opts.Content, s.Type, s.Name, s.Content); err != nil {
			return nil, resp, err
		}
		rec := ZoneTemplateRecordFromSchema(s)
		records[i] = &rec
	}
	return records, resp, nil
}

// AllRecords collects matching [ZoneTemplateRecord] values from page one, preserving filters and sort order.
func (c *ZoneTemplateClient) AllRecords(ctx context.Context, templateID int, opts ZoneTemplateRecordListOptions) ([]*ZoneTemplateRecord, error) {
	return collectPages(&opts.ListOptions, func() ([]*ZoneTemplateRecord, *Response, error) { return c.RecordsWithOptions(ctx, templateID, opts) })
}

// All collects every [ZoneTemplate] across all pages.
func (c *ZoneTemplateClient) All(ctx context.Context) ([]*ZoneTemplate, error) {
	return c.AllWithOptions(ctx, ListOptions{})
}

// AllWithOptions collects matching [ZoneTemplate] values from page one, preserving filters and sort order.
func (c *ZoneTemplateClient) AllWithOptions(ctx context.Context, opts ListOptions) ([]*ZoneTemplate, error) {
	return collectPages(&opts, func() ([]*ZoneTemplate, *Response, error) { return c.ListWithOptions(ctx, opts) })
}
