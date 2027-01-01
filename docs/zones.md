# Zones and dynamic DNS

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Zone creation results

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

Use `Zone.CreateWithResult` to see the signing outcome and records hidden
by a new child zone. It sends the same request as `Zone.Create`, which
continues to return just the ID and HTTP response on success.

```go
created, _, err := client.Zone.CreateWithResult(ctx, poweradmin.ZoneCreateOpts{
    Name: "shop.example.org", Type: poweradmin.ZoneTypeMaster,
    EnableDNSSEC: true, TemplateID: templateID,
})
if err != nil {
    log.Fatal(err)
}
fmt.Println("Created zone", created.ZoneID)
if outcome := created.DNSSEC; outcome != nil {
    fmt.Println("DNSSEC signing", *outcome)
}
if hidden := created.ShadowedRecords; hidden != nil {
    for _, rr := range hidden.Records {
        fmt.Println("Hidden in parent zone", hidden.ParentZone, rr.Name, rr.Type)
    }
}
```

Both methods require a positive zone ID in the response. `Create` ignores
all extra fields. `CreateWithResult` decodes the additional fields and
reports malformed diagnostics. Check whether the zone already exists before
retrying after a response error.

Zone creation can succeed even if signing fails. Compare the reported
`ZoneSigningOutcome` with `poweradmin.ZoneSigningSigned` to check for
successful signing. Unknown outcomes keep their original string value.
For example, `invalid_zone` can indicate
missing nameserver records. A nil outcome means the server did not report
one. The server reports hidden records only when the caller can view the
parent. Both optional fields can be absent on older releases.

## Zone transfers

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

`client.Zone.Notify(ctx, primaryID)` asks PowerDNS to notify secondaries
of a primary or producer zone. `client.Zone.Retrieve(ctx, secondaryID)`
asks a secondary to retrieve its zone from a configured primary. Both
return `(*poweradmin.Response, error)`. HTTP 202 confirms that PowerDNS
accepted the request. Completion is asynchronous. If the response is
ambiguous or identifies a different zone, the SDK returns an error.
Check the server before retrying because the request may already be queued.

The caller needs zone visibility, permission to edit zone settings and
the update operation when using a key. HTTP 409 indicates an incompatible
zone type or missing primary. HTTP 501 indicates that the PowerDNS API is
unavailable in the server configuration. The existing `IZoneClient`
interface stays unchanged.

## Dynamic DNS

**SDK v5.0.0** · Poweradmin 4.5+

`client.DynamicDNS.Update` sets the A and AAAA records of a hostname, the way
a dynamic DNS client does (4.5+). The hostname must lie in a zone the user
owns, and the user needs `zone_content_edit_own` or
`zone_content_edit_own_as_client`; `user_is_ueberuser` alone is refused with
403:

```go
res, _, err := client.DynamicDNS.Update(ctx, poweradmin.DynamicDNSUpdateOpts{
    Hostname:  "home.example.com",
    IPv4:      []string{"198.51.100.7"},
})
if err != nil {
    log.Fatal(err)
}
if !res.Changed {
    fmt.Println("Already up to date")
}
```

With only IPv4 supplied, setting `Dualstack: true` also removes the AAAA records.

A scoped API key needs the create and update operations, plus delete when the
update removes records. Unknown hostnames answer 404 (`IsNotFound`).
