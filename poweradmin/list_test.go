// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Exercise both query encoding and decoding across the envelope's pages.
func checkListPages[T any](t *testing.T, path, key, field, sort string, filters url.Values, fetch func(*Client, ListOptions) ([]*T, error), value func(*T) string) {
	t.Helper()
	t.Run(path, func(t *testing.T) {
		opts := ListOptions{Page: 9, PerPage: 1, Query: "münchen + & #/?", Sort: sort}
		before := opts
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			page, err := strconv.Atoi(q.Get("page"))
			if err != nil || page < 1 || page > 2 {
				t.Errorf("unexpected page: %s", r.URL)
				w.WriteHeader(400)
				return
			}
			want := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"1"}, "q": {opts.Query}, "sort": {sort}}
			maps.Copy(want, filters)
			if r.Method != "GET" || r.URL.Path != "/api/v2/"+path || !reflect.DeepEqual(q, want) {
				t.Errorf("got %s %s, want GET %s?%s", r.Method, r.URL, path, want.Encode())
			}
			row := map[string]any{field: filters.Get("name") + strconv.Itoa(page)}
			if key == "templates" {
				row["template_type"] = filters.Get("type")
			} else {
				row["type"] = filters.Get("type")
			}
			if key == "records" {
				row["comment"] = filters.Get("comment")
				row["content"] = filters.Get("content")
			}
			if key == "rrsets" {
				row["records"] = []map[string]string{{"content": "other"}, {"content": filters.Get("content")}}
			}
			data := map[string]any{key: []map[string]any{row}}
			writeEnvelopeWithPagination(t, w, 200, data, map[string]int{"current_page": page, "per_page": 1, "total": 2, "last_page": 2})
		})
		items, err := fetch(c, opts)
		if err != nil || len(items) != 2 || value(items[0]) != filters.Get("name")+"1" || value(items[1]) != filters.Get("name")+"2" {
			t.Fatalf("items=%+v err=%v", items, err)
		}
		if opts != before {
			t.Fatal("options changed")
		}
	})
}

func TestFilteredPages(t *testing.T) {
	ctx := t.Context()
	checkListPages(t, "zones", "zones", "name", "type:asc,id:desc", nil, func(c *Client, o ListOptions) ([]*Zone, error) {
		return c.Zone.AllWithOptions(ctx, o)
	}, func(v *Zone) string { return v.Name })
	checkListPages(t, "users", "users", "username", "username:desc", nil, func(c *Client, o ListOptions) ([]*User, error) {
		return c.User.AllWithOptions(ctx, o)
	}, func(v *User) string { return v.Username })
	checkListPages(t, "permissions", "permissions", "name", "name", nil, func(c *Client, o ListOptions) ([]*Permission, error) {
		return c.Permission.AllWithOptions(ctx, o)
	}, func(v *Permission) string { return v.Name })
	checkListPages(t, "permission-templates", "templates", "name", "template_type,name", url.Values{"type": {"group"}}, func(c *Client, o ListOptions) ([]*PermissionTemplate, error) {
		return c.PermissionTemplate.AllWithOptions(ctx, PermissionTemplateListOptions{ListOptions: o, Type: "group"})
	}, func(v *PermissionTemplate) string { return v.Name })
	checkListPages(t, "groups", "groups", "name", "zone_count:desc,name", nil, func(c *Client, o ListOptions) ([]*Group, error) {
		return c.Group.AllWithOptions(ctx, o)
	}, func(v *Group) string { return v.Name })
	checkListPages(t, "groups/3/members", "members", "username", "joined_at:desc", nil, func(c *Client, o ListOptions) ([]*GroupMember, error) {
		return c.Group.AllMembers(ctx, 3, o)
	}, func(v *GroupMember) string { return v.Username })
	checkListPages(t, "groups/3/zones", "zones", "zone_name", "zone_name", nil, func(c *Client, o ListOptions) ([]*GroupZone, error) {
		return c.Group.AllZones(ctx, 3, o)
	}, func(v *GroupZone) string { return v.ZoneName })
	checkListPages(t, "zone-templates", "templates", "name", "zones_linked", nil, func(c *Client, o ListOptions) ([]*ZoneTemplate, error) {
		return c.ZoneTemplate.AllWithOptions(ctx, o)
	}, func(v *ZoneTemplate) string { return v.Name })
	filters := url.Values{"type": {"TXT"}, "name": {"_test"}, "content": {"a=b&c +"}}
	checkListPages(t, "zone-templates/4/records", "records", "name", "ttl:desc", filters, func(c *Client, o ListOptions) ([]*ZoneTemplateRecord, error) {
		return c.ZoneTemplate.AllRecords(ctx, 4, ZoneTemplateRecordListOptions{ListOptions: o, Name: "_test", Type: "TXT", Content: "a=b&c +"})
	}, func(v *ZoneTemplateRecord) string { return v.Name })
	checkListPages(t, "zones/5/rrsets", "rrsets", "name", "ttl:desc,type", filters, func(c *Client, o ListOptions) ([]*RRSet, error) {
		return c.RRSet.AllWithOptions(ctx, 5, RRSetListOptions{ListOptions: o, Name: "_test", Type: "TXT", Content: "a=b&c +"})
	}, func(v *RRSet) string { return v.Name })
	filters.Set("comment", "team #2")
	checkListPages(t, "zones/5/records", "records", "name", "priority,ttl:desc", filters, func(c *Client, o ListOptions) ([]*Record, error) {
		return c.Record.AllWithOptions(ctx, 5, RecordListOptions{ListOptions: o, Name: "_test", Type: "TXT", Content: "a=b&c +", Comment: "team #2"})
	}, func(v *Record) string { return v.Name })
}

func TestListWithOptionsSinglePage(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "page=3&per_page=5&sort=name%3Adesc" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"rrsets": []any{}}, map[string]int{"current_page": 3, "per_page": 5, "last_page": 2, "total": 9})
	})
	rows, resp, err := c.RRSet.ListWithOptions(t.Context(), 42, RRSetListOptions{ListOptions: ListOptions{Page: 3, PerPage: 5, Sort: "name:desc"}})
	if err != nil || len(rows) != 0 || resp.Meta.Pagination == nil || *resp.Meta.Pagination != (Pagination{Page: 3, PerPage: 5, Total: 9, LastPage: 2}) {
		t.Fatalf("unexpected page: %+v %v", resp, err)
	}
}

func TestUnpagedFallback(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "page=1&per_page=100" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		writeEnvelope(t, w, 200, map[string]any{"templates": []any{map[string]string{"name": "legacy"}}, "rrsets": []any{map[string]string{"name": "legacy"}}})
	})
	if rows, err := c.RRSet.All(t.Context(), 1); err != nil || len(rows) != 1 {
		t.Errorf("rrsets: %v %v", rows, err)
	}
	if rows, err := c.PermissionTemplate.All(t.Context()); err != nil || len(rows) != 1 {
		t.Errorf("permission templates: %v %v", rows, err)
	}
	if rows, err := c.ZoneTemplate.All(t.Context()); err != nil || len(rows) != 1 {
		t.Errorf("zone templates: %v %v", rows, err)
	}
}

func TestListStopsOnPageErrors(t *testing.T) {
	for _, mode := range []string{"repeated", "forbidden", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("page") != "1" {
					if r.URL.Query().Get("page") != "2" {
						t.Error("unexpected page", r.URL)
						writeError(t, w, 400, "unexpected page")
						return
					}
					if mode == "forbidden" {
						writeError(t, w, 403, "permission revoked")
						return
					}
					if mode == "canceled" {
						cancel()
						<-r.Context().Done()
						return
					}
				}
				writeEnvelopeWithPagination(t, w, 200, map[string]any{"zones": []any{map[string]string{"name": "partial"}}}, map[string]int{"current_page": 1, "per_page": 1, "total": 2, "last_page": 2})
			})
			rows, err := c.Zone.All(ctx)
			if rows != nil || err == nil {
				t.Fatalf("expected no partial result: %+v %v", rows, err)
			}
			switch mode {
			case "repeated":
				if !strings.Contains(err.Error(), "requested page 2") {
					t.Fatal(err)
				}
			case "forbidden":
				var api *APIError
				if !errors.As(err, &api) || api.StatusCode != 403 {
					t.Fatal(err)
				}
			case "canceled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestExactLookupsAcrossPages(t *testing.T) {
	const name = "dev+ops@example.org"
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		key, field, filter := "templates", "name", "q"
		switch r.URL.Path {
		case "/api/v2/users":
			key, field, filter = "users", "email", "email"
		case "/api/v2/groups":
			key = "groups"
		}
		if r.URL.Query().Get(filter) != name {
			t.Errorf("wrong filter: %s", r.URL)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		val := name
		if page == 1 {
			val += ".other"
		}
		if page > 2 {
			t.Error("read beyond exact match")
		}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{key: []any{map[string]string{field: val}}}, map[string]int{"current_page": page, "per_page": 1, "total": 3, "last_page": 3})
	})
	ctx := t.Context()
	if v, _, err := c.User.GetByEmail(ctx, name); err != nil || v.Email != name {
		t.Errorf("email %v %v", v, err)
	}
	if v, _, err := c.Group.GetByName(ctx, name); err != nil || v.Name != name {
		t.Errorf("group %v %v", v, err)
	}
	if v, _, err := c.ZoneTemplate.GetByName(ctx, name); err != nil || v.Name != name {
		t.Errorf("zone template %v %v", v, err)
	}
	if v, _, err := c.PermissionTemplate.GetByName(ctx, name); err != nil || v.Name != name {
		t.Errorf("permission template %v %v", v, err)
	}
}

// Positional literals in v5 callers must keep compiling with their old layout.
func TestV5ListOptions(t *testing.T) {
	page := ListOpts{2, 25}
	records := RecordListOpts{page, "MX"}
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		want := "page=2&per_page=25"
		if r.URL.Path == "/api/v2/zones/5/records" {
			want += "&type=MX"
		}
		if r.URL.RawQuery != want {
			t.Errorf("unexpected query %s", r.URL)
		}
		writeEnvelope(t, w, 200, map[string]any{"zones": []any{}, "records": []any{}})
	})
	if _, _, err := c.Zone.List(t.Context(), page); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Record.List(t.Context(), 5, records); err != nil {
		t.Fatal(err)
	}
}

func TestGetByEmailValidation(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(r.URL.Query().Get("email")) == "" {
			t.Error("empty lookup reached server")
		}
		writeEnvelope(t, w, 200, map[string]any{"users": []map[string]string{{"email": "Dev@Example.org"}}})
	})
	for _, v := range []string{"", "  \t"} {
		if u, resp, err := c.User.GetByEmail(t.Context(), v); u != nil || resp != nil || err == nil {
			t.Errorf("empty lookup: %v %v %v", u, resp, err)
		}
	}
	if u, _, err := c.User.GetByEmail(t.Context(), "dev@example.org"); err != nil || u.Email != "Dev@Example.org" {
		t.Fatalf("case-insensitive lookup: %v %v", u, err)
	}
	if u, _, err := c.User.GetByEmail(t.Context(), "other@example.org"); u != nil || !IsNotFound(err) {
		t.Fatalf("unrelated address: %v %v", u, err)
	}
}

func TestIgnoredTypeFilters(t *testing.T) {
	ctx := t.Context()
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(t, w, 200, map[string]any{
			"templates": []map[string]string{{"template_type": "group"}, {"template_type": "user"}},
			"records":   []map[string]string{{"type": "A"}},
			"rrsets":    []map[string]string{{"type": "AAAA"}},
		})
	})
	check := func(rows int, resp *Response, err error) {
		t.Helper()
		if rows != 0 || resp == nil || !errors.Is(err, ErrFilterMismatch) {
			t.Errorf("got %d rows, resp=%v, err=%v", rows, resp, err)
		}
	}
	templates, resp, err := c.PermissionTemplate.ListWithOptions(ctx, PermissionTemplateListOptions{Type: "group"})
	check(len(templates), resp, err)
	records, resp, err := c.Record.ListWithOptions(ctx, 1, RecordListOptions{Type: "MX"})
	check(len(records), resp, err)
	sets, resp, err := c.RRSet.ListWithOptions(ctx, 1, RRSetListOptions{Type: "MX"})
	check(len(sets), resp, err)
	items, resp, err := c.ZoneTemplate.RecordsWithOptions(ctx, 1, ZoneTemplateRecordListOptions{Type: "MX"})
	check(len(items), resp, err)
	if rows, err := c.Record.AllWithOptions(ctx, 1, RecordListOptions{Type: "a"}); err != nil || len(rows) != 1 {
		t.Errorf("DNS case: %v %v", rows, err)
	}
}

func TestPaginationConsistency(t *testing.T) {
	for _, mode := range []string{"missing", "negative", "zero size", "past end", "changed total", "short page", "wrong last page"} {
		t.Run(mode, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				meta := map[string]int{"current_page": page, "per_page": 1, "last_page": 3, "total": 3}
				data := map[string]any{"zones": []map[string]string{{"name": "test"}}}
				if page != 1 {
					if page != 2 {
						t.Error("read beyond invalid page")
						writeError(t, w, 400, "unexpected page")
						return
					}
					switch mode {
					case "missing":
						writeEnvelope(t, w, 200, data)
						return
					case "negative":
						meta["total"] = -1
					case "zero size":
						meta["per_page"] = 0
					case "past end":
						meta["last_page"] = 1
					case "changed total":
						meta["total"] = 2
						meta["last_page"] = 2
					case "short page":
						data["zones"] = []any{}
					case "wrong last page":
						meta["last_page"] = 2
					}
				}
				writeEnvelopeWithPagination(t, w, 200, data, meta)
			})
			if rows, err := c.Zone.All(t.Context()); rows != nil || err == nil {
				t.Errorf("partial result: %v %v", rows, err)
			}
		})
	}
}

func TestEmptyLegacyUserPage(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"users": []any{}}, map[string]int{"current_page": 1, "per_page": 100, "last_page": 0, "total": 0})
	})
	if rows, err := c.User.All(t.Context()); len(rows) != 0 || err != nil {
		t.Fatalf("empty page: %v %v", rows, err)
	}
}

func TestEmailFallbackOnLegacyServer(t *testing.T) {
	const email = "DEV@example.org"
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("email") == email && !q.Has("q") {
			writeEnvelope(t, w, 200, map[string]any{"users": []any{}})
			return
		}
		if q.Has("email") || q.Get("q") != email {
			t.Errorf("fallback query: %v", q)
		}
		page, _ := strconv.Atoi(q.Get("page"))
		val := "dev@example.org"
		if page == 1 {
			val += ".other"
		}
		writeEnvelopeWithPagination(t, w, 200, map[string]any{"users": []map[string]string{{"email": val}}}, map[string]int{"current_page": page, "per_page": 1, "last_page": 2, "total": 2})
	})
	u, _, err := c.User.GetByEmail(t.Context(), email)
	if err != nil || u.Email != "dev@example.org" {
		t.Fatalf("legacy lookup: %v %v", u, err)
	}
}

func TestEmailLookupPreservesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("q") {
			t.Error("unexpected fallback")
		}
		writeError(t, w, 403, "forbidden")
	})
	u, resp, err := c.User.GetByEmail(t.Context(), "user@example.org")
	var api *APIError
	if u != nil || resp == nil || !errors.As(err, &api) || api.StatusCode != 403 {
		t.Fatalf("lookup: %v %v %v", u, resp, err)
	}
}

func TestIgnoredRecordFilters(t *testing.T) {
	ctx := t.Context()
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(t, w, 200, map[string]any{
			"records": []map[string]any{{"name": "WWW.example.org", "content": "192.0.2.1", "comment": nil}},
			"rrsets":  []map[string]any{{"name": "WWW.example.org", "records": []map[string]string{{"content": "192.0.2.1"}}}},
		})
	})
	for _, opts := range []RecordListOptions{{Name: "api"}, {Content: "192.0.2.2"}, {Comment: "private"}} {
		if rows, err := c.Record.AllWithOptions(ctx, 1, opts); rows != nil || !errors.Is(err, ErrFilterMismatch) {
			t.Errorf("records: %v %v", rows, err)
		}
	}
	if rows, err := c.RRSet.AllWithOptions(ctx, 1, RRSetListOptions{Content: "192.0.2.2"}); rows != nil || !errors.Is(err, ErrFilterMismatch) {
		t.Errorf("rrsets: %v %v", rows, err)
	}
	if rows, err := c.ZoneTemplate.AllRecords(ctx, 1, ZoneTemplateRecordListOptions{Name: "api"}); rows != nil || !errors.Is(err, ErrFilterMismatch) {
		t.Errorf("template: %v %v", rows, err)
	}
	if rows, err := c.Record.AllWithOptions(ctx, 1, RecordListOptions{Name: " www ", Content: "192.0."}); len(rows) != 1 || err != nil {
		t.Errorf("substring match: %v %v", rows, err)
	}
}
