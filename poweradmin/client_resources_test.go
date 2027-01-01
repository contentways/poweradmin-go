// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import "testing"

func TestResourceClients(t *testing.T) {
	c, err := NewClient(WithBaseURL("https://example.test"), WithAPIKey("test"))
	if err != nil {
		t.Fatal(err)
	}
	var _ ICapabilitiesClient = &c.Capabilities
	if c.Capabilities.client != c {
		t.Error("Capabilities does not use its parent client")
	}
	var _ IChangeRequestClient = &c.ChangeRequest
	if c.ChangeRequest.client != c {
		t.Error("ChangeRequest does not use its parent client")
	}
	var _ IAuditClient = &c.Audit
	if c.Audit.client != c {
		t.Error("Audit does not use its parent client")
	}
	var _ IAPIKeyClient = &c.APIKey
	if c.APIKey.client != c {
		t.Error("APIKey does not use its parent client")
	}
	var _ IZoneClient = &c.Zone
	if c.Zone.client != c {
		t.Error("Zone does not use its parent client")
	}
	var _ IDNSSECClient = &c.DNSSEC
	if c.DNSSEC.client != c {
		t.Error("DNSSEC does not use its parent client")
	}
	var _ IZoneTemplateClient = &c.ZoneTemplate
	if c.ZoneTemplate.client != c {
		t.Error("ZoneTemplate does not use its parent client")
	}
	var _ IRecordClient = &c.Record
	if c.Record.client != c {
		t.Error("Record does not use its parent client")
	}
	var _ IRRSetClient = &c.RRSet
	if c.RRSet.client != c {
		t.Error("RRSet does not use its parent client")
	}
	var _ IUserClient = &c.User
	if c.User.client != c {
		t.Error("User does not use its parent client")
	}
	var _ IGroupClient = &c.Group
	if c.Group.client != c {
		t.Error("Group does not use its parent client")
	}
	var _ IPermissionClient = &c.Permission
	if c.Permission.client != c {
		t.Error("Permission does not use its parent client")
	}
	var _ IPermissionTemplateClient = &c.PermissionTemplate
	if c.PermissionTemplate.client != c {
		t.Error("PermissionTemplate does not use its parent client")
	}
	var _ IServerClient = &c.Server
	if c.Server.client != c {
		t.Error("Server does not use its parent client")
	}
	var _ IDynamicDNSClient = &c.DynamicDNS
	if c.DynamicDNS.client != c {
		t.Error("DynamicDNS does not use its parent client")
	}
}
