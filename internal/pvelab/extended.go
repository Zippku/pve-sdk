//go:build linux && amd64

package main

import (
	"context"
	"strings"

	pve "github.com/Zippku/pve-sdk"
)

func statistics(ctx context.Context, l *lab) error {
	node := l.node()
	local := node.Storage("local")
	vm := node.VM(vmID)
	ct := node.Container(ctID)
	if _, err := node.RRD(ctx, pve.NodeRRDParams{Ds: "cpu", Timeframe: "hour"}); err != nil {
		return err
	}
	if v, err := node.RRDData(ctx, pve.NodeRRDDataParams{Timeframe: "hour"}); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("Node.RRDData result mismatch")
	}
	if v, err := local.RRDData(ctx, pve.NodeStorageRRDDataParams{Timeframe: "hour"}); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("NodeStorage.RRDData result mismatch")
	}
	if _, err := vm.RRD(ctx, pve.VMRRDParams{Ds: "cpu", Timeframe: "hour"}); err != nil {
		return err
	}
	if v, err := vm.RRDData(ctx, pve.VMRRDDataParams{Timeframe: "hour"}); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("VM.RRDData result mismatch")
	}
	if _, err := ct.RRD(ctx, pve.ContainerRRDParams{Ds: "cpu", Timeframe: "hour"}); err != nil {
		return err
	}
	if v, err := ct.RRDData(ctx, pve.ContainerRRDDataParams{Timeframe: "hour"}); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("Container.RRDData result mismatch")
	}
	return nil
}

func guestDisks(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	vm := node.VM(vmID)
	ct := node.Container(ctID)
	storage := c.Storage()
	if err := l.worker(ctx, "VM.CreateSnapshot", func() (string, error) { return vm.CreateSnapshot(ctx, pve.VMCreateSnapshotParams{SnapName: "extras"}) }); err != nil {
		return err
	}
	if _, err := vm.Snapshots(ctx); err != nil {
		return err
	}
	if _, err := vm.SnapshotBySnapName(ctx, "extras"); err != nil {
		return err
	}
	if err := vm.UpdateSnapshotConfig(ctx, "extras", &pve.VMUpdateSnapshotConfigParams{Description: new("verified")}); err != nil {
		return err
	}
	if _, err := vm.SnapshotConfig(ctx, "extras"); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.DeleteSnapshot", func() (string, error) { return vm.DeleteSnapshot(ctx, "extras", nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.CreateSnapshot", func() (string, error) {
		return ct.CreateSnapshot(ctx, pve.ContainerCreateSnapshotParams{SnapName: "extras"})
	}); err != nil {
		return err
	}
	if _, err := ct.Snapshots(ctx); err != nil {
		return err
	}
	if _, err := ct.SnapshotBySnapName(ctx, "extras"); err != nil {
		return err
	}
	if err := ct.UpdateSnapshotConfig(ctx, "extras", &pve.ContainerUpdateSnapshotConfigParams{Description: new("verified")}); err != nil {
		return err
	}
	if _, err := ct.SnapshotConfig(ctx, "extras"); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.DeleteSnapshot", func() (string, error) { return ct.DeleteSnapshot(ctx, "extras", nil) }); err != nil {
		return err
	}
	if v, err := vm.Feature(ctx, pve.VMFeatureParams{Feature: "copy"}); err != nil {
		return err
	} else if !v.HasFeature {
		return failure("VM.Feature result mismatch")
	}
	if v, err := ct.Feature(ctx, pve.ContainerFeatureParams{Feature: "copy"}); err != nil {
		return err
	} else if !v.HasFeature {
		return failure("Container.Feature result mismatch")
	}
	if err := l.worker(ctx, "VM.Resize", func() (string, error) { return vm.Resize(ctx, pve.VMResizeParams{Disk: "scsi0", Size: "+512M"}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.Resize", func() (string, error) {
		return ct.Resize(ctx, pve.ContainerResizeParams{Disk: "rootfs", Size: "+512M"})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.UpdateConfigAsync", func() (string, error) {
		return vm.UpdateConfigAsync(ctx, &pve.VMUpdateConfigAsyncParams{SCSI: map[int]string{1: "local-lvm:1"}})
	}); err != nil {
		return err
	}
	if err := vm.Unlink(ctx, pve.VMUnlinkParams{Idlist: "scsi1", Force: new(true)}); err != nil {
		return err
	}
	if _, err := storage.Create(ctx, pve.StorageCreateParams{Storage: "labstore", Type: "dir", Path: new("/var/lib/labstore"), Content: new("images,rootdir")}); err != nil {
		return err
	}
	if _, err := storage.Update(ctx, "labstore", &pve.StorageUpdateParams{Content: new("images,rootdir,backup,import")}); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.MoveDisk", func() (string, error) {
		return vm.MoveDisk(ctx, pve.VMMoveDiskParams{Disk: "scsi0", Storage: new("labstore"), Format: new("qcow2"), Delete: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.MoveDisk", func() (string, error) {
		return vm.MoveDisk(ctx, pve.VMMoveDiskParams{Disk: "scsi0", Storage: new("local-lvm"), Delete: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.MoveVolume", func() (string, error) {
		return ct.MoveVolume(ctx, pve.ContainerMoveVolumeParams{Volume: "rootfs", Storage: new("labstore"), Delete: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.MoveVolume", func() (string, error) {
		return ct.MoveVolume(ctx, pve.ContainerMoveVolumeParams{Volume: "rootfs", Storage: new("local-lvm"), Delete: new(true)})
	}); err != nil {
		return err
	}
	if err := storage.Delete(ctx, "labstore", nil); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Clone", func() (string, error) { return vm.Clone(ctx, pve.VMCloneParams{NewID: 8121, Full: new(true)}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.Clone", func() (string, error) { return ct.Clone(ctx, pve.ContainerCloneParams{NewID: 8221, Full: new(true)}) }); err != nil {
		return err
	}
	vm = node.VM(8121)
	ct = node.Container(8221)
	if err := l.worker(ctx, "VM.Template", func() (string, error) { return vm.Template(ctx, nil) }); err != nil {
		return err
	}
	if err := ct.Template(ctx); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Delete", func() (string, error) { return vm.Delete(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.Delete", func() (string, error) { return ct.Delete(ctx, nil) }); err != nil {
		return err
	}
	return nil
}

func guestInfo(ctx context.Context, l *lab) error {
	node := l.node()
	agent := node.VM(vmID).Agent()
	vm := node.VM(vmID)
	if _, err := agent.Command(ctx, pve.GuestAgentCommandParams{Command: "ping"}); err != nil {
		return err
	}
	if _, err := agent.GetCPUStats(ctx); err != nil {
		return err
	}
	if _, err := agent.GetDisks(ctx); err != nil {
		return err
	}
	if _, err := agent.GetDiskStats(ctx); err != nil {
		return err
	}
	if _, err := agent.GetFSInfo(ctx); err != nil {
		return err
	}
	if _, err := agent.GetHostName(ctx); err != nil {
		return err
	}
	if _, err := agent.GetLoad(ctx); err != nil {
		return err
	}
	if _, err := agent.GetMemoryBlockInfo(ctx); err != nil {
		return err
	}
	if _, err := agent.GetMemoryBlocks(ctx); err != nil {
		return err
	}
	if _, err := agent.GetOSInfo(ctx); err != nil {
		return err
	}
	if _, err := agent.GetTime(ctx); err != nil {
		return err
	}
	if _, err := agent.GetTimezone(ctx); err != nil {
		return err
	}
	if _, err := agent.GetUsers(ctx); err != nil {
		return err
	}
	if _, err := agent.GetVCPUs(ctx); err != nil {
		return err
	}
	if _, err := agent.NetworkGetInterfaces(ctx); err != nil {
		return err
	}
	if err := agent.FileWrite(ctx, pve.GuestAgentFileWriteParams{File: "/tmp/agent", Content: "lab"}); err != nil {
		return err
	}
	if v, err := agent.FileRead(ctx, pve.GuestAgentFileReadParams{File: "/tmp/agent"}); err != nil {
		return err
	} else if v.Content != "lab" {
		return failure("GuestAgent.FileRead result mismatch")
	}
	if _, err := agent.FSTrim(ctx); err != nil {
		return err
	}
	if _, err := vm.Monitor(ctx, pve.VMMonitorParams{Command: "info status"}); err != nil {
		return err
	}
	if err := vm.SendKey(ctx, pve.VMSendKeyParams{Key: "a"}); err != nil {
		return err
	}
	return nil
}

func attachMedia(ctx context.Context, l *lab) error {
	node := l.node()
	vm := node.VM(vmID)
	if err := l.worker(ctx, "VM.UpdateConfigAsync", func() (string, error) {
		return vm.UpdateConfigAsync(ctx, &pve.VMUpdateConfigAsyncParams{Description: new("Lifecycle"), Serial: map[int]string{0: "socket"}, VGA: new("qxl"), IDE: map[int]string{0: "local-lvm:cloudinit", 2: bootISO + ",media=cdrom"}, Boot: new("order=ide2;scsi0")})
	}); err != nil {
		return err
	}
	if err := vm.UpdateCloudInit(ctx); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Start", func() (string, error) { return vm.Start(ctx, nil) }); err != nil {
		return err
	}
	if err := agentReady(ctx, vm); err != nil {
		return err
	}
	return nil
}

func machinePower(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	vm := node.VM(vmID)
	cluster := c.Cluster()
	if err := l.worker(ctx, "VM.Suspend", func() (string, error) { return vm.Suspend(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Resume", func() (string, error) { return vm.Resume(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Cluster.BulkActionGuestSuspend", func() (string, error) {
		return cluster.BulkActionGuestSuspend(ctx, &pve.ClusterBulkActionGuestSuspendParams{VMs: []int64{int64(8101)}})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Resume", func() (string, error) { return vm.Resume(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.SuspendAll", func() (string, error) { return node.SuspendAll(ctx, &pve.NodeSuspendAllParams{VMs: new("8101")}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Resume", func() (string, error) { return vm.Resume(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Reset", func() (string, error) { return vm.Reset(ctx, nil) }); err != nil {
		return err
	}
	if err := agentReady(ctx, vm); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Reboot", func() (string, error) { return vm.Reboot(ctx, &pve.VMRebootParams{Timeout: new(30)}) }); err != nil {
		return err
	}
	if err := agentReady(ctx, vm); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Shutdown", func() (string, error) {
		return vm.Shutdown(ctx, &pve.VMShutdownParams{Timeout: new(30), ForceStop: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Start", func() (string, error) { return vm.Start(ctx, nil) }); err != nil {
		return err
	}
	if err := agentReady(ctx, vm); err != nil {
		return err
	}
	return nil
}

func containerPower(ctx context.Context, l *lab) error {
	node := l.node()
	ct := node.Container(ctID)
	if err := l.worker(ctx, "Container.Start", func() (string, error) { return ct.Start(ctx, nil) }); err != nil {
		return err
	}
	if err := ctConsole(ctx, l, ct); err != nil {
		return err
	}
	if _, err := node.SPICEShell(ctx, nil); err != nil {
		return err
	}
	if _, err := node.TermProxy(ctx, nil); err != nil {
		return err
	}
	if _, err := ct.TermProxy(ctx); err != nil {
		return err
	}
	if _, err := ct.SPICEProxy(ctx, nil); err != nil {
		return err
	}
	if _, err := ct.Interfaces(ctx); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.Reboot", func() (string, error) { return ct.Reboot(ctx, &pve.ContainerRebootParams{Timeout: new(12)}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.Shutdown", func() (string, error) {
		return ct.Shutdown(ctx, &pve.ContainerShutdownParams{Timeout: new(12), ForceStop: new(true)})
	}); err != nil {
		return err
	}
	return nil
}

func containerCheckpoint(ctx context.Context, l *lab) error {
	node := l.node()
	ct := node.Container(ctID)
	if err := ct.UpdateConfig(ctx, &pve.ContainerUpdateConfigParams{Console: new(false), Tty: new(int64(0))}); err != nil {
		return err
	}
	if _, err := l.nodes[0].ssh(ctx, `set -eu
test -z "$(ls -A /var/lib/vz/dump)"
grep -qx 'unprivileged: 1' /etc/pve/lxc/8201.conf
echo 'lxc.apparmor.profile: lxc-container-default-cgns' >>/etc/pve/lxc/8201.conf`); err != nil {
		return failure("checkpoint prerequisites")
	}
	if err := l.worker(ctx, "Container.Start", func() (string, error) { return ct.Start(ctx, nil) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Container.Suspend", func() (string, error) { return ct.Suspend(ctx) }); err != nil {
		return err
	}
	if err := resumeContainer(ctx, l, ct); err != nil {
		return err
	}
	return nil
}

func guestSetup(ctx context.Context, l *lab) error {
	node := l.node()
	agent := node.VM(vmID).Agent()
	vm := node.VM(vmID)
	hash, err := l.nodes[0].ssh(ctx, "openssl rand -hex 24 | openssl passwd -6 -stdin")
	if err != nil {
		return err
	}
	if _, err := agent.SetUserPassword(ctx, pve.GuestAgentSetUserPasswordParams{Username: "lab", Password: strings.TrimSpace(string(hash)), Crypted: new(true)}); err != nil {
		return err
	}
	if _, err := vm.SPICEProxy(ctx, nil); err != nil {
		return err
	}
	if _, err := vm.TermProxy(ctx, &pve.VMTermProxyParams{Serial: new("serial0")}); err != nil {
		return err
	}
	return nil
}
