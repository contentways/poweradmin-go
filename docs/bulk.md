# Bulk record changes

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## Bulk warnings and companion PTR records

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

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

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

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

**SDK v5.0.0** · Poweradmin 4.3.0+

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

## Structured error responses

**SDK v5.0.0** for `Data()` · **Unreleased** for `BulkReport()`

Since SDK v4.2.1, `APIError.Data()` exposes structured error details.
The helper `APIError.BulkReport()` decodes the available
counts, errors and warnings. It returns `(nil, nil)` when the server omitted
the error data. The total includes any operations skipped after the failure.

Poweradmin rolls back a local SQL transaction, including companion PTRs.
With the PowerDNS API backend, earlier operations and their PTRs can persist.
Check both zones before resubmitting a failed batch. To inspect the failure,
replace the error check in the [bulk write example](#bulk-warnings-and-companion-ptr-records) with the following code.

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
