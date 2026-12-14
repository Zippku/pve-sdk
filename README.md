# Proxmox VE SDK for Go

Manage Proxmox Virtual Environment clusters from Go. The SDK covers all 716
operations on 481 paths in the [PVE 9.3.1 API viewer](https://pve.proxmox.com/pve-docs/api-viewer/),
plus the API root. It includes QEMU, LXC, storage, backups, networking, SDN,
firewalls, access control, replication, HA, Ceph and plugins.

[API index](API.md) · [Go reference](https://pkg.go.dev/github.com/Zippku/pve-sdk) · [Administration guide](https://pve.proxmox.com/pve-docs/pve-admin-guide.html)

## List nodes

Use Go 1.27 or newer. If your distribution pins `GOTOOLCHAIN=local`, install
Go 1.27.5 or set `GOTOOLCHAIN=auto`. Install the module in your application:

```sh
go get github.com/Zippku/pve-sdk@latest
```

Set `PVE_URL` to `https://pve.example.com:8006`, `PVE_TOKEN_ID` to a full ID
such as `inventory@pve!reader`, and `PVE_TOKEN_SECRET` to its secret. Use a
separate token with only the privileges the application needs.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

func main() {
	c, err := pve.New(os.Getenv("PVE_URL"), pve.Config{
		TokenID:     os.Getenv("PVE_TOKEN_ID"),
		TokenSecret: os.Getenv("PVE_TOKEN_SECRET"),
	})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	nodes, err := c.Nodes(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, node := range nodes {
		fmt.Println(node.Node, node.Status)
	}
}
```

`New` accepts a reverse proxy prefix with or without `/api2/json`. It requires
HTTPS, verifies certificates by default and never follows redirects. For a
private CA, pass `Config.HTTPClient` with your trusted CA in the transport's
`TLSClientConfig.RootCAs`. The SDK uses that client's transport and timeout,
not its cookie jar. Set a context deadline for each operation.

## Provision a guest

Handles such as `c.Node("pve1").VM(101)` are local and safe to share. Use the
[API index](API.md) to find the Go method for a route. In the examples below,
`c` is a client and `ctx` is the caller's context.

```go
func clone(ctx context.Context, c *pve.Client, id int) error {
	template := c.Node("pve1").VM(9000)
	upid, err := template.Clone(ctx, pve.VMCloneParams{
		NewID: id,
		Full:  new(true),
		Name:  new("web-01"),
	})
	if err != nil {
		return err
	}
	_, err = c.Wait(ctx, upid)
	return err
}
```

`c.Cluster().NextID(ctx, nil)` suggests a free ID; it does **not** reserve it.
Coordinate allocations across provisioning workers. Persist each UPID before
waiting. A canceled HTTP request does not prove a write failed. The SDK does
not automatically retry failed operations.

- `Wait` polls the node named in the UPID. `Task.Wait` accepts a custom
  interval. `OK` and `WARNINGS: N` are successful; inspect `ExitStatus` for
  warnings. Other terminal failures return a `*pve.TaskError` and final status.
  As of v0.3.0, every status response must include the requested `upid`.
  `TaskError.Error()` omits the worker ID and server output. Inspect `UPID`
  and `ExitStatus` on the typed error in trusted diagnostics.
  `VM.UpdateConfigAsync` and `NodeStorage.DeleteVolume` can finish during
  their requested delay. An empty UPID with no error means there is no worker
  left to wait for in that case.
- Canceling the wait leaves the worker running. Use `node.Task(upid).Stop(ctx)`
  only when you intend to stop the server task. Use `Log` for paged lines or
  `DownloadLog` for the complete stream.
- Pass `nil` for an optional parameter struct. Inside it, `nil` omits an
  optional scalar; `new(false)`, `new(0)` and `new("")` send explicit values.
  Slices encode repeated keys. Typed writes use JSON when form encoding would
  lose an empty string, an empty list or a single `"0"` list item. A nil slice
  omits the field. Indexed options like `net0` and `scsi1` use
  `map[int]string`. Supply PVE property strings without form escaping.
- Pass plain multiline public keys to `SSHKeys` (QEMU) or `SSHPublicKeys`
  (LXC). As of v0.2.0, the typed VM methods handle the extra URL encoding
  required by cloud-init. Remove any manual escaping used with v0.1.0.
- Pass unescaped IDs to resource methods. Use `Pools().List` with `PoolID`
  for nested pools, not the deprecated single-segment pool route.

**Bulk operations:** a nil `VMs` slice omits the filter, so PVE can act on
all eligible guests. A non-nil empty slice sends `[]` and selects none on
PVE 9.3.1. Check the selection before submitting a bulk operation.

Use the configuration digest to avoid overwriting a concurrent update:

```go
func resizeCPU(ctx context.Context, vm pve.VM, cores int) error {
	cfg, err := vm.Config(ctx, nil)
	if err != nil {
		return err
	}
	return vm.UpdateConfig(ctx, &pve.VMUpdateConfigParams{
		Cores:  &cores,
		Digest: &cfg.Digest,
	})
}
```

## Authenticate with a ticket

For interactive use, start with `pve.New(endpoint, pve.Config{})`. `Login`
returns a separate client and does not retain the password. The following
example handles the signed challenge used by TOTP-enabled accounts:

```go
func login(ctx context.Context, c *pve.Client, user, password string, code func() string) (*pve.Client, error) {
	session, err := c.Login(ctx, pve.AccessCreateTicketParams{
		Username: user, Password: password,
	})
	var challenge *pve.TFAChallenge
	if !errors.As(err, &challenge) {
		return session, err
	}
	return c.Login(ctx, pve.AccessCreateTicketParams{
		Username:     challenge.Username,
		TFAChallenge: &challenge.Ticket,
		Password:     "totp:" + code(),
	})
}
```

Tickets last two hours. Call `session.Renew(ctx)` **before** expiry and use
the returned client for new requests. For an existing ticket, pass `Ticket`
and `CSRFPreventionToken` in `Config`; writes require both. API tokens do not
use CSRF. Treat challenge tickets, proxy tickets and token results as secrets.
See [PVE authentication](https://pve.proxmox.com/wiki/Proxmox_VE_API#Authentication)
and [user management](https://pve.proxmox.com/pve-docs/chapter-pveum.html).

## Transfer files and connect to consoles

`node.Storage("local").Upload(ctx, params, src)` streams exactly `params.Size`
bytes from an `io.Reader`. Set `Content` to `iso`, `vztmpl` or `import`, and
use a plain `Filename`. Supply both `ChecksumAlgorithm` and `Checksum` or
neither. The caller owns the reader. A short source aborts the upload before
the final multipart boundary. The result is a UPID, not a volume ID.

`FileRestoreDownload` accepts the base64 path from the file-restore listing.
It, `Task.DownloadLog` and `Node.Journal` return streams. Close them after
reading; the journal is the server's JSON stream, not decoded log lines.

For a VM console, request `VNCProxy` with `WebSocket: new(true)` and pass the
returned `Port` and `Ticket` as `Port` and `VNCTicket` to `VNCWebSocket`.
Use a user session with console privileges. The SDK opens a binary WebSocket;
the caller implements the console protocol and closes the connection.
Migration WebSockets are for PVE's internal migration protocol.

## Handle errors and additional fields

Use `errors.As` with `*pve.APIError` to inspect `StatusCode`, `Message` and
per-field `Errors`. Server messages may contain sensitive inputs. Network
and context errors support `errors.Is`.

Guest-agent commands can fail inside a successful HTTP response. The typed
`GuestAgent` methods return `*pve.GuestAgentError` for `result.error`, with
the original object still available. Inspect `Class` and `Description` only
in trusted diagnostics. `Client.Do` leaves the raw payload unchanged.

The SDK decodes the `data` envelope. Unspecified objects use `pve.Object`;
additional properties are retained in `Extra` as raw JSON. In v0.2.0, keyed
objects with a declared schema use typed maps instead of `pve.Object`. This
affects user tokens, Ceph metadata, SAN status and migration constraints. For
example, read `result.NotAllowedNodes["pve2"].UnavailableStorages` from a VM's
`MigrationPreconditions` result. HA status `Type` is now a string.

`Node.VZDumpDefaults` accepts both the documented property strings and the
objects returned by PVE 9.3.1 for `performance` and `fleecing`. It returns
property strings in both cases. `ExcludePath` is always a slice.

PVE validates formats, ranges and combinations that depend on a storage or
network plugin.
For new endpoints or envelope metadata, use `Do` with an escaped API-relative
path, `url.Values` and a destination pointer. `Do` sends the supplied values
as query or form fields without applying schema-specific encoding:

```go
func page(ctx context.Context, c *pve.Client) ([]pve.NodeTasksItem, *int64, error) {
	var tasks []pve.NodeTasksItem
	meta, err := c.Do(ctx, http.MethodGet, "/nodes/pve1/tasks", url.Values{
		"start": {"0"}, "limit": {"50"},
	}, &tasks)
	return tasks, meta.Total, err
}
```

## Verify and update

Default tests use local TLS and WebSocket servers, not a live cluster. The
contract test invokes every documented operation with the checked-in schema.
It checks HTTP methods, paths, parameters and representative response shapes.
It cannot verify cluster ACLs, storage backends or a real guest lifecycle.

For live tests, use the [disposable KVM lab](lab/README.md). The lab installs
PVE from a verified ISO. It does not accept an existing cluster or credentials.
`bash lab/run.sh full` requires a live result for every documented operation.
It distinguishes successful operations from explicitly checked failures.

```sh
go run ./internal/generate -check
go vet ./...
go test -race ./...
```

`go generate .` rebuilds the bindings and index offline. To compare the
snapshot to the live [documentation](https://pve.proxmox.com/pve-docs/), run:

```sh
go run ./internal/generate -update 9.3.1 -check
```

To adopt a new version, substitute its documentation version, omit `-check`,
review the generated changes and run the tests. The generator extracts only
API facts from the viewer's JSON declaration; it never executes the script.
The snapshot records the SHA-256 of the original JSON array. PVE aims for
[compatibility within a major version](https://pve.proxmox.com/wiki/Proxmox_VE_API#API_Stability_&_Breakage);
check server support before calling newer operations on older nodes.

Pushing a stable `v0.x.y` or `v1.x.y` tag runs CI and publishes a GitHub
release with the API index, schema and checksums. The Go module uses the tag
directly; no binary installation is needed.

## License

Author: Zippku Network, LLC. Licensed under [GPL-3.0](LICENSE).

This is an independent SDK. The API specification comes from
[Proxmox Server Solutions GmbH](https://github.com/proxmox/pve-docs/tree/fa1c0a5d36baf346bd31963624de63c737581e0a/api-viewer).
