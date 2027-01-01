# Approval workflows and auditing

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Change requests

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

When Poweradmin has `approval.enabled` set, file record changes for review
without applying them. A disabled approval workflow can return HTTP 404.

```go
requests, _, err := client.ChangeRequest.Create(ctx, zoneID, poweradmin.ChangeRequestCreateOpts{
    Comment: "Move the web service",
    Actions: []poweradmin.ChangeRequestAction{{
        Op: poweradmin.ChangeOpAdd,
        Record: &poweradmin.ChangeRequestRecord{
            Name: new("www"), Type: new("A"), Content: new("192.0.2.10"), TTL: new(300),
        },
    }},
})
if err != nil {
    log.Fatal(err)
}
for _, request := range requests {
    fmt.Println(request.ID, request.Status)
}
```

Each add or delete creates a separate request. Edits are grouped together.
Use a string `RecordID` for edits and deletes. Nil record fields preserve
stored values on edit. Submit `ChangeOpZoneDelete` as the only action.
Poweradmin can omit unchanged edits. The SDK verifies returned operations,
record IDs and explicitly submitted fields against the request.

A failed submission may already have filed some requests. Inspect
`APIError.ChangeRequestDetails()` before retrying. If diagnostics are
ambiguous or unrelated, this method returns
`ErrInvalidChangeRequestDiagnostics` and the SDK withholds the response
data. Check pending requests before retrying or cancelling anything.

`List` and `All` default to pending requests. Filter by `ZoneID` and
`Status`, or use `ChangeStatusAll` for the full history. A deleted zone
can appear with ID zero. `GetByID` includes `StaleActions` and
`BaseSerialMismatch`. Treat the optional zone snapshot as sensitive.

Reviewers can call `Approve(ctx, id, comment)` to apply changes or
`Reject(ctx, id, comment)` to decline them. The requester can withdraw
a pending request with `Cancel(ctx, id)`. Check the current state after
an uncertain response before issuing another decision. A successful
`Approve` requires a reviewer, review time and application time. A read
may show an approved request while the backend write is still in progress.

## Audit log

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

Administrators can query record and zone changes with `Audit.List` for one
page or `Audit.All` for every matching page. A zone-restricted key cannot
read this global log, even when the query specifies a zone.

```go
changes, _, err := client.Audit.List(ctx, poweradmin.AuditListOptions{
    ListOptions: poweradmin.ListOptions{PerPage: 25},
    Source:      poweradmin.AuditSourceAPI,
    ZoneID:      zoneID,
    APIKeyID:    keyID,
})
if err != nil {
    log.Fatal(err)
}
for _, change := range changes {
    fmt.Println(change.ID, change.Timestamp, change.Action)
}
```

You can also filter by `User` and `Action`. The server allows up to 100
entries per page. Use `AuditSourceUnknown` to select historical entries
whose `Source` is nil. A revoked key's ID remains useful for audit queries.
`BeforeState` and `AfterState` contain raw JSON and may include sensitive
DNS data. Avoid logging whole entries. Both methods reject incomplete entries
and duplicate IDs. `All` also checks for changes in the total across pages.
Offset pagination cannot guarantee a consistent snapshot during writes.
