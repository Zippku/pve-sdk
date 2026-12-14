# Disposable Proxmox VE integration lab

Run `bash lab/run.sh single` from the repository root. The default profile,
`bash lab/run.sh ceph`, installs three independent PVE nodes and uses a
separate disposable OSD disk on each. No existing PVE cluster is used.

## Requirements

Use a dedicated Linux x86-64 host with [nested KVM](https://pve.proxmox.com/wiki/Nested_Virtualization),
read/write access to `/dev/kvm`, Docker Compose v2 or Podman Compose, Go 1.27,
Bash, OpenSSL, curl and GNU coreutils. The image build needs access to Debian,
Proxmox and Docker Hub. The `full` build also downloads pinned Dex and
Smallstep CA releases from GitHub. Budget at least 20 GiB of free scratch
space per node plus the build cache. For `full`, allow 20 GiB of free RAM
and at least 80 GiB of free scratch space. The VMs use sparse disks.

```sh
export GOTOOLCHAIN=auto
export PVE_LAB_REPORT="$(mktemp -d)/coverage.json"
bash lab/run.sh full
```

The report destination must not exist. Without `PVE_LAB_REPORT` the launcher
prints a unique destination under `/var/tmp`. To reuse a downloaded
[PVE 9.3-1 ISO](https://www.proxmox.com/en/downloads/proxmox-virtual-environment/iso),
set `PVE_LAB_ISO` to its absolute path. Both host and runner check SHA-256.
For an offline run, prebuild `localhost/pve-sdk-lab:full` with the `full`
target. For `ceph` use `:ceph`, and for `single` or `cluster` use `:runtime`,
with a build target matching the tag. Set
`PVE_LAB_IMAGE_ID` to the trusted local `sha256:` image ID. The launcher
checks the local image before skipping the build. The Go toolchain and
module cache must already be populated. Do not mount physical disks, a
Docker socket or your home directory.

## Profiles

| Profile | Scenarios |
| --- | --- |
| `single` | Login and renewal, audit token ACLs, roles, groups, pools, disabled notifications, inventory, uploads, logs, QEMU and LXC, cloud-init, agent, VNC, snapshots, clone, backup, restore, firewall, VLAN and SDN |
| `cluster` | Single-node cases plus quorum, offline VM and container migration, HA-managed start and stop |
| `ceph` | Cluster cases plus monitors, OSDs, a replicated pool and an object write/read comparison |
| `full` | Ceph plus an independent migration target and a required live result for every API operation |

The `full` profile installs a real Proxmox Backup Server, LDAP, Dex, PowerDNS,
an ACME CA, a TLS registry, Samba, NFS, iSCSI and NVMe/TCP inside the lab.
It exercises single-file restore, signed template downloads, ACME rotation,
ZFS replication, EVPN, guest checkpointing and cross-cluster transfers.
It uses the independent node to test legacy HA group configuration and the
old storage graph path with a copy of that node's own live RRD. A new PVE
9 installation normally uses HA rules and a different RRD directory.

The lab shuts down a disposable node and asks a peer to send a Wake-on-LAN
packet. Packet submission does not establish that physical firmware would
wake a server. Disk operations target only generated virtual disks; no host
block devices are used. Do not run these scenarios against production.

The container runs without external networking or host port mappings. QEMU
connects the nodes to an internal Ethernet hub. Only `/dev/kvm` is passed
through. The [automatic installer](https://pve.proxmox.com/wiki/Automated_Installation)
receives a per-run public key and salted password hashes. A serial channel
pins each SSH host key. The runner obtains the API CA over that verified
connection. After a join, the lab restarts the new member's API daemons to
retire workers using pre-join keys, then verifies the new certificate before
issuing a new ticket. All administrative changes
target newly installed nodes. Ceph packages come from a local image built
from signed repositories. SSH bootstrapping does not count as API coverage.

The launcher removes the Compose project and its scratch volume on exit or
interruption. The reusable image contains only public packages and fixtures.
If the host loses power or gets killed, remove the abandoned project and its
volume before reuse. Use encrypted scratch storage on shared hardware.

## Interpret the report

Each method and path from the SDK snapshot has one state:

- `scenario-passed`: a typed SDK request succeeded in a passing scenario.
  This includes WebSocket upgrades, not every parameter combination.
- `read-passed`: a fixed, read-only SDK call decoded into its generated type
  in a passing scenario. This does not verify every field's meaning.
- `expected-rejection`: the real server or guest returned a specific, checked
  error. This is **not** a successful operation.
- `attempted`: requested without verified success or part of a failed scenario.
- `not-exercised`: no live request was observed.

`full` fails if a single method and path remains `attempted` or
`not-exercised`. Its negative cases use no paid subscription key, check the
DBus VM-state endpoint's local-process check, and exercise the diskless
guest's suspend modes. For RAM suspend, the guest can sleep while the API
times out. The lab wakes it with a virtual key and requires the kernel's
suspend counter to increase. A timeout still does not count as API success.
Disk and hybrid errors may arrive inside HTTP 200 responses. The lab checks
their guest error class and description rather than accepting the HTTP code.

The report contains route templates, not concrete URLs or response data. A
failed scenario fails the command even when a partial report is available.
Contract coverage and live coverage are separate. The tests do not simulate
physical node failure or validate fencing on real hardware.

## Run in GitHub Actions

Use the manual **PVE integration lab** workflow on `main`. Restrict the
`pve-lab` environment to `main` and use a single-job, isolated runner labeled
`pve-lab-ephemeral`. Restrict the `pve-lab` runner group to this workflow on
`main`. Do not attach a persistent runner to a public repository. If workflow
restrictions are unavailable, run locally. No PVE credentials are needed.
The workflow uploads only the validated JSON report, never the workspace,
guest disks, installer answers, serial output or request logs.

## Review a local run

Count outcomes by evidence level and inspect the remaining coverage gaps:

```sh
jq '.operations | group_by(.state) | map({state: .[0].state, count: length})' \
  "${PVE_LAB_REPORT}"
jq -r '.operations[] | select(.state | endswith("-passed") | not) |
  .method + " " + .path + " " + .state' \
  "${PVE_LAB_REPORT}"
```
