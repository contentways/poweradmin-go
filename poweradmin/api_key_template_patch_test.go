// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestAPIKeyTemplatePatch(t *testing.T) {
	var reads, writes atomic.Int32
	c := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			reads.Add(1)
			_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, keyTemplateFixture)
			return
		}
		writes.Add(1)
		var body map[string]any
		decodeBody(t, r, &body)
		if r.Method != "PUT" || body["name"] != "dns" || body["descr"] != "records" || body["template_type"] != "api_key" {
			t.Error(body)
		}
		if writes.Load() == 1 && body["permissions"] != nil {
			t.Error("permissions should be omitted")
		}
		_, _ = fmt.Fprint(w, `{"success":true,"data":null}`)
	})
	client := c.APIKey.PermissionTemplates()
	if _, _, err := client.Patch(t.Context(), 7, APIKeyTemplatePatch{}); err == nil || reads.Load() != 0 {
		t.Fatal(err)
	}
	prev := &PermissionTemplate{ID: 7, TemplateType: "api_key", Name: "old", Descr: "records", Permissions: []Permission{{ID: 43}}}
	patch := APIKeyTemplatePatch{Expected: prev, Descr: new("records")}
	if _, _, err := client.Patch(t.Context(), 7, patch); !errors.Is(err, ErrAPIKeyTemplateConflict) || writes.Load() != 0 {
		t.Fatal(err)
	}
	prev.Name = "dns"
	if _, _, err := client.Patch(t.Context(), 7, patch); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Patch(t.Context(), 7, APIKeyTemplatePatch{Permissions: []int{43}}); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 5 || writes.Load() != 2 {
		t.Fatal(reads.Load(), writes.Load())
	}
}

func TestAPIKeyTemplatePatchValidation(t *testing.T) {
	client := newAPIKeyClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
			return
		}
		if r.URL.Path == "/api/v2/permission-templates/8" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprint(w, `{"success":false,"message":"forbidden"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"success":true,"data":{"template":%s}}`, keyTemplateFixture)
	}).APIKey.PermissionTemplates()
	if _, resp, err := client.Patch(t.Context(), 8, APIKeyTemplatePatch{Name: new("reader")}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatal(resp, err)
	}
	for _, patch := range []APIKeyTemplatePatch{{Name: new("")}, {Descr: new(" ")}, {Permissions: []int{43, 43}}} {
		if _, _, err := client.Patch(t.Context(), 7, patch); !errors.Is(err, errKeyTemplate) {
			t.Fatal(err)
		}
	}
}
