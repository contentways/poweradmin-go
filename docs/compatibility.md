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

The SDK column compares [v5.0.0](https://github.com/contentways/poweradmin-go/releases/tag/v5.0.0)
with `main`. **v5.0.0** means the release includes the feature, even if an
earlier major version introduced it. **Unreleased** requires a
[local checkout](../CONTRIBUTING.md#testing-unreleased-changes).
The server column describes an independent requirement. A linked Poweradmin
PR identifies the required implementation. Check the deployed server before
using it, particularly when running a backport.

| Feature | SDK | Poweradmin requirement |
| --- | --- | --- |
| [Zones, records, RRSets, users, groups and templates](api.md#resources) | v5.0.0 | 4.3.0+ |
| [Bulk updates and explicit zero values](bulk.md#explicit-zero-values-in-bulk-updates) | v5.0.0 | 4.3.0+ for basic bulk operations |
| [DNSSEC signing and key management](dnssec.md#dnssec) | v5.0.0 | 4.5+ |
| [Server status](api.md#server-status) and [dynamic DNS](zones.md#dynamic-dns) | v5.0.0 | 4.5+ |
| [Single-record PTRs, change reasons and group options](api.md#poweradmin-45-additions) | v5.0.0 | 4.5+ |
| [Prometheus metrics](client.md#prometheus-metrics) | Unreleased | Client-side instrumentation |
| [Filtering, sorting and pagination options](lists.md) | Unreleased | Endpoint-specific filters and sort fields |
| [Zone creation results](zones.md#zone-creation-results) | Unreleased | Optional signing and [shadowed record details](https://github.com/poweradmin/poweradmin/pull/1730) |
| [Record comments](records.md#record-comments) | Unreleased | Stored record comments in API v2 |
| [DNSSEC key import](dnssec.md#importing-a-dnssec-key) | Unreleased | [Key import endpoint](https://github.com/poweradmin/poweradmin/pull/1603) |
| [Bulk warnings and PTR creation](bulk.md#bulk-warnings-and-companion-ptr-records) | Unreleased | Bulk `create_ptr` and warning support |
| [Bulk previews](bulk.md#preview-bulk-record-changes) | Unreleased | Bulk `dry_run` support |
| [RRSet previews](records.md#previewing-an-rrset-replacement) | Unreleased | [#2075](https://github.com/poweradmin/poweradmin/pull/2075) |
| [Conditional writes](records.md#conditional-record-and-rrset-writes) | Unreleased | [#2076](https://github.com/poweradmin/poweradmin/pull/2076) |
| [Capabilities](api.md#discovering-api-capabilities) | Unreleased | [#2088](https://github.com/poweradmin/poweradmin/pull/2088) |
| [Change requests](changes.md#change-requests) | Unreleased | Approval endpoints and `approval.enabled` |
| [Audit log](changes.md#audit-log) | Unreleased | [#2093](https://github.com/poweradmin/poweradmin/pull/2093) and administrator access |
| [NOTIFY and Retrieve](zones.md#zone-transfers) | Unreleased | [#2094](https://github.com/poweradmin/poweradmin/pull/2094) and PowerDNS API access |
| [API key lifecycle](api-keys.md#api-key-management) | Unreleased | [#2091](https://github.com/poweradmin/poweradmin/pull/2091) and HTTPS |
| [API key templates](api-keys.md#dedicated-api-key-permission-templates) | Unreleased | [#2090](https://github.com/poweradmin/poweradmin/pull/2090) and HTTPS |
| [Local scope checks](api-keys.md#api-key-scopes) | Unreleased | Supply [record](https://github.com/poweradmin/poweradmin/pull/2077) and [zone settings](https://github.com/poweradmin/poweradmin/pull/2089) rules separately |

## Before a dry run

Confirm that **every replica** implements the specific preview endpoint.
Poweradmin 4.3.0, 4.4.3 and 4.5.1 can ignore the bulk preview flag and
apply the batch. RRSet replacement has its own support check. A successful
probe can reach a different replica from the subsequent request.

Read the [bulk](bulk.md#preview-bulk-record-changes) or
[RRSet](records.md#previewing-an-rrset-replacement) error handling notes
before retrying an unconfirmed preview. Basic RRSet support alone does
not establish preview support.
