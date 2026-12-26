# poweradmin-go

A Go client library for the [Poweradmin](https://www.poweradmin.org/) DNS
management API (v2).

```go
import "github.com/contentways/poweradmin-go/v4/poweradmin"
```

## Version compatibility

| poweradmin-go | Import path                                   | Poweradmin | Go     |
| ------------- | --------------------------------------------- | ---------- | ------ |
| 4.x           | `github.com/contentways/poweradmin-go/v4/...` | 4.3.0+     | ≥ 1.26 |
| 3.x           | `github.com/contentways/poweradmin-go/v3/...` | 4.3.0+     | ≥ 1.26 |
| 1.1.x         | `contentways.dev/contentways/poweradmin-go/...` | 4.3.0+   | ≥ 1.26 |
| 1.0.x         | `contentways.dev/contentways/poweradmin-go/...` | < 4.3.0  | ≥ 1.26 |

Some features need a newer server; they are marked in
[Resources](#resources). Calling them against an older Poweradmin returns a
404 error.

Poweradmin 4.3.0 standardized the v2 API so every endpoint wraps its payload
under a named key (`data.zones`, `data.records`, `data.rrset`, …). Earlier
releases returned most collection and single-resource endpoints as bare
arrays/objects. Pick the client line that matches your server: use 1.0.x
against Poweradmin older than 4.3.0, and a newer line against 4.3.0 and newer.

### Upgrading from v3

Breaking changes:

- Imports move from `.../poweradmin-go/v3/poweradmin` to
  `.../poweradmin-go/v4/poweradmin`.
- `UserUpdateOpts`, `GroupUpdateOpts` and `RecordUpdateOpts` use pointer
  fields; only non-nil fields are sent. Build them with Go 1.26's `new(expr)`:
  `RecordUpdateOpts{Content: new("192.0.2.10")}`.
- `UserClient.Delete(ctx, id, UserDeleteOpts)` returns the number of
  transferred zones. Set `TransferToUserID` when the user still owns zones.
- `ZoneCreateOpts.Template` (string) is now `TemplateID` (int, 0 = none).
- `ZoneUpdateOpts.Account` was removed: the API cannot change the account
  after creation, so the field never had an effect.
- `Zone.SOASerial` and `Zone.DNSSECSigned` were removed because no Poweradmin
  release returns them; use `ZoneClient.GetDNSSEC` (Poweradmin 4.5+) for the
  DNSSEC status.
- `Record.ZoneID` is an `int` instead of `int64`.

Fixes and additions that change behaviour:

- Numeric record IDs returned by the API are decoded correctly.
- `APIError.Message` carries the API's message (e.g. `Zone already exists`)
  instead of the raw JSON response body.
- `ZoneUpdateOpts.Masters` now actually updates the masters; the new
  `ZoneUpdateOpts.Name` renames a zone.
- `User.Update`, `ZoneTemplate.Update` and `ZoneTemplate.UpdateRecord` return
  the persisted object. Because the API returns no data for these calls, each
  performs an additional GET.
- `ZoneCreateOpts` supports `EnableDNSSEC`, `OwnerUserID`, `GroupIDs` and
  `WithoutUserOwner`; `GroupUpdateOpts` supports `PermTemplID`.
- `Zone.GetByName` and `User.GetByName` use the server-side filters.
- With `WithRetry`, POST and PATCH are no longer replayed on 5xx or network
  errors (see [Retries](#retries)).

## Installation

```sh
go get github.com/contentways/poweradmin-go/v4
```

Requires Go 1.26 or newer.

## Quickstart

```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/contentways/poweradmin-go/v4/poweradmin"
)

func main() {
    client, err := poweradmin.NewClient(
        poweradmin.WithBaseURL("https://dns.example.com"),
        poweradmin.WithAPIKey("your-api-key"),
        poweradmin.WithRetry(3),
    )
    if err != nil {
        log.Fatal(err)
    }

    zones, err := client.Zone.All(context.Background())
    if err != nil {
        log.Fatal(err)
    }
    for _, z := range zones {
        fmt.Printf("[%d] %s (%s)\n", z.ID, z.Name, z.Type)
    }
}
```

A more complete CLI example lives in [`examples/main.go`](examples/main.go).

## Authentication

Two authentication methods are supported:

```go
// API key (recommended) — sent as an Authorization: Bearer token.
poweradmin.WithAPIKey("your-api-key")

// HTTP Basic auth.
poweradmin.WithBasicAuth("user", "password")
```

## Client options

| Option                  | Purpose                                              |
| ----------------------- | ---------------------------------------------------- |
| `WithBaseURL`           | Base URL of the Poweradmin instance                  |
| `WithAPIKey`            | Bearer token authentication                          |
| `WithBasicAuth`         | HTTP Basic authentication                            |
| `WithAPIVersion`        | Override API version prefix (default `v2`)           |
| `WithHTTPClient`        | Inject a custom `*http.Client`                       |
| `WithTimeout`           | HTTP timeout (default 30s)                           |
| `WithRetry`             | Retry on network errors, 429, and 5xx                |
| `WithRetryBackoff`      | Custom backoff strategy (defaults to exp + jitter)   |
| `WithDebugWriter`       | Log requests to an `io.Writer` (e.g. `os.Stderr`)    |

## Resources

The client exposes the Poweradmin API resources as services on the client:

| Service                       | Endpoint                          |
| ----------------------------- | --------------------------------- |
| `client.Zone`                 | `/v2/zones`                       |
| `client.Record`               | `/v2/zones/{id}/records`          |
| `client.RRSet`                | `/v2/zones/{id}/rrsets`           |
| `client.ZoneTemplate`         | `/v2/zone-templates`              |
| `client.User`                 | `/v2/users`                       |
| `client.Group`                | `/v2/groups`                      |
| `client.Permission`           | `/v2/permissions`                 |
| `client.PermissionTemplate`   | `/v2/permission-templates`        |
| `client.DNSSEC`               | `/v2/zones/{id}/dnssec/...` (4.5+) |
| `client.Server`               | `/v2/server/status` (4.5+)        |
| `client.DynamicDNS`           | `/v2/dynamic-dns` (4.5+)          |

Each list endpoint provides:

- `List(ctx, opts)` — one page of results plus the raw `*Response`
- `All(ctx, ...)` — iterates all pages and returns a single slice
- `GetByName(ctx, name)` — convenience lookup (linear scan over pages)

## DNSSEC

All DNSSEC endpoints, including `/zones/{id}/dnssec`, are new in Poweradmin
4.5; on 4.4.x every call below answers 404. Signing a zone and reading its DS
records is part of `client.Zone`:

```go
dnssec, _, err := client.Zone.SetDNSSEC(ctx, zoneID, true)
for _, ds := range dnssec.DSRecords {
    fmt.Printf("DS %d %d %d %s\n", ds.KeyTag, ds.Algorithm, ds.DigestType, ds.Digest)
}
```

Managing individual keys and rectifying a zone lives in `client.DNSSEC`. New keys are inactive unless `Active` is set;
every key carries its DNSKEY and DS records:

```go
key, _, err := client.DNSSEC.AddKey(ctx, zoneID, poweradmin.DNSSECKeyCreateOpts{
    Type:      poweradmin.DNSSECKeyTypeCSK,
    Algorithm: "ecdsa256",
    Bits:      256,
    Active:    true,
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(key.DS) // publish these at the parent zone / registrar

key, _, err = client.DNSSEC.SetKeyActive(ctx, zoneID, key.ID, false)

keys, _, err := client.DNSSEC.ListKeys(ctx, zoneID)
_, err = client.DNSSEC.Rectify(ctx, zoneID)
```

The server validates algorithm and key size (e.g. `ecdsa256` needs 256 bits)
and returns a 400 error with the reason otherwise. Changing keys requires the
`zone_dnssec_manage_own` permission and ownership of the zone; administrators
need neither. If Poweradmin cannot reach PowerDNS, the key endpoints answer
502; `AddKey` can also answer 500 if PowerDNS becomes unreachable between the
key check and the write. `Rectify` answers 409 for unsigned, presigned,
secondary and consumer zones.

## Server status

`client.Server.Status` reports the state of the PowerDNS server behind
Poweradmin (4.5+). It needs the `server_status_view` permission, which
administrators have implicitly. The status covers the whole server, so an API
key restricted to particular zones always gets 403:

```go
status, _, err := client.Server.Status(ctx, poweradmin.ServerStatusOpts{
    Metrics: []string{"uptime", "udp-queries"}, // empty returns all metrics
})
if poweradmin.IsServiceUnavailable(err) {
    // Poweradmin is up, but PowerDNS is not reachable (HTTP 503)
}
```

`status.Running` is always true when `err` is nil; a stopped or unreachable
PowerDNS only shows up as the 503 error.

`IncludeSlaves: true` additionally requires the `supermaster_view` permission,
because the result lists the autoprimary addresses; without it the request
fails with 403.

For monitoring, consider a client without `WithRetry`: the call is a GET, so
a 503 would otherwise be retried before it is reported.

## Dynamic DNS

`client.DynamicDNS.Update` sets the A and AAAA records of a hostname, the way
a dynamic DNS client does (4.5+). The hostname must lie in a zone the user
owns, and the user needs `zone_content_edit_own` or
`zone_content_edit_own_as_client`; `user_is_ueberuser` alone is refused with
403:

```go
res, _, err := client.DynamicDNS.Update(ctx, poweradmin.DynamicDNSUpdateOpts{
    Hostname:  "home.example.com",
    IPv4:      []string{"198.51.100.7"},
    Dualstack: true, // also remove the AAAA records
})
if err == nil && !res.Changed {
    // the records already had these addresses
}
```

A scoped API key needs the create and update operations, plus delete when the
update removes records. Unknown hostnames answer 404 (`IsNotFound`).

## Poweradmin 4.5 additions

Besides the new resources above, 4.5 added these options. Older servers ignore
the new request fields and leave the new result fields empty.

| SDK                                                     | Purpose |
| ------------------------------------------------------- | ------- |
| `ZoneCreateOpts.SOAEditAPI`                             | SOA-EDIT-API policy of a new zone (`SOAEditAPIOff` disables it) |
| `RecordClient.CreateWithResult`, `Record.PTRCreated`    | stored record and whether `CreatePTR` created a PTR record |
| `RecordUpdateOpts.UpdatePTR`, `Record.PTRUpdated`       | keep the PTR record in sync when an A/AAAA record changes |
| `RecordClient.BulkWithOpts`, `BulkRecordsOpts.Comment`  | change reason; required when the server sets `logging.require_change_comment` |
| `UserCreateOpts.GroupIDs`, `GroupNames`                 | add a new user to groups (needs `user_is_ueberuser`) |
| `UserClient.CreateWithResult`                           | the group memberships that were actually created |
| `User.Groups`, `User.PermTemplName`                     | memberships and template name in user responses |
| `GroupClient.DeleteWithOpts`, `GroupDeleteOpts.Confirm` | delete a group that still owns zones; without it 4.5 answers 409 (`IsConflict`) |

## Explicit zero values in bulk updates

Bulk operations omit zero values by default. To re-enable a record and reset
its priority while preserving its TTL, use a keyed literal:

```go
op := poweradmin.BulkRecordOperation{
    Action: "update", RecordID: "42",
    Disabled: false, SetDisabled: true,
    Priority: 0, SetPriority: true,
}
```

Use `SetTTL: true` to send a zero TTL where supported. Non-zero values are
always sent. Existing callers using unkeyed operation literals must switch
to keyed fields when upgrading.

## Pagination

List endpoints accept a `ListOpts` containing `Page` and `PerPage`. The
`*Response` value carries pagination metadata; use `All` to consume every
page transparently.

```go
zones, resp, err := client.Zone.List(ctx, poweradmin.ListOpts{
    Page:    1,
    PerPage: 100,
})
_ = resp.Pagination // *schema.Pagination
```

## Structured error responses

For a failed bulk request, Poweradmin can return per-operation diagnostics
in `data.errors`. Keep treating the request as failed even if counters are
present, as the transaction may have rolled back.

```go
if apiErr, ok := errors.AsType[*poweradmin.APIError](err); ok {
    var details struct{ Errors []string }
    if data := apiErr.Data(); data != nil {
        if decodeErr := json.Unmarshal(data, &details); decodeErr != nil {
            return decodeErr
        }
        // Inspect details.Errors without logging sensitive record values.
    }
}
```

`Data()` returns nil for absent or null data. Use keyed `APIError` literals
when constructing errors in tests.

## Retries

`WithRetry(n)` enables automatic replays on transient failures with
exponential backoff and jitter. `n` is the total number of attempts including
the first one; values below 2 disable retrying.

HTTP 429 is retried for every request. Network errors and 5xx responses are
only retried for idempotent methods (GET, PUT, DELETE): a POST or PATCH that
failed with a 502 may already have been applied by the server, and replaying
it could create a duplicate zone or record.

```go
poweradmin.WithRetry(5)
poweradmin.WithRetryBackoff(func(attempt int) time.Duration {
    return time.Duration(attempt) * time.Second
})
```

## Debug logging

```go
poweradmin.WithDebugWriter(os.Stderr)
```

One line is written per HTTP request: method, path, status, and duration.

## Development

Pre-commit hooks (formatting, `go mod tidy`, `go generate`, `golangci-lint`)
are configured in [`.pre-commit-config.yaml`](.pre-commit-config.yaml):

```sh
pip install pre-commit
pre-commit install
```

Run the test suite:

```sh
go test ./...
```

Regenerate the interface stubs after changing a service:

```sh
go generate ./...
```

## License

[MIT](LICENSE.md) © contentways
