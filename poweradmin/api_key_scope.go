// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	APIKeyOperationView   = "view"
	APIKeyOperationCreate = "create"
	APIKeyOperationUpdate = "update"
	APIKeyOperationDelete = "delete"
)

// APIKeyScope describes local scope checks. Nil allowlists impose no
// restriction. Non-nil empty allowlists deny all. A match does not establish
// authorization, key validity, owner rights or template permissions.
type APIKeyScope struct {
	ReadOnly             bool
	AllowedOperations    []string
	ZoneIDs              []int
	RecordNames          []string
	RecordTypes          []string
	ACMEOnly             bool
	RestrictZoneSettings bool
}

// Scope copies the restrictions exposed by the key lifecycle endpoint.
// It returns false for inactive keys. Supply record and zone settings
// restrictions separately from your deployment configuration.
func (k APIKey) Scope() (APIKeyScope, bool) {
	if k.Status != "active" || k.Disabled || k.ZoneIDs == nil || !validAPIKeyID(k.ID) {
		return APIKeyScope{AllowedOperations: []string{}, ZoneIDs: []int{}}, false
	}
	s := APIKeyScope{ReadOnly: k.ReadOnly, AllowedOperations: slices.Clone(k.AllowedOperations)}
	// Poweradmin represents unrestricted zones with [] and operations with null.
	if len(k.ZoneIDs) > 0 {
		s.ZoneIDs = slices.Clone(k.ZoneIDs)
	}
	return s, true
}

var (
	scopeLabel = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,63}$`)
	scopeType  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
)

func scopeOwner(name string) string {
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 {
		return ""
	}
	for i, label := range strings.Split(name, ".") {
		if i == 0 && label == "*" {
			continue
		}
		if !scopeLabel.MatchString(label) {
			return ""
		}
	}
	return strings.ToLower(name)
}

func scopeRecordType(typ string) string {
	// Match PHP trim() exactly. Unicode whitespace is not part of a DNS type.
	typ = strings.Trim(typ, " \t\n\r\x00\x0b")
	if !scopeType.MatchString(typ) {
		return ""
	}
	typ = strings.ToUpper(typ)
	if n, ok := strings.CutPrefix(typ, "TYPE"); ok && n != "" && strings.Trim(n, "0123456789") == "" {
		if _, err := strconv.ParseUint(n, 10, 16); err != nil {
			return ""
		}
	}
	return typ
}

// Validate checks the syntax of configured restrictions without contacting Poweradmin.
func (s APIKeyScope) Validate() error {
	for _, op := range s.AllowedOperations {
		if !validAPIKeyOperation(op) {
			return errors.New("poweradmin: invalid API key operation")
		}
	}
	for _, id := range s.ZoneIDs {
		if !validAPIKeyID(id) {
			return errAPIKeyID
		}
	}
	for _, name := range s.RecordNames {
		if scopeOwner(name) == "" {
			return errors.New("poweradmin: invalid record owner in API key scope")
		}
	}
	for _, typ := range s.RecordTypes {
		if scopeRecordType(typ) == "" {
			return errors.New("poweradmin: invalid record type in API key scope")
		}
	}
	return nil
}

// AllowsOperation checks one operation against the read-only flag and operation list.
// Check each required operation for mixed requests such as RRSet replacements.
func (s APIKeyScope) AllowsOperation(op string) bool {
	return validAPIKeyOperation(op) && (!s.ReadOnly || op == APIKeyOperationView) && (s.AllowedOperations == nil || slices.Contains(s.AllowedOperations, op))
}

// AllowsZone checks the zone ID and whether the zone can contain a permitted owner.
func (s APIKeyScope) AllowsZone(id int, zone string) bool {
	zone = scopeOwner(zone)
	if zone == "" || strings.HasPrefix(zone, "*") || !validAPIKeyID(id) || s.ZoneIDs != nil && !slices.Contains(s.ZoneIDs, id) {
		return false
	}
	if s.RecordNames == nil {
		return true
	}
	for _, name := range s.RecordNames {
		owner := scopeOwner(name)
		if s.ACMEOnly && (owner == zone || !strings.HasPrefix(owner, "_acme-challenge.")) {
			continue
		}
		if owner == zone || strings.HasSuffix(owner, "."+zone) {
			return true
		}
	}
	return false
}

// AllowsRecord checks a single operation on an absolute ASCII owner. A
// wildcard label is literal. Check both owners on rename. Record-restricted
// keys cannot request companion PTR writes.
func (s APIKeyScope) AllowsRecord(op string, id int, zone, name, typ string) bool {
	if !s.AllowsOperation(op) || !s.AllowsZone(id, zone) {
		return false
	}
	zone, owner, t := scopeOwner(zone), scopeOwner(name), scopeRecordType(typ)
	if t == "" || owner == "" || owner != zone && !strings.HasSuffix(owner, "."+zone) {
		return false
	}
	if s.ACMEOnly && (owner == zone || !strings.HasPrefix(owner, "_acme-challenge.") || t != "TXT") {
		return false
	}
	if s.RecordNames != nil && !slices.ContainsFunc(s.RecordNames, func(v string) bool { return scopeOwner(v) == owner }) {
		return false
	}
	return s.RecordTypes == nil || slices.ContainsFunc(s.RecordTypes, func(v string) bool { return scopeRecordType(v) == t })
}

// AllowsOperations checks every required operation for a mixed request.
// An empty or unknown operation list fails closed.
func (s APIKeyScope) AllowsOperations(ops ...string) bool {
	for _, op := range ops {
		if !s.AllowsOperation(op) {
			return false
		}
	}
	return len(ops) > 0
}

// AllowsRRSetReplacement checks the owner, type and all operations required
// for an upsert. distinctCount counts distinct proposed contents after DNS
// formatting. If either count is unknown, pass -1 to require delete as well.
func (s APIKeyScope) AllowsRRSetReplacement(id int, zone, name, typ string, currentCount, distinctCount int) bool {
	if !s.AllowsRecord(APIKeyOperationCreate, id, zone, name, typ) || !s.AllowsOperation(APIKeyOperationUpdate) {
		return false
	}
	if currentCount < 0 || distinctCount < currentCount {
		return s.AllowsOperation(APIKeyOperationDelete)
	}
	return true
}

func (s APIKeyScope) zoneWritesAllowed() bool {
	return !s.RestrictZoneSettings && s.RecordNames == nil && s.RecordTypes == nil && !s.ACMEOnly
}

// AllowsZoneCreate checks creation of a new zone, which has no ID yet.
// A key restricted to existing zone IDs cannot create zones.
func (s APIKeyScope) AllowsZoneCreate() bool {
	return s.ZoneIDs == nil && s.zoneWritesAllowed() && s.AllowsOperation(APIKeyOperationCreate)
}

// AllowsZoneSettings checks writes within an existing zone, including
// creation of metadata. For a new zone use [APIKeyScope.AllowsZoneCreate].
func (s APIKeyScope) AllowsZoneSettings(op string, id int, zone string) bool {
	return s.zoneWritesAllowed() && op != APIKeyOperationView && s.AllowsOperation(op) && s.AllowsZone(id, zone)
}
