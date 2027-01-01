// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"errors"
	"maps"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// APIKeyCreateOpts configures provisioning. Name is required. Omitted
// restrictions inherit the calling key's limits. Only an unrestricted
// administrator can set OwnerID to a different user. Empty slices are
// rejected because Poweradmin interprets them as unrestricted.
// AllOperations, AllZones, NoExpiry and NoPermissionTemplate explicitly
// request unrestricted values, subject to server authorization.
// AllowedOperations accepts view, create, update and delete. ExpiresAt
// uses whole seconds and must be in the future when provisioning a key.
type APIKeyCreateOpts struct {
	Name                 string
	OwnerID              *int
	ReadOnly             *bool
	AllowedOperations    []string
	ZoneIDs              []int
	ExpiresAt            *time.Time
	PermissionTemplateID *int
	AllOperations        bool
	AllZones             bool
	NoExpiry             bool
	NoPermissionTemplate bool
}

// APIKeyUpdateOpts describes a partial update. Omitted fields are left
// unchanged. Explicit unrestricted values use the same flags as
// [APIKeyCreateOpts]. Poweradmin forbids widening an existing scope.
type APIKeyUpdateOpts struct {
	Name                 *string
	Disabled             *bool
	ReadOnly             *bool
	AllowedOperations    []string
	ZoneIDs              []int
	ExpiresAt            *time.Time
	PermissionTemplateID *int
	AllOperations        bool
	AllZones             bool
	NoExpiry             bool
	NoPermissionTemplate bool
}

var errAPIKeyID = errors.New("poweradmin: API key IDs must be between 1 and 2147483647")

func validAPIKeyID(id int) bool { return id > 0 && id <= math.MaxInt32 }

func validAPIKeyOperation(op string) bool {
	switch op {
	case APIKeyOperationView, APIKeyOperationCreate, APIKeyOperationUpdate, APIKeyOperationDelete:
		return true
	default:
		return false
	}
}

func (o APIKeyCreateOpts) request() (map[string]any, error) {
	update := APIKeyUpdateOpts{
		Name:                 &o.Name,
		ReadOnly:             o.ReadOnly,
		AllowedOperations:    o.AllowedOperations,
		ZoneIDs:              o.ZoneIDs,
		ExpiresAt:            o.ExpiresAt,
		PermissionTemplateID: o.PermissionTemplateID,
		AllOperations:        o.AllOperations,
		AllZones:             o.AllZones,
		NoExpiry:             o.NoExpiry,
		NoPermissionTemplate: o.NoPermissionTemplate,
	}
	req, err := update.request()
	if err != nil {
		return nil, err
	}
	if o.OwnerID != nil {
		if !validAPIKeyID(*o.OwnerID) {
			return nil, errAPIKeyID
		}
		req["owner_id"] = *o.OwnerID
	}
	return req, nil
}

func (o APIKeyUpdateOpts) request() (map[string]any, error) {
	if (o.AllOperations && o.AllowedOperations != nil) || (o.AllZones && o.ZoneIDs != nil) ||
		(o.NoExpiry && o.ExpiresAt != nil) || (o.NoPermissionTemplate && o.PermissionTemplateID != nil) {
		return nil, errors.New("poweradmin: conflicting API key restrictions")
	}
	req := make(map[string]any)
	if o.Name != nil {
		if !utf8.ValidString(*o.Name) || strings.TrimSpace(*o.Name) == "" || utf8.RuneCountInString(*o.Name) > 255 || strings.IndexFunc(*o.Name, unicode.IsControl) >= 0 {
			return nil, errors.New("poweradmin: invalid API key name")
		}
		req["name"] = *o.Name
	}
	if o.Disabled != nil {
		req["disabled"] = *o.Disabled
	}
	if o.ReadOnly != nil {
		req["read_only"] = *o.ReadOnly
	}
	if o.AllOperations {
		req["allowed_operations"] = nil
	} else if o.AllowedOperations != nil {
		if len(o.AllowedOperations) == 0 {
			return nil, errors.New("poweradmin: empty operation scope, use AllOperations to request unrestricted access")
		}
		for _, op := range o.AllowedOperations {
			if !validAPIKeyOperation(op) {
				return nil, errors.New("poweradmin: invalid API key operation")
			}
		}
		req["allowed_operations"] = o.AllowedOperations
	}
	if o.AllZones {
		req["zone_ids"] = []int{}
	} else if o.ZoneIDs != nil {
		if len(o.ZoneIDs) == 0 {
			return nil, errors.New("poweradmin: empty zone scope, use AllZones to request unrestricted access")
		}
		for _, id := range o.ZoneIDs {
			if !validAPIKeyID(id) {
				return nil, errAPIKeyID
			}
		}
		req["zone_ids"] = o.ZoneIDs
	}
	if o.NoPermissionTemplate {
		req["permission_template_id"] = nil
	} else if o.PermissionTemplateID != nil {
		if !validAPIKeyID(*o.PermissionTemplateID) {
			return nil, errAPIKeyID
		}
		req["permission_template_id"] = *o.PermissionTemplateID
	}
	if o.NoExpiry {
		req["expires_at"] = nil
	} else if o.ExpiresAt != nil {
		// The API accepts whole seconds only. Never round an expiry up.
		utc := o.ExpiresAt.UTC()
		if utc.IsZero() || utc.Year() < 1 || utc.Year() > 9999 {
			return nil, errors.New("poweradmin: invalid API key expiry")
		}
		req["expires_at"] = utc.Format(time.RFC3339)
	}
	if len(req) == 0 {
		return nil, errors.New("poweradmin: empty API key update")
	}
	return req, nil
}

// Compare the normalized wire values. Omitted fields may be inherited.
func (k *APIKey) matchesRequest(req map[string]any) bool {
	for field, want := range req {
		var got any
		switch field {
		case "name":
			got = k.Name
			want = strings.Trim(want.(string), " ")
		case "owner_id":
			if k.OwnerID != nil {
				got = *k.OwnerID
			}
		case "permission_template_id":
			if k.PermissionTemplateID != nil {
				got = *k.PermissionTemplateID
			}
		case "read_only":
			got = k.ReadOnly
		case "disabled":
			got = k.Disabled
		case "expires_at":
			if k.ExpiresAt != nil {
				got = k.ExpiresAt.UTC().Format(time.RFC3339Nano)
			}
		case "zone_ids":
			if !equalScope(k.ZoneIDs, want.([]int)) {
				return false
			}
			continue
		case "allowed_operations":
			ops, _ := want.([]string)
			if !equalScope(k.AllowedOperations, ops) {
				return false
			}
			continue
		default:
			return false
		}
		if got != want {
			return false
		}
	}
	return true
}

func equalScope[T comparable](a, b []T) bool {
	set := func(values []T) map[T]bool {
		m := make(map[T]bool, len(values))
		for _, v := range values {
			m[v] = true
		}
		return m
	}
	return maps.Equal(set(a), set(b))
}
