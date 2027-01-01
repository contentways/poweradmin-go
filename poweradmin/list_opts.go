// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ListOpts controls pagination for the original v5 List methods.
type ListOpts struct {
	Page    int
	PerPage int
}

func (o ListOpts) options() ListOptions {
	return ListOptions{Page: o.Page, PerPage: o.PerPage}
}

func (o ListOpts) values() url.Values {
	v := url.Values{}
	if o.Page > 0 {
		v.Set("page", strconv.Itoa(o.Page))
	}
	if o.PerPage > 0 {
		v.Set("per_page", strconv.Itoa(o.PerPage))
	}
	return v
}

// ListOptions controls server-side filtering, sorting and pagination.
// A zero value requests the API's default page and size.
type ListOptions struct {
	Page    int
	PerPage int
	Query   string // Case-insensitive substring search (q).
	Sort    string // Comma-separated fields with optional :asc or :desc, e.g. "name:desc,id".
}

// values renders the options as query parameters.
func (o ListOptions) values() url.Values {
	v := ListOpts{Page: o.Page, PerPage: o.PerPage}.values()
	if o.Query != "" {
		v.Set("q", o.Query)
	}
	if o.Sort != "" {
		v.Set("sort", o.Sort)
	}
	return v
}

// appendQuery returns path with the encoded query appended (if any).
func appendQuery(path string, v url.Values) string {
	q := v.Encode()
	if q == "" {
		return path
	}
	if containsRune(path, '?') {
		return path + "&" + q
	}
	return path + "?" + q
}

func containsRune(s string, r rune) bool {
	for _, c := range s {
		if c == r {
			return true
		}
	}
	return false
}

// RecordListOptions combines list options with an exact DNS type and
// case-insensitive substring filters for name, content and comment.
type RecordListOptions struct {
	ListOptions
	Type    string
	Name    string
	Content string
	Comment string
}

// RRSetListOptions filters RRSets by exact type and substrings in the name
// and record content. Content matches retain the whole RRSet.
type RRSetListOptions struct {
	ListOptions
	Type    string
	Name    string
	Content string
}

// ZoneTemplateRecordListOptions filters records belonging to a zone template.
type ZoneTemplateRecordListOptions struct {
	ListOptions
	Type    string
	Name    string
	Content string
}

// PermissionTemplateListOptions optionally limits templates to "user", "group" or "api_key".
type PermissionTemplateListOptions struct {
	ListOptions
	Type string
}

func recordQuery(opts ListOptions, typ, name, content, comment string) url.Values {
	v := opts.values()
	if typ != "" {
		v.Set("type", typ)
	}
	if name != "" {
		v.Set("name", name)
	}
	if content != "" {
		v.Set("content", content)
	}
	if comment != "" {
		v.Set("comment", comment)
	}
	return v
}

// ErrFilterMismatch indicates that a server returned an item that
// contradicts a requested filter, e.g. an older API ignoring type.
var ErrFilterMismatch = errors.New("poweradmin: response does not match the requested filter")

func matchesSubstring(value, filter string) bool {
	filter = strings.TrimSpace(filter)
	return filter == "" || strings.Contains(strings.ToLower(value), strings.ToLower(filter))
}

func checkRecordFilters(typ, name, content, gotType, gotName, gotContent string) error {
	if err := checkType(typ, gotType); err != nil {
		return err
	}
	if !matchesSubstring(gotName, name) {
		return fmt.Errorf("%w: name", ErrFilterMismatch)
	}
	if !matchesSubstring(gotContent, content) {
		return fmt.Errorf("%w: content", ErrFilterMismatch)
	}
	return nil
}

func checkType(want, got string) error {
	if want = strings.TrimSpace(want); want != "" && !strings.EqualFold(want, got) {
		return fmt.Errorf("%w: type", ErrFilterMismatch)
	}
	return nil
}

// walkPages updates only the caller's local copy of the options. Older
// servers can return a single unpaginated response even with per_page set.
func walkPages[T any](opts *ListOptions, fetch func() ([]*T, *Response, error), visit func([]*T) bool) (*Response, error) {
	if opts.PerPage <= 0 {
		opts.PerPage = 100
	}
	var first Pagination
	for opts.Page = 1; ; opts.Page++ {
		items, resp, err := fetch()
		if err != nil {
			return resp, err
		}
		page := resp.Meta.Pagination
		if page == nil {
			if opts.Page != 1 {
				return resp, fmt.Errorf("poweradmin: missing pagination on page %d", opts.Page)
			}
			visit(items)
			return resp, nil
		}
		if page.Page != opts.Page {
			return resp, fmt.Errorf("poweradmin: requested page %d, received page %d", opts.Page, page.Page)
		}
		// Older user lists may report zero pages for an empty result.
		if page.Page == 1 && page.Total == 0 && page.LastPage == 0 && len(items) == 0 && page.PerPage >= 0 {
			return resp, nil
		}
		if page.Total < 0 || page.PerPage <= 0 || page.LastPage < page.Page || page.LastPage != 1+(max(1, page.Total)-1)/page.PerPage {
			return resp, fmt.Errorf("poweradmin: invalid pagination on page %d", opts.Page)
		}
		if opts.Page == 1 {
			first = *page
		} else if page.Total != first.Total || page.PerPage != first.PerPage {
			return resp, fmt.Errorf("poweradmin: pagination changed on page %d", opts.Page)
		}
		if len(items) != min(page.PerPage, page.Total-(page.Page-1)*page.PerPage) {
			return resp, fmt.Errorf("poweradmin: unexpected item count on page %d", opts.Page)
		}
		if !visit(items) || page.Page == page.LastPage {
			return resp, nil
		}
	}
}

func collectPages[T any](opts *ListOptions, fetch func() ([]*T, *Response, error)) ([]*T, error) {
	var all []*T
	_, err := walkPages(opts, fetch, func(items []*T) bool {
		all = append(all, items...)
		return true
	})
	if err != nil {
		return nil, err
	}
	return all, nil
}

// Verify exact matches locally because older servers may ignore filters.
func findOne[T any](opts *ListOptions, fetch func() ([]*T, *Response, error), match func(*T) bool, resource, value string) (*T, *Response, error) {
	var found *T
	resp, err := walkPages(opts, fetch, func(items []*T) bool {
		for _, item := range items {
			if match(item) {
				found = item
				return false
			}
		}
		return true
	})
	if err == nil && found == nil {
		err = &APIError{StatusCode: 404, Message: fmt.Sprintf("%s not found: %s", resource, value)}
	}
	return found, resp, err
}
