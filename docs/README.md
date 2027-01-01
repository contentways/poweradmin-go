# poweradmin-go documentation

[Install the SDK](../README.md#installation) · [Run the quickstart](../README.md#quickstart) · [Upgrade an application](upgrading/README.md)

**v5.0.0** marks the baseline. **v5.1.0** marks additions covered by the
[minor upgrade guide](upgrading/v5.0-to-v5.1.md). Check the
[server matrix](compatibility.md#feature-availability) before enabling a
feature. Some methods target [pending server changes](compatibility.md#pending-server-features).

Examples build on the quickstart's `client` and `ctx`. Supply IDs from your
own instance and run mutation examples in a test zone. Confirm
[dry-run support](compatibility.md#before-a-dry-run) before sending previews.

## Connect and inspect

- [Authentication](client.md#authentication), [client options](client.md#client-options) and [retries](client.md#retries)
- [Debug logging](client.md#debug-logging) and [Prometheus metrics](client.md#prometheus-metrics)
- [Resource endpoints](api.md#resources), [capabilities](api.md#discovering-api-capabilities) and [server status](api.md#server-status)
- [Filtering, sorting and pagination](lists.md)

## Manage DNS

- [Create zones](zones.md#zone-creation-results), [trigger NOTIFY or Retrieve](zones.md#zone-transfers) and [update dynamic DNS](zones.md#dynamic-dns)
- [Look up records](records.md#looking-up-records) and [manage comments](records.md#record-comments)
- [Protect writes with If-Match](records.md#conditional-record-and-rrset-writes) and [preview RRSet replacements](records.md#previewing-an-rrset-replacement)
- [Preview bulk operations](bulk.md#preview-bulk-record-changes), [create PTRs](bulk.md#bulk-warnings-and-companion-ptr-records), [send zero values](bulk.md#explicit-zero-values-in-bulk-updates) and [inspect failures](bulk.md#structured-error-responses)
- [Sign zones](dnssec.md#dnssec) and [import DNSSEC keys](dnssec.md#importing-a-dnssec-key)

## Control access and review changes

- [Manage API keys](api-keys.md#api-key-management), [check scopes](api-keys.md#api-key-scopes) and [assign permission templates](api-keys.md#dedicated-api-key-permission-templates)
- [Review change requests](changes.md#change-requests) and [read the audit log](changes.md#audit-log)

For full method signatures, see the [published Go reference](https://pkg.go.dev/github.com/contentways/poweradmin-go/v5/poweradmin).
