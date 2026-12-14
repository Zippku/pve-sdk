//go:build linux && amd64

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"slices"
	"strings"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

func scratchDisks(ctx context.Context, l *lab) error {
	node := l.node()
	if _, err := l.nodes[0].ssh(ctx, checkDisks); err != nil {
		return failure("scratch disk mismatch")
	}
	if _, err := node.DisksSMART(ctx, pve.NodeDisksSMARTParams{Disk: "/dev/sda"}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.DisksInitGPT", func() (string, error) { return node.DisksInitGPT(ctx, pve.NodeDisksInitGPTParams{Disk: "/dev/sda"}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.WipeDisk", func() (string, error) { return node.WipeDisk(ctx, pve.NodeWipeDiskParams{Disk: "/dev/sda"}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.CreateDisksDirectory", func() (string, error) {
		return node.CreateDisksDirectory(ctx, pve.NodeCreateDisksDirectoryParams{Device: "/dev/sdb", Name: "labdir", Filesystem: new("ext4"), AddStorage: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.DeleteDisksDirectoryByName", func() (string, error) {
		return node.DeleteDisksDirectoryByName(ctx, "labdir", &pve.NodeDeleteDisksDirectoryByNameParams{CleanupConfig: new(true), CleanupDisks: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.CreateDisksLVM", func() (string, error) {
		return node.CreateDisksLVM(ctx, pve.NodeCreateDisksLVMParams{Device: "/dev/sdc", Name: "labvg", AddStorage: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.DeleteDisksLVMByName", func() (string, error) {
		return node.DeleteDisksLVMByName(ctx, "labvg", &pve.NodeDeleteDisksLVMByNameParams{CleanupConfig: new(true), CleanupDisks: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.CreateDisksLVMThin", func() (string, error) {
		return node.CreateDisksLVMThin(ctx, pve.NodeCreateDisksLVMThinParams{Device: "/dev/sdd", Name: "labthin", AddStorage: new(true)})
	}); err != nil {
		return err
	}
	if _, err := node.ScanLVMThin(ctx, pve.NodeScanLVMThinParams{Vg: "labthin"}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.DeleteDisksLVMThinByName", func() (string, error) {
		return node.DeleteDisksLVMThinByName(ctx, "labthin", pve.NodeDeleteDisksLVMThinByNameParams{CleanupConfig: new(true), CleanupDisks: new(true), VolumeGroup: "labthin"})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.CreateDisksZFS", func() (string, error) {
		return node.CreateDisksZFS(ctx, pve.NodeCreateDisksZFSParams{Devices: "/dev/sde", Name: "labzfs", Raidlevel: "single", AddStorage: new(true)})
	}); err != nil {
		return err
	}
	if v, err := node.DisksZFSByName(ctx, "labzfs"); err != nil {
		return err
	} else if v.Name != "labzfs" || v.State != "ONLINE" {
		return failure("Node.DisksZFSByName result mismatch")
	}
	if err := l.worker(ctx, "Node.DeleteDisksZFSByName", func() (string, error) {
		return node.DeleteDisksZFSByName(ctx, "labzfs", &pve.NodeDeleteDisksZFSByNameParams{CleanupConfig: new(true), CleanupDisks: new(true)})
	}); err != nil {
		return err
	}
	return nil
}

func localVolumes(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	storage := c.Storage()
	local := node.Storage("local")
	if _, err := storage.Create(ctx, pve.StorageCreateParams{Storage: "labstore", Type: "dir", Path: new("/var/lib/labstore"), Content: new("images,rootdir,import")}); err != nil {
		return err
	}
	local = node.Storage("labstore")
	if v, err := local.Allocate(ctx, pve.NodeStorageAllocateParams{Filename: "vm-8300-disk-0.raw", Size: "32M", VMID: 8300}); err != nil {
		return err
	} else if v != "labstore:8300/vm-8300-disk-0.raw" {
		return failure("NodeStorage.Allocate result mismatch")
	}
	if v, err := local.Volume(ctx, "labstore:8300/vm-8300-disk-0.raw"); err != nil {
		return err
	} else if v.Size != 32<<20 {
		return failure("NodeStorage.Volume result mismatch")
	}
	if err := l.worker(ctx, "NodeStorage.CopyVolume", func() (string, error) {
		return local.CopyVolume(ctx, "labstore:8300/vm-8300-disk-0.raw", pve.NodeStorageCopyVolumeParams{Target: "labstore:8300/vm-8300-disk-2.raw"})
	}); err != nil {
		return err
	}
	if v, err := local.ImportMetadata(ctx, pve.NodeStorageImportMetadataParams{Volume: "import/sdk.ovf"}); err != nil {
		return err
	} else if v.Type != "vm" || string(v.CreateArgs["name"]) != `"labovf"` {
		return failure("NodeStorage.ImportMetadata result mismatch")
	}
	if err := storage.Delete(ctx, "labstore", nil); err != nil {
		return err
	}
	return nil
}

func transfer(ctx context.Context, l *lab) error {
	node := l.node()
	local := node.Storage("local")
	if v, err := node.QueryURLMetadata(ctx, pve.NodeQueryURLMetadataParams{URL: "http://127.0.0.1:8812/agent.iso"}); err != nil {
		return err
	} else if v.Size == nil || *v.Size <= 0 {
		return failure("Node.QueryURLMetadata result mismatch")
	}
	if err := l.worker(ctx, "NodeStorage.DownloadURL", func() (string, error) {
		return local.DownloadURL(ctx, pve.NodeStorageDownloadURLParams{Content: "iso", Filename: "copy.iso", URL: "http://127.0.0.1:8812/agent.iso"})
	}); err != nil {
		return err
	}
	if _, err := l.nodes[0].ssh(ctx, "cmp /var/lib/vz/template/iso/agent.iso /var/lib/vz/template/iso/copy.iso"); err != nil {
		return failure("download mismatch")
	}
	if v, err := node.QueryOCIRepoTags(ctx, pve.NodeQueryOCIRepoTagsParams{Reference: "localhost:9445/lab/fixture"}); err != nil {
		return err
	} else if !slices.Contains(v, "latest") {
		return failure("Node.QueryOCIRepoTags result mismatch")
	}
	if err := l.worker(ctx, "NodeStorage.OCIRegistryPull", func() (string, error) {
		return local.OCIRegistryPull(ctx, pve.NodeStorageOCIRegistryPullParams{Reference: "localhost:9445/lab/fixture:latest", Filename: new("lab.tar.zst")})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.DownloadTemplate", func() (string, error) {
		return node.DownloadTemplate(ctx, pve.NodeDownloadTemplateParams{Template: "alpine-3.24-default_20261105_amd64.tar.xz", Storage: "local"})
	}); err != nil {
		return err
	}
	return nil
}

func storageDiscovery(ctx context.Context, l *lab) error {
	node := l.node()
	fp, err := l.nodes[1].ssh(ctx, "openssl x509 -in /etc/proxmox-backup/proxy.pem -noout -fingerprint -sha256 | cut -d= -f2")
	if err != nil {
		return err
	}
	fingerprint := strings.TrimSpace(string(fp))
	if v, err := node.ScanNFS(ctx, pve.NodeScanNFSParams{Server: "10.73.0.11"}); err != nil {
		return err
	} else if !slices.ContainsFunc(v, func(e pve.NodeScanNFSItem) bool { return e.Path == "/srv/export" }) {
		return failure("Node.ScanNFS result mismatch")
	}
	if v, err := node.ScanCIFS(ctx, pve.NodeScanCIFSParams{Server: "10.73.0.12"}); err != nil {
		return err
	} else if !slices.ContainsFunc(v, func(e pve.NodeScanCIFSItem) bool { return e.Share == "labshare" }) {
		return failure("Node.ScanCIFS result mismatch")
	}
	if v, err := node.ScanPBS(ctx, pve.NodeScanPBSParams{Server: "10.73.0.12", Username: "root@pam", Password: l.nodes[1].password, Fingerprint: &fingerprint}); err != nil {
		return err
	} else if !slices.ContainsFunc(v, func(e pve.NodeScanPBSItem) bool { return e.Store == "lab" }) {
		return failure("Node.ScanPBS result mismatch")
	}
	if v, err := node.ScanISCSI(ctx, pve.NodeScanISCSIParams{Portal: "10.73.0.11"}); err != nil {
		return err
	} else if !slices.ContainsFunc(v, func(e pve.NodeScanISCSIItem) bool { return e.Target == "iqn.2026-01.invalid.lab:sdk" }) {
		return failure("Node.ScanISCSI result mismatch")
	}
	if v, err := node.ScanNVMeOF(ctx, pve.NodeScanNVMeOFParams{Portal: "10.73.0.11:4420"}); err != nil {
		return err
	} else if !slices.ContainsFunc(v, func(e pve.NodeScanNVMeOFItem) bool { return e.Subsysnqn == "nqn.2026-01.invalid.lab:sdk" }) {
		return failure("Node.ScanNVMeOF result mismatch")
	}
	if _, err := l.nodes[0].ssh(ctx, "grep -qx nqn.2026-01.invalid.lab:sdk /sys/class/nvme/nvme0/subsysnqn"); err != nil {
		return failure("unexpected NVMe controller")
	}
	if err := l.worker(ctx, "Node.DeleteSANNVMeOFControllerByController", func() (string, error) { return node.DeleteSANNVMeOFControllerByController(ctx, "nvme0", nil) }); err != nil {
		return err
	}
	return nil
}

func fileRecovery(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	storage := c.Storage()
	local := node.Storage("local")
	fp, err := l.nodes[1].ssh(ctx, "openssl x509 -in /etc/proxmox-backup/proxy.pem -noout -fingerprint -sha256 | cut -d= -f2")
	if err != nil {
		return err
	}
	fingerprint := strings.TrimSpace(string(fp))
	if _, err := storage.Create(ctx, pve.StorageCreateParams{Storage: "labpbs", Type: "pbs", Server: new("10.73.0.12"), Datastore: new("lab"), Username: new("root@pam"), Password: &l.nodes[1].password, Fingerprint: &fingerprint}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.Backup", func() (string, error) {
		return node.Backup(ctx, &pve.NodeBackupParams{Storage: new("labpbs"), VMID: new("8201"), Mode: new("stop")})
	}); err != nil {
		return err
	}
	local = node.Storage("labpbs")
	items, err := local.Content(ctx, &pve.NodeStorageContentParams{VMID: new(ctID), Content: new("backup")})
	if err != nil {
		return err
	}
	if len(items) != 1 {
		return failure("missing PBS backup")
	}
	archive := items[0].VolID
	if v, err := local.Identity(ctx); err != nil {
		return err
	} else if v.ID == "" || v.Type != "pbs" {
		return failure("NodeStorage.Identity result mismatch")
	}
	if err := local.UpdateVolume(ctx, archive, &pve.NodeStorageUpdateVolumeParams{Notes: new("verified")}); err != nil {
		return err
	}
	if v, err := local.FileRestoreList(ctx, pve.NodeStorageFileRestoreListParams{Volume: archive, Filepath: "/"}); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("NodeStorage.FileRestoreList result mismatch")
	}
	file, e := local.FileRestoreDownload(ctx, pve.NodeStorageFileRestoreDownloadParams{Volume: archive, Filepath: base64.StdEncoding.EncodeToString([]byte("/root.pxar.didx/etc/passwd"))})
	if e != nil {
		return e
	}
	defer file.Close()
	data, e := io.ReadAll(io.LimitReader(file, 8192))
	if e != nil {
		return e
	}
	if !bytes.Contains(data, []byte("root:x:0:0:")) {
		return failure("PBS restored wrong content")
	}
	local = node.Storage("local")
	if _, err := local.PreviewPrune(ctx, &pve.NodeStoragePreviewPruneParams{VMID: new(8101), PruneBackups: new("keep-last=1")}); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeStorage.PruneBackups", func() (string, error) {
		return local.PruneBackups(ctx, &pve.NodeStoragePruneBackupsParams{VMID: new(8101), PruneBackups: new("keep-last=1")})
	}); err != nil {
		return err
	}
	return nil
}

func packageManagement(ctx context.Context, l *lab) error {
	node := l.node()
	if _, err := node.APTUpdate(ctx); err != nil {
		return err
	}
	if _, err := node.APTUpdateChangelogs(ctx); err != nil {
		return err
	}
	if _, err := node.APTInstalledChangelog(ctx, pve.NodeAPTInstalledChangelogParams{Name: "pve-manager"}); err != nil {
		return err
	}
	if _, err := node.ApplianceInfo(ctx); err != nil {
		return err
	}
	if err := node.AddRepository(ctx, pve.NodeAddRepositoryParams{Handle: "no-subscription"}); err != nil {
		return err
	}
	if err := node.ChangeRepository(ctx, pve.NodeChangeRepositoryParams{Path: "/etc/apt/sources.list.d/pve-enterprise.sources", Index: int64(0), Enabled: new(false)}); err != nil {
		return err
	}
	if _, err := l.nodes[0].ssh(ctx, `set -eu
mkdir /etc/apt/lab-disabled
mv /etc/apt/sources.list.d/*.sources /etc/apt/lab-disabled/
echo 'deb [trusted=yes] file:/mnt/services/primary ./' >/etc/apt/sources.list.d/sdk.list`); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.RefreshAPT", func() (string, error) { return node.RefreshAPT(ctx, nil) }); err != nil {
		return err
	}
	if _, err := node.APTChangelog(ctx, pve.NodeAPTChangelogParams{Name: "pve-manager"}); err != nil {
		return err
	}
	items, e := node.APTHistory(ctx, nil)
	if e != nil {
		return e
	}
	if len(items) == 0 {
		return failure("no apt records")
	}
	start := items[0].StartTime
	if _, err := node.APTTermlog(ctx, pve.NodeAPTTermlogParams{StartTime: start}); err != nil {
		return err
	}
	if _, err := node.APTTransactionChangelogs(ctx, pve.NodeAPTTransactionChangelogsParams{StartTime: start}); err != nil {
		return err
	}
	return nil
}

func replicateZFS(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	storage := c.Storage()
	vm := node.VM(vmID)
	cluster := c.Cluster()
	for _, m := range l.nodes[:2] {
		if _, err := m.ssh(ctx, checkDisks); err != nil {
			return failure("ZFS scratch mismatch")
		}
		id, err := m.client.Node(m.name).CreateDisksZFS(ctx, pve.NodeCreateDisksZFSParams{Devices: "/dev/sde", Name: "labzfs", Raidlevel: "single", AddStorage: new(false)})
		if err != nil {
			return err
		}
		if _, err := m.client.Wait(ctx, id); err != nil {
			return err
		}
	}
	if _, err := storage.Create(ctx, pve.StorageCreateParams{Storage: "labzfs", Type: "zfspool", Pool: new("labzfs"), Content: new("images,rootdir"), Nodes: new("pve1,pve2"), Sparse: new(true)}); err != nil {
		return err
	}
	if err := l.worker(ctx, "VM.Clone", func() (string, error) {
		return vm.Clone(ctx, pve.VMCloneParams{NewID: 8141, Full: new(true), Storage: new("labzfs")})
	}); err != nil {
		return err
	}
	if err := cluster.CreateReplication(ctx, pve.ClusterCreateReplicationParams{ID: "8141-0", Target: "pve2", Type: "local", Disable: new(false)}); err != nil {
		return err
	}
	if err := cluster.UpdateReplicationByID(ctx, "8141-0", &pve.ClusterUpdateReplicationByIDParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := cluster.ReplicationByID(ctx, "8141-0"); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Cluster.ReplicationByID result mismatch")
	}
	if _, err := node.ReplicationByID(ctx, "8141-0"); err != nil {
		return err
	}
	if _, err := node.ReplicationStatus(ctx, "8141-0"); err != nil {
		return err
	}
	if _, err := node.ReplicationLog(ctx, "8141-0", nil); err != nil {
		return err
	}
	if _, err := node.ReplicationScheduleNow(ctx, "8141-0"); err != nil {
		return err
	}
	if err := eventually(ctx, 2*time.Minute, func(ctx context.Context) (bool, error) {
		job, err := node.ReplicationStatus(ctx, "8141-0")
		if err != nil {
			return false, err
		}
		if job.Error != nil && *job.Error != "" {
			return false, failure("ZFS sync failed")
		}
		return job.LastSync != nil && *job.LastSync > 0, nil
	}); err != nil {
		return err
	}
	if err := cluster.DeleteReplicationByID(ctx, "8141-0", &pve.ClusterDeleteReplicationByIDParams{Force: new(true)}); err != nil {
		return err
	}
	vm = node.VM(8141)
	if err := l.worker(ctx, "VM.Delete", func() (string, error) { return vm.Delete(ctx, nil) }); err != nil {
		return err
	}
	return nil
}

func cephManagement(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	ceph := node.Ceph()
	clusterCeph := c.Cluster().Ceph()
	if _, err := ceph.Releases(ctx); err != nil {
		return err
	}
	if _, err := ceph.CfgValue(ctx, pve.NodeCephCfgValueParams{ConfigKeys: "global:fsid"}); err != nil {
		return err
	}
	if err := l.worker(ctx, "ClusterCeph.UpdateFlags", func() (string, error) {
		return clusterCeph.UpdateFlags(ctx, &pve.ClusterCephUpdateFlagsParams{Noout: new(true)})
	}); err != nil {
		return err
	}
	if v, err := clusterCeph.Flag(ctx, "noout"); err != nil {
		return err
	} else if !v {
		return failure("ClusterCeph.Flag result mismatch")
	}
	if err := clusterCeph.UpdateHealthMuteByCode(ctx, "OSDMAP_FLAGS", pve.ClusterCephUpdateHealthMuteByCodeParams{Value: true, Ttl: new("5m")}); err != nil {
		return err
	}
	if err := clusterCeph.UpdateFlag(ctx, "noout", pve.ClusterCephUpdateFlagParams{Value: false}); err != nil {
		return err
	}
	if _, err := ceph.CmdSafety(ctx, pve.NodeCephCmdSafetyParams{Action: "stop", ID: "0", Service: "osd"}); err != nil {
		return err
	}
	if err := ceph.OSDScrub(ctx, 0, nil); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.RestartBulk", func() (string, error) {
		return ceph.RestartBulk(ctx, pve.NodeCephRestartBulkParams{ServiceType: "osd", DryRun: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "ClusterCeph.RestartBulk", func() (string, error) {
		return clusterCeph.RestartBulk(ctx, pve.ClusterCephRestartBulkParams{ServiceType: "osd", DryRun: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.CreatePool", func() (string, error) {
		return ceph.CreatePool(ctx, pve.NodeCephCreatePoolParams{Name: "livetest", Size: new(int64(3)), MinSize: new(int64(2)), PgNum: new(int64(8)), Application: new("rbd")})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.UpdatePoolByName", func() (string, error) {
		return ceph.UpdatePoolByName(ctx, "livetest", &pve.NodeCephUpdatePoolByNameParams{PgAutoscaleMode: new("off")})
	}); err != nil {
		return err
	}
	if _, err := ceph.PoolByName(ctx, "livetest"); err != nil {
		return err
	}
	if v, err := ceph.PoolStatus(ctx, "livetest", nil); err != nil {
		return err
	} else if v.Name != "livetest" || v.Size == nil || *v.Size != 3 {
		return failure("NodeCeph.PoolStatus result mismatch")
	}
	if err := l.worker(ctx, "NodeCeph.DeletePoolByName", func() (string, error) { return ceph.DeletePoolByName(ctx, "livetest", nil) }); err != nil {
		return err
	}
	ceph = l.nodes[1].client.Node("pve2").Ceph()
	if err := l.worker(ctx, "NodeCeph.CreateMgrByID", func() (string, error) { return ceph.CreateMgrByID(ctx, "pve2") }); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.DeleteMgrByID", func() (string, error) { return ceph.DeleteMgrByID(ctx, "pve2") }); err != nil {
		return err
	}
	return nil
}

func cephFilesystem(ctx context.Context, l *lab) error {
	node := l.node()
	ceph := node.Ceph()
	if err := l.worker(ctx, "NodeCeph.CreateMDSByName", func() (string, error) { return ceph.CreateMDSByName(ctx, "pve1", nil) }); err != nil {
		return err
	}
	if err := eventually(ctx, time.Minute, func(ctx context.Context) (bool, error) {
		_, err := l.nodes[0].ssh(ctx, "ceph fs dump -f json | grep -q pve1")
		return err == nil, nil
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.CreateFSByName", func() (string, error) {
		return ceph.CreateFSByName(ctx, "labfs", &pve.NodeCephCreateFSByNameParams{AddStorage: new(false), PgNum: new(int64(8))})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.Restart", func() (string, error) { return ceph.Restart(ctx, &pve.NodeCephRestartParams{Service: new("mds.pve1")}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.Stop", func() (string, error) { return ceph.Stop(ctx, &pve.NodeCephStopParams{Service: new("mds.pve1")}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.Start", func() (string, error) { return ceph.Start(ctx, &pve.NodeCephStartParams{Service: new("mds.pve1")}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.DeleteMDSByName", func() (string, error) { return ceph.DeleteMDSByName(ctx, "pve1") }); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.DeleteFSByName", func() (string, error) {
		return ceph.DeleteFSByName(ctx, "labfs", &pve.NodeCephDeleteFSByNameParams{RemovePools: new(true)})
	}); err != nil {
		return err
	}
	if err := ceph.OSDOut(ctx, 0); err != nil {
		return err
	}
	if err := ceph.OSDIn(ctx, 0); err != nil {
		return err
	}
	return nil
}

func cephRemove(ctx context.Context, l *lab) error {
	node := l.node()
	ceph := node.Ceph()
	ceph = l.client.Node("pve3").Ceph()
	if err := ceph.OSDOut(ctx, 2); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.Stop", func() (string, error) { return ceph.Stop(ctx, &pve.NodeCephStopParams{Service: new("osd.2")}) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.DeleteOSDByOSDID", func() (string, error) {
		return ceph.DeleteOSDByOSDID(ctx, 2, &pve.NodeCephDeleteOSDByOSDIDParams{Cleanup: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "NodeCeph.DeleteMonByMonID", func() (string, error) { return ceph.DeleteMonByMonID(ctx, "pve3") }); err != nil {
		return err
	}
	return nil
}

const checkDisks = `set -eu
n=0
for device in sda sdb sdc sdd sde; do
  test "$(lsblk -ndo SERIAL /dev/$device)" = "SDKTEST$n"
  test "$(blockdev --getsize64 /dev/$device)" = 8589934592
  test "$(lsblk -nro NAME /dev/$device | wc -l)" = 1
  test -z "$(lsblk -ndo MOUNTPOINT /dev/$device)"
  n=$((n+1))
done`
