# Upgrade poweradmin-go from v4 to v5

[Upgrade paths](README.md) · [Compatibility](../compatibility.md) · [Changelog](../../CHANGELOG.md)

If you still use v3, complete the [v3 to v4 upgrade](v3-to-v4.md) first.

## Update the module

Use Go 1.26.3 or later and run this command in your application module.

```sh
go get github.com/contentways/poweradmin-go/v5/poweradmin@v5.0.0
```

## Adapt your code

Change imports to `github.com/contentways/poweradmin-go/v5/poweradmin`.
Resource fields on `Client` now hold concrete values. Calls like
`client.Zone.GetByID(ctx, id)` still work. If you assigned a fake directly
to `client.Zone`, inject it into the consuming service instead.

In v4 the resource field already implements the interface.

```go
type Service struct {
    Zones poweradmin.IZoneClient
}

func NewService(client *poweradmin.Client) Service {
    return Service{Zones: client.Zone}
}
```

In v5 pass the address of the resource field.

```go
type Service struct {
    Zones poweradmin.IZoneClient
}

func NewService(client *poweradmin.Client) Service {
    return Service{Zones: &client.Zone}
}
```

Tests can use `Service{Zones: fake}`. For smaller fakes, define a local
interface with just the methods you call. This example uses `context`
and `testing` in a `_test.go` file. The compile-time check verifies that
the SDK client satisfies the same interface as the fake.

```go
type zoneReader interface {
    GetByID(context.Context, int) (*poweradmin.Zone, *poweradmin.Response, error)
}

var _ zoneReader = (*poweradmin.ZoneClient)(nil)

type fakeZones struct{}

func (fakeZones) GetByID(_ context.Context, id int) (*poweradmin.Zone, *poweradmin.Response, error) {
    return &poweradmin.Zone{ID: id, Name: "example.org"}, nil, nil
}

func TestZoneLookup(t *testing.T) {
    var zones zoneReader = fakeZones{}
    zone, _, err := zones.GetByID(t.Context(), 42)
    if err != nil || zone == nil || zone.Name != "example.org" {
        t.Fatalf("unexpected lookup result %v, error %v", zone, err)
    }
}
```

Generated schema conversions
can copy maps, slices and pointers. Avoid relying on shared mutable data.

## Verify the upgrade

Check your application and tests for remaining `/v4/poweradmin` imports,
then tidy the module and run your test suite.

```sh
go mod tidy
go test ./...
```

See the [SDK guides](../README.md) for feature examples and server requirements.
