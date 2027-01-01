# Filtering, sorting and pagination

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Pagination

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

Use `ListOptions.Query` for a case-insensitive substring search (`q`) and
`Sort` for comma-separated fields with optional `:asc` or `:desc` directions.
Sort fields depend on the endpoint. Include a unique field such as the zone
ID to break ties across pages.

```go
zones, resp, err := client.Zone.ListWithOptions(ctx, poweradmin.ListOptions{
    Query:   "example",
    Sort:    "name:asc,id:desc",
    Page:    1,
    PerPage: 25,
})
if err != nil {
    log.Fatal(err)
}
fmt.Printf("Received %d zones\n", len(zones))
if page := resp.Meta.Pagination; page != nil {
    fmt.Printf("Page %d of %d (%d zones total)\n", page.Page, page.LastPage, page.Total)
}
```

Use `AllWithOptions` to collect every matching page. It starts at page one
regardless of `Page`, defaults to 100 items per page and returns no partial
results on error. Use `All` for an unfiltered collection.

```go
records, err := client.Record.AllWithOptions(ctx, zoneID, poweradmin.RecordListOptions{
    ListOptions: poweradmin.ListOptions{Sort: "name:asc,content:asc", PerPage: 50},
    Type:     "A",
    Name:     "www",
    Content:  "192.0.2.",
})
if err != nil {
    log.Fatal(err)
}
fmt.Printf("Found %d matching records\n", len(records))
```

| Client | Single page | Options |
| --- | --- | --- |
| Zone, User, Group, Permission | ListWithOptions | ListOptions |
| Record | ListWithOptions | RecordListOptions |
| RRSet | ListWithOptions | RRSetListOptions |
| PermissionTemplate | ListWithOptions | PermissionTemplateListOptions |
| ZoneTemplate | ListWithOptions | ListOptions |
| Group | MembersWithOptions / ZonesWithOptions | ListOptions |
| ZoneTemplate | RecordsWithOptions | ZoneTemplateRecordListOptions |

For nested collections, use `Group.AllMembers`, `Group.AllZones` or
`ZoneTemplate.AllRecords` with the parent ID and options.

Record, RRSet and template record filters accept an exact `Type` and
substrings for `Name` and `Content`. A matching record selects the entire
RRSet. Records also support `Comment`. Permission templates accept
`Type` values of `user`, `group` and, on supporting servers, `api_key`.
For key-specific grants, use the [dedicated template client](api-keys.md#dedicated-api-key-permission-templates).
For exact lookups, use `GetByName` on
zones, users, groups and both template clients, or `User.GetByEmail`.

The original v5 methods, `ListOpts`, `RecordListOpts` and generated client
interfaces are unchanged. The new methods are available on concrete clients.
`GetByEmail` rejects blank addresses and compares the entire address ignoring
case. An empty, unpaged email lookup triggers a search using `q` for older
servers with case-sensitive email matching.

Poweradmin 4.5.1 and earlier may ignore search, sorting or resource filters.
When a result contradicts a type, record name, content or comment filter,
the SDK returns an error
matching `errors.Is(err, poweradmin.ErrFilterMismatch)`. The SDK does not
emulate server-side search or sorting. A first response without pagination
metadata is treated as complete. Missing metadata on subsequent pages,
inconsistent totals and incomplete pages cause an error.
