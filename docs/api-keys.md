# API keys and permissions

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## API key management

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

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

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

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

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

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

Use `Patch` to change only selected fields. It reads the current template
once, merges the supplied values and verifies the stored result. An omitted
permission list preserves existing grants. Use `[]int{}` to remove them all.

```go
updated, _, err := templates.Patch(ctx, tpl.ID, poweradmin.APIKeyTemplatePatch{
    Descr: new("Read DNS records"),
    Expected: tpl,
})
if err != nil {
    return err
}
fmt.Println(updated.ID)
```

Pass a complete previous template as `Expected` to detect changes before
the write. A mismatch returns `ErrAPIKeyTemplateConflict` without submitting
a PUT. The server cannot guard the interval between reading and writing
a template. The existing `Update` method still accepts full options.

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
