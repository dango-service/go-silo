# go-silo

Go SDK for the native Silo `/api/v2` read API. It has no dependency on Dango,
its database, provider registry, trackers, or synchronization policies.

```go
client, err := silo.NewClient("http://silo.local:8090", apiKey,
    silo.WithProfile(profileID), silo.WithHTTPClient(httpClient))
if err != nil { return err }
libraries, err := client.Libraries(ctx)
page, err := client.CompletedProgress(ctx, libraryID, cursor, 50)
item, err := client.Item(ctx, page.Items[0].ItemID)
```

Use a durable Silo API key (`sa_...`). Keys scoped to a profile are preferred;
an account key still needs an explicit profile for progress and catalog reads.
Profile selection remains the consuming application's responsibility. This SDK
does not store passwords, acquire sessions or silently select the first profile.

## Stable boundary

Exported Go models and methods are the consumer contract. JSON field names,
HTTP endpoints, native cursors, headers and response envelopes belong here. A
compatible upstream API change should be normalized here without changing the
consumer's source code. Breaking SDK changes require a major version. A change
in Silo's meaning, permissions or available features can still require changes
in the consumer; a wrapper cannot guarantee that every future API is equivalent.

Implemented reads: profiles, accessible libraries, completed progress, item
metadata, collections, seasons and episodes. Every operation accepts context
cancellation. Response bodies are bounded. Missing collection envelopes and
incomplete bounded lists are errors, never successful empty results. Redirects
are not followed with API credentials. There are no implicit retries or writes.

The progress API exposes the current completed state, not a complete list of
every historical viewing. `UpdatedAt` is the source progress update timestamp;
the SDK does not invent a watch date or infer rewatch counts.

## Development and integration

`go test ./...` and `go vet ./...` need only the standard library. Tests use
local HTTP fixtures and never require a production API key.

The initial SDK is local and unpublished. Dango includes an explicit vendored
snapshot so Docker and `go build -mod=vendor` work without a sibling checkout or
a local `replace`. Development against this checkout can use a temporary
modfile with `replace github.com/dango-service/go-silo => ../go-silo`; do not
commit a developer-specific path. After a release, update the dependency and
vendored snapshot together. Updating an SDK dependency is still a Dango release,
even when no Dango business logic changes.

Source contract: [Silo OpenAPI v2](https://github.com/Silo-Server/silo-server/blob/main/contracts/api/v2/openapi.json)
and [native API lifecycle](https://github.com/Silo-Server/silo-server/blob/main/docs/architecture/api-contract.md).
