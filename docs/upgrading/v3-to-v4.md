# Upgrade poweradmin-go from v3 to v4

[Upgrade paths](README.md) · [Compatibility](../compatibility.md) · [Changelog](../../CHANGELOG.md)

If you plan to move to v5, test your application on v4 before continuing.

## Update the module

Use Go 1.26.3 or later and run this command in your application module.

```sh
go get github.com/contentways/poweradmin-go/v4/poweradmin@v4.2.1
```

## Adapt your code

### Breaking changes

- Imports move from `.../poweradmin-go/v3/poweradmin` to
  `.../poweradmin-go/v4/poweradmin`.
- `UserUpdateOpts`, `GroupUpdateOpts` and `RecordUpdateOpts` use pointer
  fields. Only non-nil fields are sent. For example, use
  `RecordUpdateOpts{Content: new("192.0.2.10")}`.
- `UserClient.Delete(ctx, id, UserDeleteOpts)` returns the number of
  transferred zones. Set `TransferToUserID` when the user still owns zones.
- `ZoneCreateOpts.Template` (string) is now `TemplateID` (int, 0 = none).
- `ZoneUpdateOpts.Account` was removed because the API cannot change the account
  after creation.
- `Zone.SOASerial` and `Zone.DNSSECSigned` were removed because no Poweradmin
  release returns them. Use `ZoneClient.GetDNSSEC` (Poweradmin 4.5+) for the
  DNSSEC status.
- `Record.ZoneID` is an `int` instead of `int64`.

### Update only the intended fields

In v3, the content field takes a string.

```go
func recordUpdate() poweradmin.RecordUpdateOpts {
    return poweradmin.RecordUpdateOpts{Content: "192.0.2.10"}
}
```

In v4, a nil pointer omits a field. Supply a pointer to send an explicit
value, including a zero value where the endpoint allows it.

```go
func recordUpdate() poweradmin.RecordUpdateOpts {
    return poweradmin.RecordUpdateOpts{Content: new("192.0.2.10")}
}
```

### Check struct literals and test doubles

- Use keyed struct literals for options and bulk operations. For example,
  `BulkRecordOperation` gained `SetTTL`, `SetPriority` and `SetDisabled`.
- `UserCreateOpts` and `ZoneCreateOpts` now contain slices. They cannot be
  compared with `==` or used as map keys. Key caches by a stable identifier
  and compare slice fields explicitly in tests.
- Regenerate full-interface mocks for v4.2.1. Check `IGroupClient.DeleteWithOpts`,
  `IRecordClient.BulkWithOpts`, `IRecordClient.CreateWithResult`,
  `IUserClient.CreateWithResult` and the changed `IUserClient.Delete` signature.

### Behaviour changes

- Numeric record IDs returned by the API are decoded correctly.
- `APIError.Message` carries the API's message (e.g. `Zone already exists`)
  instead of the raw JSON response body.
- `ZoneUpdateOpts.Masters` now actually updates the masters. The new
  `ZoneUpdateOpts.Name` renames a zone.
- `User.Update`, `ZoneTemplate.Update` and `ZoneTemplate.UpdateRecord` return
  the persisted object. Because the API returns no data for these calls, each
  performs an additional GET.
- `ZoneCreateOpts` supports `EnableDNSSEC`, `OwnerUserID`, `GroupIDs` and
  `WithoutUserOwner`. `GroupUpdateOpts` supports `PermTemplID`.
- `Zone.GetByName` and `User.GetByName` use the server-side filters.
- With `WithRetry`, POST and PATCH are no longer replayed on 5xx or network
  errors (see [Retries](../client.md#retries)).

## Verify the upgrade

Check your application and tests for remaining `/v3/poweradmin` imports,
then tidy the module and run your test suite.

```sh
go mod tidy
go test ./...
```

Next, follow the [v4 to v5 upgrade](v4-to-v5.md).
