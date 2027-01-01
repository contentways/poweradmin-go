// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import "testing"

func TestAPIKeyScopeMetadata(t *testing.T) {
	k := APIKey{ID: 5, Status: "active", ZoneIDs: []int{}, ReadOnly: true}
	s, ok := k.Scope()
	if !ok || !s.AllowsRecord(APIKeyOperationView, 1, "example.org", "example.org.", "A") || s.AllowsOperation("update") || s.AllowsOperation("list") {
		t.Fatal(s)
	}
	k.ReadOnly = false
	k.ZoneIDs = []int{2}
	k.AllowedOperations = []string{"update", "view"}
	s, ok = k.Scope()
	k.ZoneIDs[0] = 1
	k.AllowedOperations[0] = "delete"
	if !ok || !s.AllowsZoneSettings("update", 2, "example.org") || s.AllowsZoneSettings("view", 2, "example.org") || s.AllowsOperation("delete") || s.AllowsZone(1, "example.org") {
		t.Fatal(s)
	}
	s.RestrictZoneSettings = true
	if s.AllowsZoneSettings("update", 2, "example.org") || !s.AllowsRecord("update", 2, "example.org", "www.example.org", "AAAA") {
		t.Fatal(s)
	}
	k.Disabled = true
	if inactive, ok := k.Scope(); ok || inactive.AllowsOperation("view") {
		t.Fatal("disabled key")
	}
	if _, ok := (APIKey{}).Scope(); ok {
		t.Fatal("zero key")
	}
	for _, empty := range []APIKeyScope{{ZoneIDs: []int{}}, {AllowedOperations: []string{}}, {RecordNames: []string{}}, {RecordTypes: []string{}}} {
		if empty.AllowsRecord("view", 1, "example.org", "www.example.org", "A") {
			t.Fatal("empty list widened access")
		}
	}
}

func TestAPIKeyScopeOwners(t *testing.T) {
	s := APIKeyScope{RecordNames: []string{"*.example.org.", "_acme-challenge.Dev.Example.org", "www.example.org"}, RecordTypes: []string{"A", "txt", "TYPE65535"}}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, typ  string
		acme, want bool
	}{
		{"*.example.org", "A", false, true},
		{"other.example.org", "A", false, false},
		{"www.example.org.", "a", false, true},
		{"www.example.org", "TYPE65535", false, true},
		{"www.example.org", "AAAA", false, false},
		{"www.example.org", "type65536", false, false},
		{"www.example.org", "TXT", true, false},
		{"_acme-challenge.dev.example.org.", "TXT", true, true},
		{"_acme-challenge.dev.example.org", "A", true, false},
	} {
		s.ACMEOnly = tc.acme
		if s.AllowsRecord("create", 2, "EXAMPLE.org.", tc.name, tc.typ) != tc.want {
			t.Error(tc)
		}
	}
	if s.AllowsZone(2, "_acme-challenge.dev.example.org") || s.AllowsZone(2, "example.com") || s.AllowsZoneSettings("update", 2, "example.org") {
		t.Fatal("wrong zone or apex")
	}
	s = APIKeyScope{ACMEOnly: true}
	for _, name := range []string{"_acme-challenge.example.org.evil", "_acme-challenge.badexample.org", "_acme-challenge.", "foo._acme-challenge.example.org", "_acme-challenge..example.org"} {
		if s.AllowsRecord("update", 1, "example.org", name, "TXT") {
			t.Error(name)
		}
	}
	if s.AllowsRecord("update", 1, "_acme-challenge.example.org", "_acme-challenge.example.org", "TXT") {
		t.Error("allowed apex")
	}
}

func TestAPIKeyScopeValidation(t *testing.T) {
	for _, s := range []APIKeyScope{
		{AllowedOperations: []string{"all"}}, {ZoneIDs: []int{0}}, {RecordNames: []string{"www.*.example.org"}},
		{RecordNames: []string{"é.example.org"}}, {RecordNames: []string{"www.example.org.."}},
		{RecordNames: []string{string(make([]byte, 254))}}, {RecordTypes: []string{"TYPE65536"}}, {RecordTypes: []string{"*"}},
	} {
		if s.Validate() == nil {
			t.Error(s)
		}
	}
}

func TestAPIKeyScopeCombinedOperations(t *testing.T) {
	s := APIKeyScope{AllowedOperations: []string{"create", "update"}}
	if !s.AllowsZoneCreate() || !s.AllowsOperations("create", "update") || s.AllowsOperations() || s.AllowsOperations("create", "delete") || s.AllowsOperations("unknown") {
		t.Fatal("combined operations")
	}
	s.ZoneIDs = []int{42}
	if s.AllowsZoneCreate() {
		t.Fatal("zone-scoped create")
	}
	for _, tc := range []struct {
		current, distinct int
		allowed           bool
	}{
		{0, 2, true}, {2, 2, true}, {2, 1, false}, {2, -1, false}, {-1, 2, false},
	} {
		if s.AllowsRRSetReplacement(42, "example.org", "www.example.org", "A", tc.current, tc.distinct) != tc.allowed {
			t.Error(tc)
		}
	}
	s.AllowedOperations = append(s.AllowedOperations, "delete")
	if !s.AllowsRRSetReplacement(42, "example.org", "www.example.org", "A", 2, 1) || s.AllowsRRSetReplacement(43, "example.org", "www.example.org", "A", 1, 2) {
		t.Fatal("zone and delete checks")
	}
	s.ZoneIDs = nil
	s.RecordTypes = []string{"TXT"}
	if s.AllowsZoneCreate() || s.AllowsRRSetReplacement(42, "example.org", "www.example.org", "A", 1, 2) {
		t.Fatal("record restriction")
	}
	s.RecordTypes = nil
	s.RestrictZoneSettings = true
	if s.AllowsZoneCreate() {
		t.Fatal("settings restriction")
	}
	s.RestrictZoneSettings = false
	s.ReadOnly = true
	if s.AllowsZoneCreate() || s.AllowsRRSetReplacement(42, "example.org", "www.example.org", "TXT", 0, 1) {
		t.Fatal("read-only")
	}
}

func TestAPIKeyScopeTypeNormalization(t *testing.T) {
	s := APIKeyScope{ACMEOnly: true}
	for _, typ := range []string{"\u00a0TXT", "TXT\u2003", "TXT\f"} {
		if s.AllowsRecord("create", 42, "example.org", "_acme-challenge.example.org", typ) {
			t.Errorf("accepted %q", typ)
		}
	}
	if !s.AllowsRecord("create", 42, "example.org", "_acme-challenge.example.org", "\tTxt\r\n") {
		t.Fatal("ASCII padding")
	}
}
