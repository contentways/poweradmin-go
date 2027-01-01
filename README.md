# poweradmin-go

A Go client for the [Poweradmin](https://www.poweradmin.org/) DNS management
API v2. Manage zones, records, DNSSEC keys, users and groups from Go.

[Quickstart](#quickstart) · [Guides](#guides) · [Upgrading](#upgrading) ·
[Go reference](https://pkg.go.dev/github.com/contentways/poweradmin-go/v5/poweradmin) ·
[Releases](https://github.com/contentways/poweradmin-go/releases) ·
[Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md)

## Installation

Use Go 1.26.3 or later with Poweradmin 4.3.0 or later.
In your Go module, install the latest published v5 release.

```sh
go get github.com/contentways/poweradmin-go/v5/poweradmin@latest
```

Starting a new project? Run `go mod init example.com/dns-client` first.
If [v5.1.0](https://github.com/contentways/poweradmin-go/pull/43) is not
tagged yet, `@latest` will install an earlier release. To try the new
features before publication, [use a local checkout](CONTRIBUTING.md#testing-unreleased-changes).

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

You can also run the [example CLI](examples/main.go) from the repository
root with the same environment variables.

```sh
go run ./examples list-zones
go run ./examples list-records example.com
```

## Guides

Start with the [documentation index](docs/README.md) or go straight to
[client configuration](docs/client.md), [record lookups](docs/records.md#looking-up-records)
or [DNSSEC](docs/dnssec.md).

## Version compatibility

The quickstart works with v5.0.0 and v5.1.0. You can enable
[Prometheus metrics](docs/client.md#prometheus-metrics) with v5.1.0
without upgrading Poweradmin. For server features, check the
[compatibility matrix](docs/compatibility.md#feature-availability)
and [pending API changes](docs/compatibility.md#pending-server-features).

Older servers can apply writes even when `dry_run` is set. Verify
[preview support](docs/compatibility.md#before-a-dry-run) on every replica.

## Upgrading

- [v5.0.0 to v5.1.0](docs/upgrading/v5.0-to-v5.1.md) keeps the same import path.
- For [v3 to v4](docs/upgrading/v3-to-v4.md) or [v4 to v5](docs/upgrading/v4-to-v5.md),
  follow the [upgrade checklist](docs/upgrading/README.md).

## License

[Apache-2.0](LICENSE.md) © Contentways

See [third-party notices](THIRD_PARTY_NOTICES.md) for prior contributions.
