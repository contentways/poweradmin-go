# Records and RRSets

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Looking up records

**SDK v5.0.0** · Poweradmin 4.3.0+

Use `Zone.GetByName` to find the zone ID, then list a single record type.
Keep record IDs as strings. Some Poweradmin backends return opaque IDs.

```go
zone, _, err := client.Zone.GetByName(ctx, "example.com")
if err != nil {
    log.Fatal(err)
}
records, _, err := client.Record.List(ctx, zone.ID, poweradmin.RecordListOpts{Type: "A"})
if err != nil {
    log.Fatal(err)
}
for _, record := range records {
    fmt.Println(record.ID, record.Name, record.Content)
}
```

For a complete set of values at a given name and type, use
`client.RRSet.Get(ctx, zone.ID, "www", "A")`. An RRSet upsert replaces the
set, so include all values you want to keep.

## Checked RRSet operations

**SDK v5.1.0** · [Requirements](compatibility.md#feature-availability)

Checked calls work with the existing RRSet API. The conditional write in
the example also requires [server-side version checks](#conditional-record-and-rrset-writes).

Use `sets := client.RRSet.Checked()` to validate complete RRSet responses
and disable HTTP redirects and SDK retries for these calls. Existing methods
on `client.RRSet` keep their original signatures. For dotted owners, checked
reads and replacements can require access to the zone details to compare
relative names. Lists distinguish an empty array from a missing collection.

```go
sets := client.RRSet.Checked()
set, resp, err := sets.Get(ctx, zoneID, "www", "A")
if err != nil {
    log.Fatal(err)
}
tag := resp.RRSetETag()
if tag == "" {
    log.Fatal("server did not supply a version")
}
_, err = sets.IfMatch(tag).Upsert(ctx, zoneID, poweradmin.RRSetUpsertOpts{
    Name: set.Name, Type: set.Type, TTL: 300, Records: set.Records,
})
if err != nil {
    log.Fatal(err)
}
```

A checked replacement requires HTTP 200 and matching owner, type, TTL and
members. A checked deletion requires HTTP 204. Read back the target before
retrying after `ErrRRSetUnconfirmed` or `ErrIfMatchUnconfirmed`. A stale
version can be detected with `poweradmin.IsPreconditionFailed(err)`.

## Record comments

**SDK v5.1.0** · [Requirements](compatibility.md#feature-availability)

Use the comment-aware methods on `client.Record` with Poweradmin servers
that expose `comment` on API v2 records. They preserve the original v5
record types and interfaces. `RecordWithComment` embeds `Record` and adds
`Comment *string` and `CommentPresent bool`. A nil pointer with
`CommentPresent` set means the server returned JSON null. If the field is
missing, clearing a comment is unconfirmed. Older servers, including 4.5.1, may accept a write and ignore
the comment. Check the returned value if persistence matters.

For single-record creation and updates, use
`errors.Is(err, poweradmin.ErrRecordWriteUnconfirmed)` to detect a successful
HTTP status without a usable record confirmation. Inspect the zone before
retrying. An update can change the opaque ID returned by PowerDNS.

```go
rec, _, err := client.Record.CreateWithComment(ctx, zoneID, poweradmin.RecordCreateOpts{
    Name: "www.example.com", Type: "A", Content: "192.0.2.10", TTL: 300,
}, "Primary web server")
if err != nil {
    log.Fatal(err)
}

updated, _, err := client.Record.UpdateWithComment(ctx, zoneID, rec.ID,
    poweradmin.RecordUpdateOpts{}, new("Managed by operations"))
if err != nil {
    log.Fatal(err)
}
if updated.Comment != nil {
    fmt.Println(*updated.Comment)
}
```

On update, pass `nil` to preserve the stored comment, `new("")` to clear it,
or a pointer to the replacement text. The server trims whitespace. Use the
returned ID for subsequent calls because a rename can change it.

Read one record with `GetByIDWithComment(ctx, zoneID, recordID)`. Use
`ListWithComments` for one page or `AllWithComments` for all matching pages.
Both accept `RecordListOptions`, including a case-insensitive comment filter.

```go
records, err := client.Record.AllWithComments(ctx, zoneID, poweradmin.RecordListOptions{
    Comment: "operations",
})
if err != nil {
    log.Fatal(err)
}
fmt.Printf("Found %d records\n", len(records))
```

For bulk changes, each create or update can set a stored comment. The
top-level `BulkRecordsOpts.Comment` supplies the audit reason for the batch.
Delete operations cannot set a stored comment.

```go
ops := []poweradmin.BulkRecordOperationWithComment{{
    BulkRecordOperation: poweradmin.BulkRecordOperation{
        Action: "update", RecordID: recordID,
    },
    Comment: new(""),
}}
_, _, err := client.Record.BulkWithComments(ctx, zoneID, ops,
    poweradmin.BulkRecordsOpts{Comment: "Remove outdated ownership note"})
if err != nil {
    log.Fatal(err)
}
```

The SQL backend supports per-record comments. The PowerDNS API backend
shares one comment across the RRSet. When multiple operations set a comment
on the same name and type, the last one wins.

## Conditional record and RRSet writes

**SDK v5.1.0** · [Requirements](compatibility.md#feature-availability)

On servers with [RRSet version support](https://github.com/poweradmin/poweradmin/pull/2076),
each record shares a quoted ETag with its entire RRSet. Save the tag from
the read you based your edit on.

```go
rec, resp, err := client.Record.GetByID(ctx, zoneID, recordID)
if err != nil {
    return err
}
tag := resp.RRSetETag()
if tag == "" {
    return poweradmin.ErrIfMatchUnsupported
}
ttl := rec.TTL + 60
_, _, err = client.Record.IfMatch(tag).Update(ctx, zoneID, recordID,
    poweradmin.RecordUpdateOpts{TTL: &ttl})
if poweradmin.IsPreconditionFailed(err) {
    // Read the latest state and reconcile the edit before trying again.
    log.Print("The RRSet changed")
}
return err
```

Use `Record.IfMatch(tag)` with Create, CreateWithResult, CreateWithComment,
Update, UpdateWithComment or Delete. Use `RRSet.IfMatch(tag)` with Upsert or
Delete. Pass multiple quoted tags as separate arguments to accept any one,
or `"*"` alone to require existence. Use `@` for the zone apex. Conditional
creation adds a member to an existing set. Ordinary writes, bulk requests
and dry runs are unchanged.

Each conditional call requires read access and performs a GET first.
For dotted owner names, including rename targets, the SDK also reads the
zone to distinguish relative names from fully qualified names. Use ASCII
or Punycode names. Numeric record IDs may have leading zeros. Other IDs
are compared exactly.
If that lookup fails, the SDK returns the lookup error (including HTTP 404).
Missing or unrecognized versions stop the write with `ErrIfMatchUnsupported`.
A local mismatch returns `ErrPreconditionFailed` and the GET response.
The SDK also sends If-Match on the write. `IsPreconditionFailed` recognizes
both a local mismatch and an HTTP 412 from an intervening change.

If the server returns an unexpected success status, incomplete resource
or ambiguous success envelope, the SDK returns `ErrIfMatchUnconfirmed`.
Read back the current state before retrying. A confirmed write can lack
a new ETag. Fetch a fresh version before the next conditional operation.

Every replica must enforce If-Match and proxies must preserve the headers.
The server checks DNS state before writing, so a concurrent change after
that check can still be lost. Comments, row IDs and companion PTR changes
are outside the version. Renames check only the original RRSet.

## Previewing an RRSet replacement

**SDK v5.1.0** · [Requirements](compatibility.md#feature-availability)

`RRSet.DryRun` previews the same full set you would pass to `RRSet.Upsert`.
Use it only when **every replica** supports
[RRSet previews](https://github.com/poweradmin/poweradmin/pull/2075).
Older servers can ignore `dry_run` and apply a replacement.

```go
preview, _, err := client.RRSet.DryRun(ctx, zoneID, poweradmin.RRSetUpsertOpts{
    Name: "www", Type: "A", TTL: 300,
    Records: []poweradmin.RRSetRecord{{Content: "192.0.2.10"}},
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(len(preview.Added), len(preview.Removed), len(preview.Unchanged))
```

Each call first sends a PUT with an invalid `dry_run` value and no RRSet data.
An expected HTTP 400 appears in metrics. Only the specific validation message
for that field permits the preview to proceed. A different error format may
prevent discovery. The two requests can reach different replicas.

- `ErrRRSetDryRunUnsupported` means the SDK withheld the proposed records.
- `ErrRRSetDryRunUnconfirmed` means the server may have received them.
  Read the RRSet before retrying. Use `errors.Is` to test either error.

The SDK checks the combined `Added` and `Unchanged` records against the
requested values, including TTL, priority, disabled state and multiplicity.
It accepts equivalent IPv6 notation, TXT quoting and common DNS target
name formatting. Use ASCII (Punycode) for internationalized names. An
unrecognized server transformation can yield `ErrRRSetDryRunUnconfirmed`.
A modified record appears in both `Removed` and `Added`. Previews require
read and write access and skip PowerDNS write-time checks. The zone can
change between preview and replacement.

For multi-record operations, see [Bulk record changes](bulk.md).
