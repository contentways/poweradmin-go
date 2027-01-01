#!/bin/sh
# Copyright (c) 2026 contentways
# SPDX-License-Identifier: Apache-2.0
set -eu

# Use the separate tools module without adding generator dependencies to the SDK.
tool() {
    go tool -modfile=../tools/go.mod "$@"
}

# ── ifacemaker: generate interfaces from concrete client structs ──────────────
# Output: zz_*_client_iface.go
# Convention: I<Name>Client (IZoneClient, IRecordClient, ...)

tool ifacemaker \
    -f zone.go       -s ZoneClient       -i IZoneClient       -p poweradmin -o zz_zone_client_iface.go

tool ifacemaker \
    -f record.go     -s RecordClient     -i IRecordClient     -p poweradmin -o zz_record_client_iface.go

tool ifacemaker \
    -f rrset.go      -s RRSetClient      -i IRRSetClient      -p poweradmin -o zz_rrset_client_iface.go

tool ifacemaker \
    -f user.go       -s UserClient       -i IUserClient       -p poweradmin -o zz_user_client_iface.go

tool ifacemaker \
    -f group.go      -s GroupClient      -i IGroupClient      -p poweradmin -o zz_group_client_iface.go

tool ifacemaker \
    -f permission.go -s PermissionClient -i IPermissionClient -p poweradmin -o zz_permission_client_iface.go

tool ifacemaker \
    -f zone_template.go -s ZoneTemplateClient -i IZoneTemplateClient -p poweradmin -o zz_zone_template_client_iface.go

tool ifacemaker \
    -f permission_template.go -s PermissionTemplateClient -i IPermissionTemplateClient -p poweradmin -o zz_permission_template_client_iface.go

tool ifacemaker \
    -f dnssec.go     -s DNSSECClient     -i IDNSSECClient     -p poweradmin -o zz_dnssec_client_iface.go

tool ifacemaker \
    -f server.go     -s ServerClient     -i IServerClient     -p poweradmin -o zz_server_client_iface.go

tool ifacemaker \
    -f dynamic_dns.go -s DynamicDNSClient -i IDynamicDNSClient -p poweradmin -o zz_dynamic_dns_client_iface.go

tool ifacemaker \
    -f audit.go          -s AuditClient          -i IAuditClient          -p poweradmin -o zz_audit_client_iface.go

tool ifacemaker \
    -f api_key.go        -s APIKeyClient         -i IAPIKeyClient         -p poweradmin -o zz_api_key_client_iface.go

tool ifacemaker \
    -f api_key_templates.go -s APIKeyTemplateClient -i IAPIKeyTemplateClient -p poweradmin -o zz_api_key_template_client_iface.go

tool ifacemaker \
    -f capabilities.go -s CapabilitiesClient -i ICapabilitiesClient -p poweradmin -o zz_capabilities_client_iface.go

tool ifacemaker \
    -f change_request.go -s ChangeRequestClient -i IChangeRequestClient -p poweradmin -o zz_change_request_client_iface.go

# Generate the public functions first so goverter can load the SDK from scratch.
tool gowrap gen -g -p . -i converter -t ./schema.tmpl -o zz_schema.go
tool goverter gen .

# Keep the module license visible when generated files are copied separately.
for file in zz_*_client_iface.go zz_schema.go zz_schema_converter.go; do
    if ! grep -q '^// SPDX-License-Identifier:' "$file"; then
        {
            printf '%s\n' '// SPDX-License-Identifier: Apache-2.0'
            cat "$file"
        } > "$file.tmp"
        mv "$file.tmp" "$file"
    fi
done
