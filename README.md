# poweradmin-go

A Go client for the [Poweradmin](https://www.poweradmin.org/) DNS management
API v2. Manage zones, records, DNSSEC keys, users and groups from Go.

[Go reference](https://pkg.go.dev/github.com/contentways/poweradmin-go/v5/poweradmin) ·
[Releases](https://github.com/contentways/poweradmin-go/releases) ·
[Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md)

## Installation

The v5 development branch requires Go 1.26.3 or later. To try it locally
from a consuming module, replace the path below with your checkout.

```sh
go mod edit -replace github.com/contentways/poweradmin-go/v5=/path/to/poweradmin-go
go get github.com/contentways/poweradmin-go/v5/poweradmin@v5.0.0
```

## Quickstart

Set `POWERADMIN_URL` to the instance URL (for example
`https://dns.example.com`). The client appends `/api/v2` automatically.
Supply `POWERADMIN_API_KEY` through your environment or secret manager.
A key with read access to zones is sufficient for this example.

Save the following as `main.go` and run `go run .` to list the visible zones.

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os"
    "time"

    "github.com/contentways/poweradmin-go/v5/poweradmin"
)

func main() {
    client, err := poweradmin.NewClient(
        poweradmin.WithBaseURL(os.Getenv("POWERADMIN_URL")),
        poweradmin.WithAPIKey(os.Getenv("POWERADMIN_API_KEY")),
        poweradmin.WithRetry(3),
    )
    if err != nil {
        log.Fatal(err)
    }

    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()
    zones, err := client.Zone.All(ctx)
    if err != nil {
        log.Fatal(err)
    }
    for _, z := range zones {
        fmt.Printf("[%d] %s (%s)\n", z.ID, z.Name, z.Type)
    }
}
```

From a checkout of this repository, the [example CLI](examples/main.go)
uses the same environment variables:

```sh
go run ./examples list-zones
go run ./examples list-records example.com
```

The snippets below assume an initialized `client` and context `ctx`. Replace
example names and IDs with your own before running any write operation.

## Version compatibility

| poweradmin-go | Import path                                   | Poweradmin | Go     |
| ------------- | --------------------------------------------- | ---------- | ------ |
| 5.x (dev)     | `github.com/contentways/poweradmin-go/v5/...` | 4.3.0+     | ≥ 1.26.3 |
| 4.x           | `github.com/contentways/poweradmin-go/v4/...` | 4.3.0+     | ≥ 1.26.3 for v4.2.1 |
| 3.x           | `github.com/contentways/poweradmin-go/v3/...` | 4.3.0+     | ≥ 1.26 |

See [Resources](#resources) for endpoint availability and
[Poweradmin 4.5 additions](#poweradmin-45-additions) for optional fields.
An older server may return HTTP 404 for an unavailable endpoint or ignore
an unsupported request field.

All listed SDK versions require Poweradmin 4.3.0 or later because they expect
named response fields such as `data.zones`, `data.records` and `data.rrset`.

### Upgrading from v4 to v5

Change imports to `github.com/contentways/poweradmin-go/v5/poweradmin`.
Resource fields on `Client` now hold concrete values. Calls like
`client.Zone.GetByID(ctx, id)` still work. If you assigned a fake directly
to `client.Zone`, inject it into the consuming service instead.

```go
type Service struct {
    Zones poweradmin.IZoneClient
}

func NewService(client *poweradmin.Client) Service {
    return Service{Zones: &client.Zone}
}
```

Tests can use `Service{Zones: fake}`. For smaller fakes, define a local
interface with just the methods you call. Generated schema conversions
can copy maps, slices and pointers. Avoid relying on shared mutable data.

### Upgrading from v3 to v4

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

## Authentication

Two authentication methods are supported:

```go
// API key (recommended) — sent as an Authorization: Bearer token.
poweradmin.WithAPIKey(os.Getenv("POWERADMIN_API_KEY"))

// HTTP Basic auth.
// Requires api.basic_auth_enabled = true in Poweradmin.
// Disabled by default.
poweradmin.WithBasicAuth(os.Getenv("POWERADMIN_USER"), os.Getenv("POWERADMIN_PASSWORD"))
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
| `WithRetry`             | Retry transient failures by [method](#retries)                |
| `WithRetryBackoff`      | Custom backoff strategy (defaults to exp + jitter)   |
| `WithDebugWriter`       | Log requests to an `io.Writer` (e.g. `os.Stderr`)    |
| `WithInstrumentation`   | Record [Prometheus metrics](#prometheus-metrics) in a supplied registry |

## Prometheus metrics

Pass a `prometheus.Registerer` to enable client metrics. For example, use
`prometheus` and `prometheus/promhttp` from `github.com/prometheus/client_golang`
to expose a private registry on your application's HTTP mux.

```go
reg := prometheus.NewRegistry()
client, err := poweradmin.NewClient(
    poweradmin.WithBaseURL(os.Getenv("POWERADMIN_URL")),
    poweradmin.WithAPIKey(os.Getenv("POWERADMIN_API_KEY")),
    poweradmin.WithInstrumentation(reg),
)
if err != nil {
    return err
}
mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
```

Instrumentation is off by default. The SDK never starts a server or chooses a
global registry. Clients sharing a registry aggregate their metrics. Use
`prometheus.WrapRegistererWithPrefix` to separate clients if needed.
Passing `nil` disables instrumentation. A typed nil registerer or a conflicting
registration causes `NewClient` to return an error. The SDK wraps the transport
on a shallow copy of the HTTP client, preserving the caller's transport.

| Metric | Type | Labels |
| --- | --- | --- |
| `poweradmin_api_requests_total` | Counter | `api_endpoint`, `method`, `code` |
| `poweradmin_api_request_duration_seconds` | Histogram | `method` |
| `poweradmin_api_in_flight_requests` | Gauge | None |
| `poweradmin_api_retries_total` | Counter | `method`, `reason` |
| `poweradmin_api_transport_errors_total` | Counter | `method`, `reason` |

Each HTTP round trip counts separately, including followed redirects and SDK
retries. Duration and in-flight requests cover the wait for response headers
or an error, excluding retry backoff and body decoding. A rejected redirect
records its HTTP status and stops the request. Only SDK retries increment
the retry counter, with reason `rate_limit` (429), `server_error` (5xx) or
`transport_error`.

A context canceled before the request starts produces no HTTP metrics.
Canceling a running request records `code="canceled"` without a transport
error. Other transport failures use `code="error"` and increment the error
counter with reason `timeout`, `network`, `tls` or `other`.

Methods are lowercase. Endpoint labels use fixed templates such as
`/zones/{id}/records/{record_id}`. Unknown paths and redirects outside the
configured API use `unknown`. Query parameters, identifiers, credentials
and error messages are never copied into labels.

Run [the Prometheus example](examples/prometheus/main.go) with
`POWERADMIN_URL` and `POWERADMIN_API_KEY` set to print a sample scrape.

```sh
go run ./examples/prometheus
```

## Resources

Endpoint paths below are relative to `/api`.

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
| `client.Capabilities`         | `/v2/capabilities`                |
| `client.ChangeRequest`        | `/v2/change-requests`, `/v2/zones/{id}/change-requests` |
| `client.Audit`                | `/v2/audit/changes`                |
| `client.Zone.Notify`          | `/v2/zones/{id}/notify`            |
| `client.Zone.Retrieve`        | `/v2/zones/{id}/retrieve`          |
| `client.APIKey`               | `/v2/api-keys`                     |

The last four entries require server support for
[change history](https://github.com/poweradmin/poweradmin/pull/2093),
[zone transfers](https://github.com/poweradmin/poweradmin/pull/2094) or
[key management](https://github.com/poweradmin/poweradmin/pull/2091).
Servers without these endpoints can return HTTP 404. The SDK makes no
requests to these endpoints unless you call the corresponding methods.

### Looking up records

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

## Discovering API capabilities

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

## Conditional record and RRSet writes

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

## Change requests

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

## Zone transfers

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

## API key management

Use an HTTPS base URL for all `client.APIKey` methods. `List(ctx)` returns
all manageable keys in one response. `GetByID(ctx, keyID)` returns metadata.
Only `Create` returns the secret. Pass it directly to secure storage.

```go
expiry := time.Now().Add(24 * time.Hour)
issued, _, err := client.APIKey.Create(ctx, poweradmin.APIKeyCreateOpts{
    Name:              "zone-reader",
    ZoneIDs:           []int{zoneID},
    AllowedOperations: []string{"view"},
    ReadOnly:          new(true),
    ExpiresAt:         &expiry,
})
if err != nil {
    log.Fatal(err)
}
// Supply your own secret store. Never print the revealed credential.
if err := storeSecret(issued.ID, issued.SecretKey.Reveal()); err != nil {
    log.Fatalf("Check key %d before retrying provisioning", issued.ID)
}
```

Omitted restrictions inherit the calling key's limits on creation and stay
unchanged on update. Empty slices are rejected because Poweradmin interprets
them as unrestricted. Use `AllZones`, `AllOperations`, `NoExpiry` and
`NoPermissionTemplate` for explicit requests. The server enforces the
permission ceiling. Set `PermissionTemplateID` to use an `api_key` template.

`Update(ctx, keyID, poweradmin.APIKeyUpdateOpts{Disabled: new(true)})`
disables a key. Poweradmin rejects re-enabling a disabled key and widening
its scope. `Revoke(ctx, keyID)` permanently deletes it. After an uncertain
create, check `List` before retrying and revoke any unusable key.

`Create` and `Update` verify explicitly requested settings against the
returned metadata. A mismatch returns an `*poweradmin.APIKeyMismatchError`
and no credential. Use its `ID` to inspect the key before deciding whether
to revoke it. The SDK never retries or rolls back these operations.

The SDK redacts the one-time secret in formatted output and omits it from
JSON. Lifecycle responses expose only HTTP status. API errors retain their
status without server-provided messages or data. The SDK suppresses debug
output for these calls. Protect logs from custom transports and proxies.

### API key scopes

`key.Scope()` copies the zone IDs, operation list and read-only flag of an
active key from the lifecycle response. Check its boolean result before
using the snapshot. The server still checks expiry, owner permissions,
template permissions and the actual operation.

The [lifecycle API](https://github.com/poweradmin/poweradmin/pull/2091)
does not expose [record restrictions](https://github.com/poweradmin/poweradmin/pull/2077)
or [zone settings restrictions](https://github.com/poweradmin/poweradmin/pull/2089).
Supply those rules from your deployment configuration for local checks.
These checks neither configure the server nor intercept SDK requests.
If a lifecycle response includes additional key metadata, the SDK cannot
know whether it imposes further restrictions. It returns
`ErrAPIKeyScopeUnknown` without exposing a credential or partial key.
This conservative check also rejects new informational fields. Inspect
the key on the server before retrying a create or update.

```go
scope, active := key.Scope()
if !active {
    return errors.New("inactive API key")
}
scope.ACMEOnly = true
scope.RecordNames = []string{"_acme-challenge.example.org"}
scope.RecordTypes = []string{"TXT"}
scope.RestrictZoneSettings = true
if err := scope.Validate(); err != nil {
    return err
}
if !scope.AllowsRecord(poweradmin.APIKeyOperationCreate, zoneID,
    "example.org", "_acme-challenge.example.org.", "TXT") {
    return errors.New("outside configured record scope")
}
```

Use absolute ASCII names or Punycode. A wildcard owner matches only that
literal owner. ACME allows TXT records under an `_acme-challenge` label
and excludes the zone apex. In `APIKeyScope`, nil lists are unrestricted
and empty lists allow nothing. Check both owners on rename. Use
`AllowsOperations` for combined operations and check the target of each
bulk item separately. `AllowsRRSetReplacement` requires create and update.
Pass the current record count and the number of distinct proposed contents
after DNS formatting. A shrinking set or an unknown count (pass -1)
also requires delete. Use `AllowsZoneCreate()` before creating a zone and
`AllowsZoneSettings` for mutations within an existing zone. An allowed
record operation alone does not grant access to companion PTR writes.

### Dedicated API key permission templates

Use `client.APIKey.PermissionTemplates()` on HTTPS deployments supporting
[API key templates](https://github.com/poweradmin/poweradmin/pull/2090).
A template limits the owner's permissions. It cannot grant extra rights.

```go
templates := client.APIKey.PermissionTemplates()
tpl, _, err := templates.Create(ctx, poweradmin.PermissionTemplateOpts{
    Name: "dns-reader", Descr: "DNS read access",
    Permissions: []int{viewPermissionID},
})
if err != nil {
    return err
}
opts := poweradmin.APIKeyCreateOpts{
    Name: "reader", ReadOnly: new(true), ZoneIDs: []int{zoneID},
    PermissionTemplateID: &tpl.ID,
}
// Pass opts to client.APIKey.Create and store the one-time secret securely.
```

`List` and `All` take `ListOptions`. `GetByName` and `GetByID` load full
permissions. Names need not be unique. `GetByName` checks all pages for
exact matches and returns `ErrAmbiguousAPIKeyTemplate` on a second match.
Prefer a reviewed ID when assigning permissions. The dedicated client
checks the type before `Update` and `Delete`. Both creation and update
require a name (up to 128 characters) and a nonblank description (up to
1,024 characters). Nil permissions on update
preserve existing grants and `[]int{}` explicitly clears them. Changes
affect every assigned key. Deleting an assigned template can return HTTP
409. Create and update verify the stored type and grants by ID. If
`errors.Is(err, poweradmin.ErrAPIKeyTemplateUnconfirmed)` is true,
inspect the stored template before retrying. An
`*APIKeyTemplateVerificationError` carries the ID of an accepted write.
Its `ReadError` describes a failed verification GET. A nil `ReadError`
means that the stored state differed from the request.

## Zone creation results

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

## Record comments

Use the comment-aware methods on `client.Record` with Poweradmin servers
that expose `comment` on API v2 records. They preserve the original v5
record types and interfaces. `RecordWithComment` embeds `Record` and adds
`Comment *string`. A nil pointer means the server returned null or omitted
the field. Older servers, including 4.5.1, may accept a write and ignore
the comment. Check the returned value if persistence matters.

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
fmt.Printf("Found %d records\\n", len(records))
```

For bulk changes, each create or update can set a stored comment. The
top-level `BulkRecordsOpts.Comment` supplies the audit reason for the batch.
Delete operations cannot set a stored comment.

```go
ops := []poweradmin.BulkRecordOperationWithComment{{
    BulkRecordOperation: poweradmin.BulkRecordOperation{
        Action: "update", RecordID: updated.ID,
    },
    Comment: new(""),
}}
_, _, err = client.Record.BulkWithComments(ctx, zoneID, ops,
    poweradmin.BulkRecordsOpts{Comment: "Remove outdated ownership note"})
if err != nil {
    log.Fatal(err)
}
```

The SQL backend supports per-record comments. The PowerDNS API backend
shares one comment across the RRSet. When multiple operations set a comment
on the same name and type, the last one wins.

## DNSSEC

Poweradmin 4.5 introduced zone signing and DNSSEC key management. Import
requires a newer server. Use `client.Zone` for signing and reading DS records.

```go
dnssec, _, err := client.Zone.SetDNSSEC(ctx, zoneID, true)
if err != nil {
    log.Fatal(err)
}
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
```

Use `ListKeys` to inspect installed keys, `SetKeyActive` to change their
state and `Rectify` to rectify the zone.

The server validates algorithm and key size (e.g. `ecdsa256` needs 256 bits)
and returns a 400 error with the reason otherwise. Changing keys requires the
`zone_dnssec_manage_own` permission and ownership of the zone; administrators
need neither. If Poweradmin cannot reach PowerDNS, the key endpoints answer
502; `AddKey` can also answer 500 if PowerDNS becomes unreachable between the
key check and the write. `Rectify` answers 409 for unsigned, presigned,
secondary and consumer zones.

### Importing a DNSSEC key

On servers supporting `POST /zones/{id}/dnssec/keys/import`, use an
ISC/BIND private key read from a trusted source. PowerDNS determines the
algorithm and key size. PEM input is unsupported. Imported keys default
to inactive. Poweradmin 4.5.1 and earlier return 404 for this endpoint.

```go
imported, _, err := client.DNSSEC.ImportKey(ctx, zoneID, poweradmin.DNSSECKeyImportOpts{
    Type:       poweradmin.DNSSECKeyTypeZSK,
    PrivateKey: string(keyBytes),
})
if err != nil {
    log.Fatal(err)
}
fmt.Println("Imported key", imported.ID, imported.Algorithm, imported.Active)
```

The result embeds `DNSSECKey` and includes an optional `SEP` flag. Before
sending the key the SDK checks for a positive zone ID, a supported key type
(`ksk`, `zsk`, `csk`), a maximum input size of 16 KiB and the ISC/BIND
version and algorithm headers. PowerDNS validates the key itself.

Imports require HTTPS by default. For local tests with disposable keys,
`AllowInsecureLoopback: true` permits HTTP only on literal loopback IPs
such as `127.0.0.1` or `[::1]`. Use a trusted endpoint and transport.
Custom transports have access to the request body.

The SDK disables retries, redirects and SDK debug logging during import.
It omits private material from formatted options and strips the request
body and headers from the returned request copy. Errors retain the HTTP
status with a fixed message instead of the server's error text and data.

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

## Bulk warnings and companion PTR records

Use `Record.BulkWithResult` to read warnings for any batch. Set `CreatePTR`
on individual A or AAAA creates to request a PTR in a writable reverse zone.
The SDK rejects this flag on other operations before sending the batch.

```go
ops := []poweradmin.BulkRecordOperationWithOptions{{
    BulkRecordOperation: poweradmin.BulkRecordOperation{
        Action: "create", Name: "www", Type: "A", Content: "192.0.2.10", TTL: 300,
    },
    CreatePTR: true,
    Comment:   new("Web server"),
}}
report, _, err := client.Record.BulkWithResult(ctx, zoneID, ops,
    poweradmin.BulkRecordsOpts{Comment: "Provision web server"})
if err != nil {
    log.Fatal(err)
}
for _, warning := range report.Warnings {
    log.Printf("Bulk warning: %s", warning)
}
```

A missing reverse zone can leave the forward record in place. The server
counts that create and includes a warning with the zero-based operation
index. The SDK preserves all messages in server order and makes no follow-up
writes. Poweradmin 4.3.0, 4.4.3 and 4.5.1 silently ignore bulk `create_ptr`
and omit warnings. Verify the reverse record if its presence is required.

`BulkWithResult` checks the total and per-action counts against the request.
It returns a nil report and an error for incomplete or inconsistent results.
An invalid response leaves the outcome uncertain. Check the records before
retrying. The existing `Bulk`, `BulkWithOpts` and `BulkWithComments` methods
still decode only the original result fields.

## Preview bulk record changes

Use `Record.BulkDryRun` with the same operations and audit reason as
`BulkWithResult`. Only use it when **every replica** supports bulk
`dry_run`. Poweradmin 4.3.0, 4.4.3 and 4.5.1 ignore this flag and can
apply the changes. Avoid mixed-version deployments during upgrades.

```go
// Use the operations from the previous example in place of a write.
preview, _, err := client.Record.BulkDryRun(ctx, zoneID, ops,
    poweradmin.BulkRecordsOpts{Comment: "Provision web server"})
if err != nil {
    log.Fatal(err)
}
log.Printf("Would create %d, update %d, delete %d",
    preview.Created, preview.Updated, preview.Deleted)
for _, warning := range preview.Warnings {
    log.Printf("Preview warning: %s", warning)
}
```

Each call first sends an incomplete operation with only the first action
and the batch reason to the same zone. An expected HTTP 400 appears in
logs and metrics. The SDK requires an explicit `success: false`, a single
failed operation and a boolean `data.dry_run: true` before sending the batch.
It rejects duplicate or ambiguous fields and checks the reply to the batch
separately. Neither request follows redirects or uses SDK retries, even on
HTTP 429. Configure custom transports and proxies to avoid replays too.

- `errors.Is(err, poweradmin.ErrBulkDryRunUnsupported)` means the capability
  check failed and the requested records were never sent.
- `errors.Is(err, poweradmin.ErrBulkDryRunUnconfirmed)` means the batch may
  have reached the server and the SDK could not confirm the preview.
  Check the forward and reverse zones before retrying. The probe and the
  batch can reach different servers. Use `errors.AsType[*poweradmin.APIError]`
  to inspect an underlying API error when present.
- For validation failures, use `APIError.BulkReport()` to inspect diagnostics.

SQL previews roll back the transaction. The PowerDNS API backend validates
against current zone data and cannot simulate all interactions within a
batch or all checks performed by PowerDNS. A successful preview provides
no guarantee that a later write will succeed.

## Explicit zero values in bulk updates

Since SDK v4.2.1, you can explicitly send zero values.
Bulk operations omit zero values by default. To re-enable a record and reset
its priority while preserving its TTL, use a keyed literal:

```go
op := poweradmin.BulkRecordOperation{
    Action: "update", RecordID: "42",
    Disabled: false, SetDisabled: true,
    Priority: 0, SetPriority: true,
}
_, _, err := client.Record.Bulk(ctx, zoneID, []poweradmin.BulkRecordOperation{op})
if err != nil {
    log.Fatal(err)
}
```

Use `SetTTL: true` to send a zero TTL where supported. Non-zero values are
always sent. Existing callers using unkeyed operation literals must switch
to keyed fields when upgrading.

## Pagination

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
`Type` values of `user` or `group`. For exact lookups, use `GetByName` on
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

## Structured error responses

Since SDK v4.2.1, `APIError.Data()` exposes structured error details.
For a failed bulk request, `APIError.BulkReport()` decodes the available
counts, errors and warnings. It returns `(nil, nil)` when the server omitted
the error data. The total includes any operations skipped after the failure.

Poweradmin rolls back a local SQL transaction, including companion PTRs.
With the PowerDNS API backend, earlier operations and their PTRs can persist.
Check both zones before resubmitting a failed batch. To inspect the failure,
replace the error check in the bulk example with the following code.

```go
if apiErr, ok := errors.AsType[*poweradmin.APIError](err); ok {
    details, decodeErr := apiErr.BulkReport()
    if decodeErr != nil {
        log.Printf("Cannot decode bulk diagnostics: %v", decodeErr)
    } else if details != nil {
        log.Printf("Bulk operations: %d total, %d failed, %d warnings",
            details.TotalOperations, details.Failed, len(details.Warnings))
    }
}
if err != nil {
    log.Fatal(err)
}
```

`Data()` returns nil for absent or null data. Use keyed `APIError` literals
when constructing errors in tests.

## Retries

`WithRetry(n)` enables automatic replays on transient failures with
exponential backoff and jitter. `n` is the total number of attempts including
the first one; values below 2 disable retrying.

The SDK disables retries and redirects for DNSSEC key imports, bulk and
RRSet dry runs, conditional writes, change request mutations, API key management, NOTIFY and
Retrieve. This also applies to HTTP 429.
Other requests retry HTTP 429. Network errors and 5xx responses are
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

Debug output includes request paths, status codes, durations and retry attempts.
Query parameters can contain names and email addresses.

## Development

Pre-commit hooks (formatting, `go mod tidy`, `go generate`, `golangci-lint`)
are configured in [`.pre-commit-config.yaml`](.pre-commit-config.yaml):

```sh
pip install pre-commit
pre-commit install
```

Run the test suite:

```sh
go vet ./...
go test -race -cover ./poweradmin/...
```

Regenerate client interfaces and schema conversions after changing a resource.

```sh
go generate ./...
```

See [Contributing](CONTRIBUTING.md#release-workflow) for the release process.

## License

[Apache-2.0](LICENSE.md) © Contentways

See [third-party notices](THIRD_PARTY_NOTICES.md) for prior contributions.
