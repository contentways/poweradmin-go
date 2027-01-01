// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package instrumentation

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestMetricEndpoint(t *testing.T) {
	for path, want := range map[string]string{
		"zones?name=private.example":             "/zones",
		"/zones/47":                              "/zones/{id}",
		"zones/34/records/bulk":                  "/zones/{id}/records/bulk",
		"zones/42/records/opaque%2Fvalue":        "/zones/{id}/records/{record_id}",
		"zones/42/rrsets/private.example/A":      "/zones/{id}/rrsets/{name}/{type}",
		"zones/42/metadata/ALSO-NOTIFY":          "/zones/{id}/metadata/{kind}",
		"zones/42/dnssec/keys/import":            "/zones/{id}/dnssec/keys/import",
		"zones/42/dnssec/keys/3":                 "/zones/{id}/dnssec/keys/{key_id}",
		"groups/1/members/2":                     "/groups/{id}/members/{user_id}",
		"zone-templates/4/records/6":             "/zone-templates/{id}/records/{record_id}",
		"zones/14/notify":                        "/zones/{id}/notify",
		"zones/17/retrieve":                      "/zones/{id}/retrieve",
		"api-keys":                               "/api-keys",
		"api-keys/42":                            "/api-keys/{id}",
		"audit/changes?api_key_id=42&user=admin": "/audit/changes",
		"capabilities":                           "/capabilities",
		"zones/14/change-requests":               "/zones/{id}/change-requests",
		"change-requests?zone_id=17":             "/change-requests",
		"change-requests/123":                    "/change-requests/{id}",
		"change-requests/123/approve":            "/change-requests/{id}/approve",
		"change-requests/456/reject":             "/change-requests/{id}/reject",
		"server/status":                          "/server/status",
		"dynamic-dns":                            "/dynamic-dns",
		"zones/42/records/1/secret":              "unknown",
		"unexpected/192.0.2.1":                   "unknown",
		"":                                       "unknown",
	} {
		if got := metricEndpoint(path); got != want {
			t.Errorf("metricEndpoint(%q) = %q, want %q", path, got, want)
		}
	}
}

// Check route literals at the SDK's HTTP call sites, including formatted
// paths and list endpoints built with appendQuery.
func TestSDKRouteCoverage(t *testing.T) {
	files, err := filepath.Glob("../../*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	sample := strings.NewReplacer("%d", "42", "%s", "opaque")
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || strings.HasPrefix(filepath.Base(file), "zz_") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for call := range ast.Preorder(f) {
			c, ok := call.(*ast.CallExpr)
			if !ok {
				continue
			}
			var arg ast.Expr
			switch fn := c.Fun.(type) {
			case *ast.Ident:
				if fn.Name == "appendQuery" && len(c.Args) > 0 {
					arg = c.Args[0]
				}
			case *ast.SelectorExpr:
				switch fn.Sel.Name {
				case "get", "put", "patch", "post", "delete", "deleteWithBody", "transfer", "decide":
					if len(c.Args) > 1 {
						arg = c.Args[1]
					}
				}
			}
			if format, ok := arg.(*ast.CallExpr); ok {
				if fn, ok := format.Fun.(*ast.SelectorExpr); ok && fn.Sel.Name == "Sprintf" && len(format.Args) > 0 {
					arg = format.Args[0]
				}
			}
			lit, ok := arg.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			path, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			route := metricEndpoint(sample.Replace(path))
			if route == "unknown" {
				t.Errorf("%s: no metric template for %s", fset.Position(lit.Pos()), path)
			}
			seen[route] = true
		}
	}
	for _, route := range metricRoutes {
		if !seen[route] {
			t.Errorf("no SDK call matched %s", route)
		}
	}
}
