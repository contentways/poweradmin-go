# SDK and Poweradmin compatibility

[Documentation](README.md) · [Upgrade paths](upgrading/README.md) · [Changelog](../CHANGELOG.md)

## Module versions

| SDK | Import path | Poweradmin | Go |
| --- | --- | --- | --- |
| v5 | `github.com/contentways/poweradmin-go/v5/poweradmin` | 4.3.0+ | 1.26.3+ |
| v4 | `github.com/contentways/poweradmin-go/v4/poweradmin` | 4.3.0+ | 1.26.3+ |
| v3 | `github.com/contentways/poweradmin-go/v3/poweradmin` | 4.3.0+ | 1.26.3+ |

Poweradmin 4.3.0 introduced named response fields such as `data.zones`,
`data.records` and `data.rrset`. Individual features can require newer servers.

## Feature availability

The SDK column identifies the baseline (v5.0.0) or the target release for
an addition ([v5.1.0](upgrading/v5.0-to-v5.1.md)). Check the deployed
Poweradmin version separately. The columns refer to upstream
[4.3.0](https://github.com/poweradmin/poweradmin/tree/v4.3.0),
[4.4.3](https://github.com/poweradmin/poweradmin/tree/v4.4.3),
[4.5.1](https://github.com/poweradmin/poweradmin/tree/v4.5.1) and
[master at 548fd34](https://github.com/poweradmin/poweradmin/tree/548fd34fe661315ac1c26aec7ca886bd8d4fb406).
Backports and later builds may differ. **Yes** means server support exists.
Permissions, enabled backends and local configuration still apply.

| Feature | SDK | 4.3.0 | 4.4.3 | 4.5.1 | master |
| --- | --- | --- | --- | --- | --- |
| [Zones, records, RRSets, users, groups and templates](api.md#resources) | v5.0.0 | Yes | Yes | Yes | Yes |
| [Basic bulk operations](bulk.md#explicit-zero-values-in-bulk-updates) and [single-record PTR creation](api.md#single-record-ptr-creation) | v5.0.0 | Yes | Yes | Yes | Yes |
| [PTR updates, bulk change reasons and group options](api.md#poweradmin-45-additions) | v5.0.0 | No | No | Yes | Yes |
| [DNSSEC signing and key management](dnssec.md#dnssec) | v5.0.0 | No | No | Yes | Yes |
| [Server status](api.md#server-status) and [dynamic DNS](zones.md#dynamic-dns) | v5.0.0 | No | No | Yes | Yes |
| [Prometheus metrics](client.md#prometheus-metrics) and [local scope checks](api-keys.md#api-key-scopes) | v5.1.0 | Local | Local | Local | Local |
| [Checked RRSet responses](records.md#checked-rrset-operations) | v5.1.0 | Yes | Yes | Yes | Yes |
| [Filtering, sorting and pagination](lists.md) | v5.1.0 | Partial | Partial | Partial | Yes |
| [Zone.CreateWithResult](zones.md#zone-creation-results) | v5.1.0 | ID only | ID only | ID only | ID + optional details |
| [Stored record comments](records.md#record-comments), including bulk | v5.1.0 | No | No | No | Yes |
| [DNSSEC key import](dnssec.md#importing-a-dnssec-key) | v5.1.0 | No | No | No | Yes |
| [Bulk warnings and PTR creation](bulk.md#bulk-warnings-and-companion-ptr-records) | v5.1.0 | No | No | No | Yes |
| [Bulk previews](bulk.md#preview-bulk-record-changes) | v5.1.0 | No | No | No | Yes |
| [Change requests](changes.md#change-requests) | v5.1.0 | No | No | No | Yes, with `approval.enabled` |

- **Local** means the SDK can perform the operation without an additional endpoint.
  Supply scope rules yourself. Only the server can enforce permissions.
- **Partial** includes pagination for zones and users. Older servers can ignore
  `q`, `sort` or resource filters. Check returned items before acting on them.
- Zone creation can return an ID without a DNSSEC outcome or
  [shadowed records](https://github.com/poweradmin/poweradmin/pull/1730).
  Missing fields give no assurance about signing or hidden records.
- [Key import](https://github.com/poweradmin/poweradmin/pull/1603) requires
  a separate endpoint even when key generation works. Use HTTPS for imports.
- A bulk change reason documents a request. A stored record comment belongs
  to a DNS record and requires separate support.

## Pending server features

SDK v5.1.0 provides the following methods and rules. None of the four upstream
snapshots above includes the corresponding server change. Check the linked PR
and verify the implementation on your deployment before using it.

| Feature | Required Poweradmin change | Deployment check |
| --- | --- | --- |
| [RRSet previews](records.md#previewing-an-rrset-replacement) | [#2075](https://github.com/poweradmin/poweradmin/pull/2075) | Separate from bulk previews |
| [If-Match writes](records.md#conditional-record-and-rrset-writes) | [#2076](https://github.com/poweradmin/poweradmin/pull/2076) | All replicas enforce the condition and proxies preserve headers |
| [Record and ACME restrictions](api-keys.md#api-key-scopes) | [#2077](https://github.com/poweradmin/poweradmin/pull/2077) | Supply rules separately for local checks |
| [Capability discovery](api.md#discovering-api-capabilities) | [#2088](https://github.com/poweradmin/poweradmin/pull/2088) | A missing endpoint or flag leaves support unconfirmed |
| [Zone settings restrictions](api-keys.md#api-key-scopes) | [#2089](https://github.com/poweradmin/poweradmin/pull/2089) | Supply settings restrictions separately |
| [API key permission templates](api-keys.md#dedicated-api-key-permission-templates) | [#2090](https://github.com/poweradmin/poweradmin/pull/2090) | HTTPS and dedicated `api_key` templates |
| [API key lifecycle](api-keys.md#api-key-management) | [#2091](https://github.com/poweradmin/poweradmin/pull/2091) | HTTPS and permission to manage keys |
| [Audit log](changes.md#audit-log) | [#2093](https://github.com/poweradmin/poweradmin/pull/2093) | Administrator access |
| [NOTIFY and Retrieve](zones.md#zone-transfers) | [#2094](https://github.com/poweradmin/poweradmin/pull/2094) | PowerDNS API access and an eligible zone type |

## Before a dry run

Confirm that **every replica** implements the specific preview endpoint.
Poweradmin 4.3.0, 4.4.3 and 4.5.1 can ignore the bulk preview flag and
apply the batch. RRSet replacement has its own support check. A successful
probe can reach a different replica from the subsequent request.

Read the [bulk](bulk.md#preview-bulk-record-changes) or
[RRSet](records.md#previewing-an-rrset-replacement) error handling notes
before retrying an unconfirmed preview. Basic RRSet support alone does
not establish preview support.
