# kuvryn-orbit-go

The Go client for the [Kuvryn Orbit](https://orbit.azrty.com) REST API.

It depends on the Go standard library only.

This module is generated and published by Orbit's CI from the server
repository: the operation table and the types come from the Orbit OpenAPI
contract (`api/openapi/orbit.yaml`), and the transport, retry, problem
decoding, cursor iteration and version handshake are hand-written beside them.
Do not send pull requests here; they are overwritten by the next publish.
Report issues and propose changes in the Orbit project.

## Install

```sh
go get github.com/azrtydxb/kuvryn-orbit-go@v0.2.0
```

The package is `orbitclient`:

```go
import "github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
```

Requires Go 1.27 or later.

## Use

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

func main() {
	// The second argument is the organization ID that fills {orgID} in paths.
	c, err := orbitclient.New("https://orbit.example.com", "ORG_ID", orbitclient.WithToken("orb_pat_..."))
	if err != nil {
		log.Fatal(err)
	}
	// Check that this client and the server can talk to each other.
	compat, err := c.CheckCompatibility(context.Background(), "dev")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("client for API", orbitclient.SpecVersion, compat)
}
```

Every operation of the contract is a method taking a context; see the package
documentation for the request and response types, the bounded retry
(`Idempotency-Key`, `Retry-After`) and the cursor iterators.

## Versions

A tag `vX.Y.Z` is the client generated from API specification version `X.Y.Z`
(`orbitclient.SpecVersion`). A tag is created once, for the first publish of a
specification version, and never moves, so `go get ...@vX.Y.Z` is immutable.
Changes to the hand-written code made without a change of the contract land on
the `main` branch and ship under the next specification version.

## Licence

Apache-2.0, see `LICENSE` and `NOTICE`.
