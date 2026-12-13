//go:build linux && amd64

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"

	pve "github.com/Zippku/pve-sdk"
)

const (
	bootISO  = "local:iso/agent.iso"
	ctImage  = "local:vztmpl/guest.tar.gz"
	snapshot = "baseline"
)

func (l *lab) node() pve.Node { return l.client.Node(l.nodes[0].name) }

func media(ctx context.Context, l *lab) error {
	store := l.node().Storage("local")
	for _, item := range []struct{ file, content, volume string }{
		{"agent.iso", "iso", bootISO}, {"guest.tar.gz", "vztmpl", ctImage},
	} {
		l.step = "upload " + item.content
		path := images + item.file
		sum, err := checksum(path)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil {
			return err
		}
		id, err := store.Upload(ctx, pve.UploadParams{Content: item.content, Filename: item.file, Size: stat.Size(), ChecksumAlgorithm: "sha256", Checksum: sum}, f)
		if err != nil {
			return err
		}
		status, err := l.client.Wait(ctx, id)
		if err != nil {
			return err
		}
		if status.UPID != id {
			return failure("worker identity mismatch")
		}
		l.step = "upload log"
		task := l.node().Task(id)
		lines, err := task.Log(ctx, nil)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return failure("empty upload log")
		}
		stream, err := task.DownloadLog(ctx)
		if err != nil {
			return err
		}
		log, err := io.ReadAll(io.LimitReader(stream, 1<<20))
		stream.Close()
		if err != nil {
			return err
		}
		if !bytes.Contains(log, []byte("TASK OK")) {
			return failure("incomplete task log")
		}
		l.step = "verify uploaded volume"
		items, err := store.Content(ctx, &pve.NodeStorageContentParams{Content: &item.content})
		if err != nil {
			return err
		}
		found := false
		for _, v := range items {
			if v.VolID == item.volume && v.Size != nil && *v.Size == stat.Size() {
				found = true
			}
		}
		if !found {
			return failure("uploaded volume not found or wrong size")
		}
	}
	return nil
}

func virtualMachine(ctx context.Context, l *lab) error {
	node := l.node()
	vm := node.VM(vmID)
	key, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		return err
	}
	public := strings.TrimSpace(string(key))
	if err := l.worker(ctx, "create VM", func() (string, error) {
		return node.CreateVM(ctx, pve.NodeCreateVMParams{
			VMID: vmID, Name: new("sdkvm"), Cores: new(1), Memory: new("512"), Agent: new("1"), OSType: new("l26"),
			SCSIHW: new("virtio-scsi-pci"), SCSI: map[int]string{0: "local-lvm:1"},
			IDE: map[int]string{0: "local-lvm:cloudinit", 2: bootISO + ",media=cdrom"}, Boot: new("order=ide2;scsi0"),
			Net: map[int]string{0: "virtio,bridge=vmbr0,firewall=1"}, IPConfig: map[int]string{0: "ip=dhcp"},
			CIUser: new("labuser"), SSHKeys: &public,
		})
	}); err != nil {
		return err
	}
	l.step = "verify cloud-init"
	cfg, err := vm.Config(ctx, nil)
	if err != nil {
		return err
	}
	if cfg.Digest == "" || cfg.SSHKeys == nil || strings.TrimSpace(*cfg.SSHKeys) != public || cfg.SCSI[0] == "" {
		return failure("VM configuration mismatch")
	}
	user, err := vm.CloudInitDump(ctx, pve.VMCloudInitDumpParams{Type: "user"})
	if err != nil {
		return err
	}
	if !strings.Contains(user, "labuser") || !strings.Contains(user, strings.Fields(public)[1]) {
		return failure("cloud-init payload mismatch")
	}
	if err := vm.UpdateConfig(ctx, &pve.VMUpdateConfigParams{Digest: &cfg.Digest, Description: new("baseline")}); err != nil {
		return err
	}
	if err := l.worker(ctx, "start VM", func() (string, error) { return vm.Start(ctx, nil) }); err != nil {
		return err
	}
	l.step = "guest agent"
	if err := eventually(ctx, 90*time.Second, func(ctx context.Context) (bool, error) {
		_, err := vm.Agent().Ping(ctx)
		if api, ok := errors.AsType[*pve.APIError](err); ok && api.StatusCode == 500 {
			return false, nil
		}
		return err == nil, err
	}); err != nil {
		return err
	}
	status, err := vm.Status(ctx)
	if err != nil {
		return err
	}
	if status.Status != "running" || status.VMID != vmID {
		return failure("guest not running")
	}
	if _, err := vm.Agent().Info(ctx); err != nil {
		return err
	}
	l.step = "console handshake"
	if err := console(ctx, vm); err != nil {
		return err
	}
	if err := l.worker(ctx, "stop VM", func() (string, error) { return vm.Stop(ctx, nil) }); err != nil {
		return err
	}
	if err := l.probe(ctx, vmReads); err != nil {
		return err
	}
	return vm.UpdateConfig(ctx, &pve.VMUpdateConfigParams{Delete: new("ide2,ide0"), Boot: new("order=scsi0")})
}

func console(ctx context.Context, vm pve.VM) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	proxy, err := vm.VNCProxy(ctx, &pve.VMVNCProxyParams{WebSocket: new(true)})
	if err != nil {
		return err
	}
	conn, err := vm.VNCWebSocket(ctx, pve.VMVNCWebSocketParams{Port: proxy.Port, VNCTicket: proxy.Ticket})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	var greeting []byte
	for len(greeting) < 12 {
		kind, msg, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if kind != websocket.MessageBinary {
			return failure("nonbinary VNC frame")
		}
		greeting = append(greeting, msg...)
	}
	if !bytes.HasPrefix(greeting, []byte("RFB ")) {
		return failure("unexpected VNC protocol")
	}
	return nil
}

func snapshots(ctx context.Context, l *lab) error {
	vm := l.node().VM(vmID)
	if err := l.worker(ctx, "create VM snapshot", func() (string, error) { return vm.CreateSnapshot(ctx, pve.VMCreateSnapshotParams{SnapName: snapshot}) }); err != nil {
		return err
	}
	if _, err := vm.SnapshotConfig(ctx, snapshot); err != nil {
		return err
	}
	if err := vm.UpdateConfig(ctx, &pve.VMUpdateConfigParams{Cores: new(2)}); err != nil {
		return err
	}
	changed, err := vm.Config(ctx, nil)
	if err != nil {
		return err
	}
	if changed.Cores == nil || *changed.Cores != 2 {
		return failure("VM configuration change not applied")
	}
	snaps, err := vm.Snapshots(ctx)
	if err != nil {
		return err
	}
	if len(snaps) != 2 {
		return failure("unexpected snapshot inventory")
	}
	if err := l.worker(ctx, "rollback VM", func() (string, error) { return vm.Rollback(ctx, snapshot, nil) }); err != nil {
		return err
	}
	cfg, err := vm.Config(ctx, nil)
	if err != nil {
		return err
	}
	if cfg.Cores == nil || *cfg.Cores != 1 {
		return failure("VM rollback not applied")
	}
	if err := l.worker(ctx, "delete VM snapshot", func() (string, error) { return vm.DeleteSnapshot(ctx, snapshot, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "clone VM", func() (string, error) {
		return vm.Clone(ctx, pve.VMCloneParams{NewID: cloneID, Full: new(true), Name: new("sdkclone")})
	}); err != nil {
		return err
	}
	clone := l.node().VM(cloneID)
	info, err := clone.Config(ctx, nil)
	if err != nil {
		return err
	}
	if info.Name == nil || *info.Name != "sdkclone" || info.SCSI[0] == cfg.SCSI[0] {
		return failure("clone does not have independent disks")
	}
	return l.worker(ctx, "delete VM clone", func() (string, error) { return clone.Delete(ctx, nil) })
}

func backup(ctx context.Context, l *lab) error {
	node := l.node()
	if err := l.worker(ctx, "backup VM", func() (string, error) {
		return node.Backup(ctx, &pve.NodeBackupParams{VMID: new("8101"), Mode: new("stop"), Storage: new("local"), Compress: new("zstd")})
	}); err != nil {
		return err
	}
	store := node.Storage("local")
	items, err := store.Content(ctx, &pve.NodeStorageContentParams{Content: new("backup"), VMID: new(vmID)})
	if err != nil {
		return err
	}
	if len(items) != 1 || !strings.HasPrefix(items[0].VolID, "local:backup/vzdump-qemu-8101-") || items[0].Size == nil || *items[0].Size <= 0 {
		return failure("invalid backup inventory")
	}
	archive := items[0].VolID
	config, err := node.VZDumpExtractConfig(ctx, pve.NodeVZDumpExtractConfigParams{Volume: archive})
	if err != nil {
		return err
	}
	if !strings.Contains(config, "sdkvm") {
		return failure("backup metadata mismatch")
	}
	if err := l.worker(ctx, "restore VM", func() (string, error) {
		return node.CreateVM(ctx, pve.NodeCreateVMParams{VMID: restoreID, Archive: &archive, Storage: new("local-lvm"), Unique: new(true)})
	}); err != nil {
		return err
	}
	guest := node.VM(restoreID)
	cfg, err := guest.Config(ctx, nil)
	if err != nil {
		return err
	}
	if cfg.SCSI[0] == "" || cfg.Name == nil || *cfg.Name != "sdkvm" {
		return failure("restore configuration mismatch")
	}
	if err := l.worker(ctx, "delete restored VM", func() (string, error) { return guest.Delete(ctx, nil) }); err != nil {
		return err
	}
	return l.worker(ctx, "delete backup", func() (string, error) { return store.DeleteVolume(ctx, archive, nil) })
}

func container(ctx context.Context, l *lab) error {
	node := l.node()
	ct := node.Container(ctID)
	if err := l.worker(ctx, "create unprivileged container", func() (string, error) {
		return node.CreateContainer(ctx, pve.NodeCreateContainerParams{
			VMID: ctID, OSTemplate: ctImage, OSType: new("unmanaged"), Unprivileged: new(true), Hostname: new("sdkct"),
			RootFS: new("local-lvm:1"), Memory: new(int64(128)), Swap: new(int64(0)),
		})
	}); err != nil {
		return err
	}
	cfg, err := ct.Config(ctx, nil)
	if err != nil {
		return err
	}
	if cfg.Unprivileged == nil || !*cfg.Unprivileged {
		return failure("expected unprivileged container")
	}
	if err := l.worker(ctx, "start container", func() (string, error) { return ct.Start(ctx, nil) }); err != nil {
		return err
	}
	status, err := ct.Status(ctx)
	if err != nil {
		return err
	}
	if status.Status != "running" {
		return failure("container not running")
	}
	if err := l.probe(ctx, containerReads); err != nil {
		return err
	}
	if err := l.worker(ctx, "stop container", func() (string, error) { return ct.Stop(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "snapshot container", func() (string, error) {
		return ct.CreateSnapshot(ctx, pve.ContainerCreateSnapshotParams{SnapName: snapshot})
	}); err != nil {
		return err
	}
	if err := ct.UpdateConfig(ctx, &pve.ContainerUpdateConfigParams{Hostname: new("changed")}); err != nil {
		return err
	}
	if err := l.worker(ctx, "rollback container", func() (string, error) { return ct.Rollback(ctx, snapshot, nil) }); err != nil {
		return err
	}
	cfg, err = ct.Config(ctx, nil)
	if err != nil {
		return err
	}
	if cfg.Hostname == nil || *cfg.Hostname != "sdkct" {
		return failure("container rollback not applied")
	}
	return l.worker(ctx, "delete container snapshot", func() (string, error) { return ct.DeleteSnapshot(ctx, snapshot, nil) })
}

func cleanup(ctx context.Context, l *lab) error {
	node := l.node()
	if err := l.worker(ctx, "delete container", func() (string, error) { return node.Container(ctID).Delete(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "delete VM", func() (string, error) { return node.VM(vmID).Delete(ctx, nil) }); err != nil {
		return err
	}
	for _, vol := range []string{bootISO, ctImage} {
		if err := l.worker(ctx, "delete guest media", func() (string, error) { return node.Storage("local").DeleteVolume(ctx, vol, nil) }); err != nil {
			return err
		}
	}
	return eventually(ctx, time.Minute, func(ctx context.Context) (bool, error) {
		items, err := l.client.Cluster().Resources(ctx, &pve.ClusterResourcesParams{Type: new("vm")})
		return len(items) == 0, err
	})
}
