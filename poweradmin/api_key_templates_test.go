// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

var _ IAPIKeyTemplateClient = APIKeyTemplateClient{}

const keyTemplateFixture = `{"id":7,"template_type":"api_key","name":"dns","descr":"records","permissions":[{"id":43,"name":"view","descr":"view zones"}]}`

func TestAPIKeyTemplateLifecycle(t *testing.T) {
	var writes atomic.Int32
	c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Private", "hidden")
		if r.Method == "GET" {
			if r.URL.Path == "/api/v2/permission-templates" {
				if r.URL.Query().Get("type") != "api_key" || r.URL.Query().Get("q") != "dns" {
					t.Error(r.URL)
				}
				_, _ = fmt.Fprintf(w, `{"success":true,"data":{"templates":[%s]}}`, keyTemplateFixture)
				return
			}
			if r.URL.Path != "/api/v2/permission-templates/7" {
				t.Error(r.URL)
			}
			tpl := keyTemplateFixture
			if writes.Load() >= 3 {
				tpl = strings.Replace(tpl, `[{"id":43,"name":"view","descr":"view zones"}]`, "[]", 1)
			}
			_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, tpl)
			return
		}
		n := writes.Add(1)
		if r.Method == "DELETE" {
			_, _ = fmt.Fprint(w, `{"success":true,"data":null}`)
			return
		}
		var body map[string]any
		decodeBody(t, r, &body)
		if body["template_type"] != "api_key" {
			t.Error(body)
		}
		switch n {
		case 1:
			if r.Method != "POST" {
				t.Error(r.Method)
			}
			writeEnvelope(t, w, 201, map[string]int{"id": 7})
			return
		case 2:
			if _, ok := body["permissions"]; ok {
				t.Error("nil grants sent")
			}
		case 3:
			if a, ok := body["permissions"].([]any); !ok || len(a) != 0 {
				t.Error("explicit clear lost")
			}
		}
		_, _ = fmt.Fprint(w, `{"success":true,"data":null}`)
	})
	ctx := t.Context()
	templates := c.APIKey.PermissionTemplates()
	o := PermissionTemplateOpts{Name: "dns", Descr: "records", Permissions: []int{43}}
	tpl, resp, err := templates.Create(ctx, o)
	if err != nil || tpl.ID != 7 || len(tpl.Permissions) != 1 || resp.Request != nil || resp.Header != nil || resp.StatusCode != 201 {
		t.Fatal(tpl, resp, err)
	}
	all, err := templates.All(ctx, ListOptions{Query: "dns"})
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	tpl, _, err = templates.GetByName(ctx, "dns")
	if err != nil || tpl.ID != 7 {
		t.Fatal(tpl, err)
	}
	o.Permissions = nil
	tpl, _, err = templates.Update(ctx, 7, o)
	if err != nil || len(tpl.Permissions) != 1 {
		t.Fatal(tpl, err)
	}
	o.Permissions = []int{}
	tpl, _, err = templates.Update(ctx, 7, o)
	if err != nil || tpl.Permissions == nil || len(tpl.Permissions) != 0 {
		t.Fatal(tpl, err)
	}
	if _, err = templates.Delete(ctx, 7); err != nil || writes.Load() != 4 {
		t.Fatal(err)
	}
}

func TestAPIKeyTemplateRefuseWrongType(t *testing.T) {
	ctx := t.Context()
	for _, bad := range []string{
		strings.Replace(keyTemplateFixture, "api_key", "user", 1),
		strings.Replace(keyTemplateFixture, `"id":7`, `"id":6,"id":7`, 1),
		strings.Replace(keyTemplateFixture, `"permissions"`, `"missing"`, 1),
		strings.Replace(keyTemplateFixture, `"id":43`, `"id":42,"id":43`, 1),
	} {
		c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("unsafe write")
			}
			_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, bad)
		})
		templates := c.APIKey.PermissionTemplates()
		if _, err := templates.Delete(ctx, 7); err == nil {
			t.Fatal(bad)
		}
		if _, _, err := templates.Update(ctx, 7, PermissionTemplateOpts{Name: "dns", Descr: "records"}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestAPIKeyTemplateInvalid(t *testing.T) {
	ctx := t.Context()
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("request sent") })
	tpl := c.APIKey.PermissionTemplates()
	for _, o := range []PermissionTemplateOpts{{}, {Name: "dns", TemplateType: "user"}, {Name: "dns", Permissions: []int{0}}, {Name: "dns", Permissions: []int{43, 43}}, {Name: " bad"}} {
		if _, _, err := tpl.Create(ctx, o); !errors.Is(err, errKeyTemplate) {
			t.Fatal(err)
		}
		if _, _, err := tpl.Update(ctx, 7, o); !errors.Is(err, errKeyTemplate) {
			t.Fatal(err)
		}
	}
	if _, _, err := tpl.GetByID(ctx, 0); err == nil {
		t.Error("zero ID")
	}
	if _, _, err := tpl.GetByName(ctx, ""); err == nil {
		t.Error("empty name")
	}
	if _, _, err := tpl.List(ctx, ListOptions{}); err == nil {
		t.Error("HTTP")
	}
}

func TestAPIKeyTemplateVerification(t *testing.T) {
	for _, mode := range []string{"id", "grants", "readback", "redirect", "unavailable", "conflict"} {
		var writes atomic.Int32
		c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				if mode == "readback" {
					http.Error(w, "private", http.StatusInternalServerError)
					return
				}
				_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, keyTemplateFixture)
				return
			}
			writes.Add(1)
			switch mode {
			case "redirect":
				http.Redirect(w, r, "/private", http.StatusTemporaryRedirect)
			case "unavailable":
				http.Error(w, "private", http.StatusServiceUnavailable)
			case "conflict":
				http.Error(w, "private", http.StatusConflict)
			case "id":
				writeEnvelope(t, w, 201, nil)
			default:
				writeEnvelope(t, w, 201, map[string]int{"id": 7})
			}
		}, WithRetry(3))
		_, resp, err := c.APIKey.PermissionTemplates().Create(t.Context(), PermissionTemplateOpts{Name: "dns", Descr: "records"})
		if err == nil || strings.Contains(err.Error(), "private") || resp.Request != nil || writes.Load() != 1 {
			t.Fatal(mode, err)
		}
		if errors.Is(err, ErrAPIKeyTemplateUnconfirmed) != (mode != "conflict") {
			t.Fatal(mode, err)
		}
	}
}

func TestAPIKeyTemplateListChecks(t *testing.T) {
	for _, mode := range []string{"wrong type", "missing", "renamed", "write refused"} {
		c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "PUT" {
				http.Error(w, "denied", http.StatusForbidden)
				return
			}
			if r.URL.Path == "/api/v2/permission-templates" {
				switch mode {
				case "wrong type":
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"templates":[%s]}}`, strings.Replace(keyTemplateFixture, "api_key", "group", 1))
				case "missing":
					_, _ = fmt.Fprint(w, `{"success":true,"data":null}`)
				default:
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"templates":[%s]}}`, keyTemplateFixture)
				}
				return
			}
			_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, strings.Replace(keyTemplateFixture, "dns", "other", 1))
		})
		tpl := c.APIKey.PermissionTemplates()
		if mode == "write refused" {
			_, resp, err := tpl.Update(t.Context(), 7, PermissionTemplateOpts{Name: "dns", Descr: "records"})
			if resp == nil || resp.StatusCode != 403 || err == nil {
				t.Fatal(mode, resp, err)
			}
		} else if _, _, err := tpl.GetByName(t.Context(), "dns"); !errors.Is(err, errKeyTemplate) {
			t.Fatal(mode, err)
		}
	}
}

func TestAPIKeyTemplateUniqueLookup(t *testing.T) {
	for _, mode := range []string{"same-page", "next-page", "missing", "invalid", "later-error"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/api/v2/permission-templates" {
					t.Error("loaded an ambiguous template")
				}
				q := r.URL.Query()
				if q.Get("type") != "api_key" || q.Get("sort") != "id:asc" {
					t.Error(q)
				}
				other := strings.Replace(keyTemplateFixture, `"id":7`, `"id":8`, 1)
				switch mode {
				case "same-page":
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"templates":[%s,%s]}}`, keyTemplateFixture, other)
				case "next-page", "later-error":
					n := 1
					row := keyTemplateFixture
					if q.Get("page") == "2" {
						if mode == "later-error" {
							http.Error(w, "private", http.StatusForbidden)
							return
						}
						n = 2
						row = other
					}
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"templates":[%s]},"pagination":{"current_page":%d,"per_page":1,"total":2,"last_page":2}}`, row, n)
				default:
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"templates":[%s]}}`, strings.Replace(keyTemplateFixture, "dns", "private-other", 1))
				}
			})
			name := "dns"
			if mode == "missing" {
				name = "private"
			}
			if mode == "invalid" {
				name = "private\ninput"
			}
			got, _, err := c.APIKey.PermissionTemplates().GetByName(t.Context(), name)
			if got != nil || err == nil || strings.Contains(err.Error(), "private") {
				t.Fatal(got, err)
			}
			switch mode {
			case "same-page", "next-page":
				if !errors.Is(err, ErrAmbiguousAPIKeyTemplate) {
					t.Fatal(err)
				}
			case "missing":
				if !IsNotFound(err) {
					t.Fatal(err)
				}
			case "invalid":
				if calls.Load() != 0 {
					t.Fatal("sent invalid name")
				}
			case "later-error":
				if calls.Load() != 2 || errors.Is(err, ErrAmbiguousAPIKeyTemplate) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAPIKeyTemplateFields(t *testing.T) {
	valid := PermissionTemplateOpts{Name: strings.Repeat("ü", 128), Descr: strings.Repeat("界", 1024)}
	if _, err := keyTemplateRequest(valid); err != nil {
		t.Fatal(err)
	}
	for _, o := range []PermissionTemplateOpts{{Name: valid.Name + "a", Descr: "ok"}, {Name: "dns", Descr: valid.Descr + "a"}, {Name: "dns"}, {Name: "dns", Descr: "  "}, {Name: "dns", Descr: "0"}, {Name: "0", Descr: "ok"}, {Name: "dns", Descr: "bad\x00data"}, {Name: "dns", Descr: "ok", Permissions: []int{1, 1}}, {Name: "dns", Descr: "ok", Permissions: []int{-1}}, {Name: "dns", Descr: "ok", TemplateType: "user"}} {
		if _, err := keyTemplateRequest(o); err == nil {
			t.Error("accepted invalid template")
		}
	}
	for _, part := range []string{"", `"descr":null,`, `"descr":"",`, `"descr":"  ",`} {
		raw := strings.Replace(keyTemplateFixture, `"descr":"records",`, part, 1)
		if _, err := decodeKeyTemplate([]byte(raw), 7); err == nil {
			t.Error(raw)
		}
	}
}

func TestAPIKeyTemplateWriteConfirmation(t *testing.T) {
	for _, mode := range []string{"delete", "update", "create", "denied-read", "changed"} {
		t.Run(mode, func(t *testing.T) {
			c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodGet:
					if mode == "denied-read" {
						http.Error(w, "private", http.StatusForbidden)
						return
					}
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, keyTemplateFixture)
				case http.MethodPost:
					if mode == "create" {
						writeEnvelope(t, w, 201, map[string]any{"id": 7, "created": false})
						return
					}
					writeEnvelope(t, w, 201, map[string]int{"id": 7})
				case http.MethodPut:
					writeEnvelope(t, w, 200, map[string]bool{"updated": false})
				case http.MethodDelete:
					writeEnvelope(t, w, 200, map[string]bool{"deleted": false})
				}
			})
			tpl := c.APIKey.PermissionTemplates()
			o := PermissionTemplateOpts{Name: "dns", Descr: "records"}
			var err error
			var resp *Response
			switch mode {
			case "delete":
				resp, err = tpl.Delete(t.Context(), 7)
			case "update":
				_, resp, err = tpl.Update(t.Context(), 7, o)
			default:
				_, resp, err = tpl.Create(t.Context(), o)
			}
			if !errors.Is(err, ErrAPIKeyTemplateUnconfirmed) || strings.Contains(err.Error(), "private") {
				t.Fatal(err)
			}
			if mode == "denied-read" || mode == "changed" {
				v, ok := errors.AsType[*APIKeyTemplateVerificationError](err)
				if !ok || v.ID != 7 || resp.StatusCode != 201 {
					t.Fatal(resp, err)
				}
				if _, ok := errors.AsType[*APIError](err); ok {
					t.Fatal("confused readback with write failure")
				}
				if mode == "denied-read" {
					if api, ok := errors.AsType[*APIError](v.ReadError); !ok || api.StatusCode != 403 {
						t.Fatal(v.ReadError)
					}
				} else if v.ReadError != nil {
					t.Fatal(v.ReadError)
				}
			}
		})
	}
}
