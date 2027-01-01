// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import "github.com/contentways/poweradmin-go/v5/poweradmin/schema"

//goverter:converter
//goverter:output:file ./zz_schema_converter.go
//goverter:output:package github.com/contentways/poweradmin-go/v5/poweradmin
//goverter:name schemaConverter
type converter interface {
	ZoneFromSchema(s schema.Zone) Zone
	ZoneCreateResultFromSchema(s schema.ZoneCreateResultResponse) ZoneCreateResult
	ZoneToSchema(z Zone) schema.Zone
	RecordFromSchema(s schema.Record) Record
	RecordToSchema(r Record) schema.Record
	// goverter:useEmptyOnNil:slice
	RRSetFromSchema(s schema.RRSet) RRSet
	// goverter:map UserID ID
	// goverter:useZeroValueOnPointerInconsistency
	UserFromSchema(s schema.User) User
	UserGroupsFromSchema(s []schema.UserGroup) []UserGroup
	GroupFromSchema(s schema.Group) Group
	GroupMemberFromSchema(s schema.GroupMember) GroupMember
	GroupZoneFromSchema(s schema.GroupZone) GroupZone
	PermissionFromSchema(s schema.Permission) Permission
	// goverter:useEmptyOnNil:slice
	ZoneDNSSECFromSchema(s schema.ZoneDNSSECResponse) ZoneDNSSEC
	// goverter:useEmptyOnNil:slice
	PermissionTemplateFromSchema(s schema.PermissionTemplate) PermissionTemplate
	ZoneTemplateFromSchema(s schema.ZoneTemplate) ZoneTemplate
	ZoneTemplateRecordFromSchema(s schema.ZoneTemplateRecord) ZoneTemplateRecord
	// goverter:useZeroValueOnPointerInconsistency
	// goverter:useEmptyOnNil:slice
	DNSSECKeyFromSchema(s schema.DNSSECKey) DNSSECKey
	// goverter:useEmptyOnNil:slice
	ServerStatusFromSchema(s schema.ServerStatusResponse) ServerStatus
}
