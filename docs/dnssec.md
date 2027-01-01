# DNSSEC signing and key management

[Documentation](README.md) · [Compatibility](compatibility.md) · [Quickstart](../README.md#quickstart)

## DNSSEC

**SDK v5.0.0** · Poweradmin 4.5+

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

**SDK Unreleased** · [Requirements](compatibility.md#feature-availability)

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

**Unreleased** methods disable retries, redirects and SDK debug logging during import.
It omits private material from formatted options and strips the request
body and headers from the returned request copy. Errors retain the HTTP
status with a fixed message instead of the server's error text and data.
