# API reference and server compatibility

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Resources

Endpoint paths are relative to `/api`. Older servers may ignore unsupported
request fields or return HTTP 404 for an unavailable endpoint. See the
[version matrix](compatibility.md) for the minimum versions.

| Service | Endpoint | SDK |
| ----------------------------- | --------------------------------- | --- |
| [`client.Zone`](zones.md) | `/v2/zones` | v5.0.0 |
| [`client.Record`](records.md) | `/v2/zones/{id}/records` | v5.0.0 |
| [`client.RRSet`](records.md#looking-up-records) | `/v2/zones/{id}/rrsets` | v5.0.0 |
| `client.ZoneTemplate` | `/v2/zone-templates` | v5.0.0 |
| `client.User` | `/v2/users` | v5.0.0 |
| `client.Group` | `/v2/groups` | v5.0.0 |
| `client.Permission` | `/v2/permissions` | v5.0.0 |
| `client.PermissionTemplate` | `/v2/permission-templates` | v5.0.0 |
| [`client.DNSSEC`](dnssec.md) | `/v2/zones/{id}/dnssec/...` (4.5+) | v5.0.0 |
| [`client.Server`](#server-status) | `/v2/server/status` (4.5+) | v5.0.0 |
| [`client.DynamicDNS`](zones.md#dynamic-dns) | `/v2/dynamic-dns` (4.5+) | v5.0.0 |
| [`client.Capabilities`](#discovering-api-capabilities) | `/v2/capabilities` | v5.1.0 |
| [`client.ChangeRequest`](changes.md#change-requests) | `/v2/change-requests`, `/v2/zones/{id}/change-requests` | v5.1.0 |
| [`client.Audit`](changes.md#audit-log) | `/v2/audit/changes` | v5.1.0 |
| [`client.Zone.Notify`](zones.md#zone-transfers) | `/v2/zones/{id}/notify` | v5.1.0 |
| [`client.Zone.Retrieve`](zones.md#zone-transfers) | `/v2/zones/{id}/retrieve` | v5.1.0 |
| [`client.APIKey`](api-keys.md) | `/v2/api-keys` | v5.1.0 |
| [`client.APIKey.PermissionTemplates()`](api-keys.md#dedicated-api-key-permission-templates) | `/v2/permission-templates` (list with `type=api_key`) | v5.1.0 |

Check server support before using
[change history](https://github.com/poweradmin/poweradmin/pull/2093),
[zone transfers](https://github.com/poweradmin/poweradmin/pull/2094) or
[key management](https://github.com/poweradmin/poweradmin/pull/2091).
The SDK calls these endpoints only when you use the corresponding methods.

## Discovering API capabilities

**SDK v5.1.0** · [Requirements](compatibility.md#feature-availability)

[Capability discovery](https://github.com/poweradmin/poweradmin/pull/2088)
is opt-in. Each call fetches a fresh response using the current credentials.
Older servers may return HTTP 404. Missing or false feature flags mean the
server does not advertise support. Unknown feature identifiers are preserved.

```go
caps, _, err := client.Capabilities.Get(ctx)
if err != nil {
    log.Fatal(err)
}
if caps.Supports(poweradmin.FeatureDNSSECKeyImport) {
    available, known := caps.Available(poweradmin.FeatureDNSSECKeyImport)
    if known && !available {
        log.Print("DNSSEC key import is unavailable with this configuration or key")
    }
}
```

Eligibility can be unknown. Even a positive result cannot guarantee access
to a particular zone or a healthy backend. `FeatureRRSets` alone does not
indicate support for RRSet previews.

## Server status

**SDK v5.0.0** · Poweradmin 4.5+

`client.Server.Status` reports the state of the PowerDNS server behind
Poweradmin (4.5+). It needs the `server_status_view` permission, which
administrators have implicitly. The status covers the whole server, so an API
key restricted to particular zones always gets 403:

```go
status, _, err := client.Server.Status(ctx, poweradmin.ServerStatusOpts{
    Metrics: []string{"uptime", "udp-queries"}, // empty returns all metrics
})
if poweradmin.IsServiceUnavailable(err) {
    log.Fatal("PowerDNS is unreachable")
}
if err != nil {
    log.Fatal(err)
}
fmt.Println(status.Metrics)
```

`status.Running` is always true when `err` is nil; a stopped or unreachable
PowerDNS only shows up as the 503 error.

`IncludeSlaves: true` additionally requires the `supermaster_view` permission,
because the result lists the autoprimary addresses; without it the request
fails with 403.

For monitoring, consider a client without `WithRetry`: the call is a GET, so
a 503 would otherwise be retried before it is reported.

## Single-record PTR creation

**SDK v5.0.0** · Poweradmin 4.3.0+

Single-record creation already supports `CreatePTR` and returns
`Record.PTRCreated` on Poweradmin 4.3.0. Use `Record.CreateWithResult` to
inspect it. Updating a companion PTR requires 4.5. See the separate
[bulk PTR requirements](bulk.md#bulk-warnings-and-companion-ptr-records).

## Poweradmin 4.5 additions

**SDK v5.0.0** · Poweradmin 4.5+

Older servers can ignore the following options or omit their results.

| SDK | Purpose |
| ------------------------------------------------------- | ------- |
| `ZoneCreateOpts.SOAEditAPI` | SOA-EDIT-API policy of a new zone (`SOAEditAPIOff` disables it) |
| `RecordUpdateOpts.UpdatePTR`, `Record.PTRUpdated` | keep the PTR record in sync when an A/AAAA record changes |
| `RecordClient.BulkWithOpts`, `BulkRecordsOpts.Comment` | change reason; required when the server sets `logging.require_change_comment` |
| `UserCreateOpts.GroupIDs`, `GroupNames` | add a new user to groups (needs `user_is_ueberuser`) |
| `UserClient.CreateWithResult` | the group memberships that were actually created |
| `User.Groups`, `User.PermTemplName` | memberships and template name in user responses |
| `GroupClient.DeleteWithOpts`, `GroupDeleteOpts.Confirm` | delete a group that still owns zones; without it 4.5 answers 409 (`IsConflict`) |
