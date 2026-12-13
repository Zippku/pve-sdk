//go:build linux && amd64

package main

import (
	"context"
	"encoding/json/v2"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

func firewall(ctx context.Context, l *lab) error {
	fw := l.node().VM(vmID).Firewall()
	if err := fw.UpdateOptions(ctx, &pve.VMFirewallUpdateOptionsParams{Enable: new(true)}); err != nil {
		return err
	}
	options, err := fw.Options(ctx)
	if err != nil {
		return err
	}
	if options.Enable == nil || !*options.Enable {
		return failure("guest firewall not enabled")
	}
	if err := fw.CreateRule(ctx, pve.VMFirewallCreateRuleParams{Type: "in", Action: "ACCEPT", Proto: new("tcp"), Dport: new("443"), Enable: new(int64(1))}); err != nil {
		return err
	}
	rules, err := fw.Rules(ctx)
	if err != nil {
		return err
	}
	if len(rules) != 1 {
		return failure("unexpected firewall rule count")
	}
	read, err := fw.Rule(ctx, 0)
	if err != nil {
		return err
	}
	if read.Dport == nil || *read.Dport != "443" || read.Action != "ACCEPT" {
		return failure("firewall rule not applied")
	}
	if err := fw.UpdateRule(ctx, 0, &pve.VMFirewallUpdateRuleParams{Comment: new("verified")}); err != nil {
		return err
	}
	if err := fw.DeleteRule(ctx, 0, nil); err != nil {
		return err
	}
	rules, err = fw.Rules(ctx)
	if err != nil {
		return err
	}
	if len(rules) != 0 {
		return failure("firewall rule not removed")
	}
	return nil
}

func network(ctx context.Context, l *lab) error {
	const bridge = "vmbr71"
	const vlan = "vmbr71.71"
	node := l.node()
	reload := func() (string, error) { return node.ReloadNetwork(ctx, nil) }
	l.step = "create isolated bridge"
	if err := node.CreateInterface(ctx, pve.NodeCreateInterfaceParams{Iface: bridge, Type: "bridge", Autostart: new(true), BridgeVLANAware: new(true)}); err != nil {
		return err
	}
	if err := node.CreateInterface(ctx, pve.NodeCreateInterfaceParams{Iface: vlan, Type: "vlan", Autostart: new(true), VLANID: new(int64(71)), VLANRawDevice: new(bridge)}); err != nil {
		return err
	}
	if err := l.worker(ctx, "apply isolated VLAN", reload); err != nil {
		return err
	}
	for _, name := range []string{bridge, vlan} {
		if _, err := node.Interface(ctx, name); err != nil {
			return err
		}
	}
	if _, err := l.nodes[0].ssh(ctx, `test -d /sys/class/net/vmbr71/bridge && test -e /proc/net/vlan/vmbr71.71`); err != nil {
		return failure("VLAN not active")
	}
	if err := node.DeleteInterface(ctx, vlan); err != nil {
		return err
	}
	if err := node.DeleteInterface(ctx, bridge); err != nil {
		return err
	}
	return l.worker(ctx, "remove isolated VLAN", reload)
}

func sdn(ctx context.Context, l *lab) error {
	const zone = "labzone"
	const vnet = "labnet"
	s := l.client.Cluster().SDN()
	if err := s.CreateZone(ctx, pve.SDNCreateZoneParams{Type: "simple", Zone: zone}); err != nil {
		return err
	}
	if err := s.CreateVNet(ctx, pve.SDNCreateVNetParams{VNet: vnet, Zone: zone}); err != nil {
		return err
	}
	apply := func() (string, error) { return s.Apply(ctx, nil) }
	if err := l.worker(ctx, "apply SDN", apply); err != nil {
		return err
	}
	if _, err := s.Zone(ctx, zone, &pve.SDNZoneParams{Running: new(true)}); err != nil {
		return err
	}
	v, err := s.VNet(ctx, vnet, &pve.SDNVNetParams{Running: new(true)})
	if err != nil {
		return err
	}
	if v.Zone == nil || *v.Zone != zone || v.VNet != vnet {
		return failure("SDN binding mismatch")
	}
	for _, m := range l.nodes {
		if _, err := m.ssh(ctx, "test -d /sys/class/net/labnet/bridge"); err != nil {
			return failure("SDN bridge missing")
		}
	}
	if err := s.DeleteVNet(ctx, vnet, nil); err != nil {
		return err
	}
	if err := s.DeleteZone(ctx, zone, nil); err != nil {
		return err
	}
	return l.worker(ctx, "remove SDN", apply)
}

func migrate(ctx context.Context, l *lab) error {
	for _, pair := range [][2]int{{0, 1}, {1, 0}} {
		source := l.client.Node(l.nodes[pair[0]].name)
		target := l.nodes[pair[1]].name
		vm := source.VM(vmID)
		if _, err := vm.MigrationPreconditions(ctx, &pve.VMMigrationPreconditionsParams{Target: &target}); err != nil {
			return err
		}
		if err := l.worker(ctx, "offline VM migration", func() (string, error) {
			return vm.Migrate(ctx, pve.VMMigrateParams{Target: target, WithLocalDisks: new(true)})
		}); err != nil {
			return err
		}
		cfg, err := l.client.Node(target).VM(vmID).Config(ctx, nil)
		if err != nil {
			return err
		}
		if cfg.SCSI[0] == "" {
			return failure("missing migrated VM disk")
		}
		ct := source.Container(ctID)
		if _, err := ct.MigrationPreconditions(ctx, &pve.ContainerMigrationPreconditionsParams{Target: &target}); err != nil {
			return err
		}
		if err := l.worker(ctx, "offline container migration", func() (string, error) { return ct.Migrate(ctx, pve.ContainerMigrateParams{Target: target}) }); err != nil {
			return err
		}
		config, err := l.client.Node(target).Container(ctID).Config(ctx, nil)
		if err != nil {
			return err
		}
		if config.RootFS == nil {
			return failure("missing migrated container disk")
		}
	}
	return nil
}

func highAvailability(ctx context.Context, l *lab) error {
	const id = "ct:8201"
	ha := l.client.Cluster().HA()
	if err := ha.CreateResource(ctx, pve.HACreateResourceParams{SID: id, State: new("started")}); err != nil {
		return err
	}
	for _, state := range []string{"started", "stopped"} {
		l.step = "HA container " + state
		if state == "stopped" {
			if err := ha.UpdateResource(ctx, id, &pve.HAUpdateResourceParams{State: &state}); err != nil {
				return err
			}
		}
		cfg, err := ha.Resource(ctx, id)
		if err != nil {
			return err
		}
		if cfg.SID != id {
			return failure("HA resource mismatch")
		}
		if err := eventually(ctx, 3*time.Minute, func(ctx context.Context) (bool, error) {
			list, err := ha.StatusCurrent(ctx)
			if err != nil {
				return false, err
			}
			for _, entry := range list {
				if entry.SID == nil || *entry.SID != id || entry.State == nil {
					continue
				}
				if *entry.State == "error" {
					return false, failure("HA resource failed")
				}
				if *entry.State != state {
					continue
				}
				status, err := l.node().Container(ctID).Status(ctx)
				return state == "started" && status.Status == "running" || state == "stopped" && status.Status == "stopped", err
			}
			return false, nil
		}); err != nil {
			return err
		}
	}
	if err := ha.DeleteResource(ctx, id, nil); err != nil {
		return err
	}
	return quorum(ctx, l.client, 3)
}

const installCeph = `set -eu
test "$(cat /sys/block/vdb/serial)" = SDKOSD
test "$(blockdev --getsize64 /dev/vdb)" = 25769803776
mkdir -p /mnt/sdk
mount -o ro /dev/disk/by-label/SDKCEPH /mnt/sdk
echo 'deb [trusted=yes] file:/mnt/sdk ./' >/run/sdk.list
export DEBIAN_FRONTEND=noninteractive
apt() { apt-get -o Dir::Etc::sourcelist=/run/sdk.list -o Dir::Etc::sourceparts=- -o APT::Update::Error-Mode=any "$@"; }
apt update
apt install --no-install-recommends --no-remove -y ceph-mon ceph-osd ceph-mgr ceph-volume ceph-mds
umount /mnt/sdk`

func ceph(ctx context.Context, l *lab) error {
	l.step = "install offline Ceph packages"
	if err := parallel(ctx, l.nodes, func(ctx context.Context, m *machine) error {
		if _, err := m.ssh(ctx, installCeph); err != nil {
			return failure("offline Ceph installation or disk identity")
		}
		return nil
	}); err != nil {
		return err
	}
	first := l.node().Ceph()
	l.step = "initialize Ceph"
	if err := first.Init(ctx, &pve.NodeCephInitParams{Network: new(networkCIDR)}); err != nil {
		return err
	}
	for i, m := range l.nodes {
		c := l.client.Node(m.name).Ceph()
		if err := l.worker(ctx, "create Ceph monitor", func() (string, error) {
			return c.CreateMonByMonID(ctx, m.name, &pve.NodeCephCreateMonByMonIDParams{MonAddress: &m.ip})
		}); err != nil {
			return err
		}
		l.step = "Ceph monitor quorum"
		if err := eventually(ctx, 90*time.Second, func(ctx context.Context) (bool, error) {
			mons, err := first.Mon(ctx)
			if err != nil {
				return false, err
			}
			for _, mon := range mons {
				if mon.Quorum == nil || !*mon.Quorum {
					return false, nil
				}
			}
			return len(mons) == i+1, nil
		}); err != nil {
			return err
		}
	}
	return cephStorage(ctx, l)
}

func cephStorage(ctx context.Context, l *lab) error {
	first := l.node().Ceph()
	if _, err := l.nodes[0].ssh(ctx, "ceph config set osd osd_memory_target 1073741824"); err != nil {
		return failure("set lab OSD memory budget")
	}
	for _, m := range l.nodes {
		c := l.client.Node(m.name).Ceph()
		if err := l.worker(ctx, "create disposable Ceph OSD", func() (string, error) { return c.CreateOSD(ctx, pve.NodeCephCreateOSDParams{Dev: "/dev/vdb"}) }); err != nil {
			return err
		}
	}
	if err := eventually(ctx, 2*time.Minute, func(ctx context.Context) (bool, error) {
		status, err := l.client.Cluster().Ceph().Status(ctx)
		if err != nil {
			return false, err
		}
		var osds struct {
			Up int `json:"num_up_osds"`
			In int `json:"num_in_osds"`
		}
		if err := json.Unmarshal(status["osdmap"], &osds); err != nil {
			return false, err
		}
		return osds.Up == 3 && osds.In == 3, nil
	}); err != nil {
		return err
	}
	const pool = "sdkpool"
	if err := l.probe(ctx, cephReads); err != nil {
		return err
	}
	if err := l.worker(ctx, "create replicated Ceph pool", func() (string, error) {
		return first.CreatePool(ctx, pve.NodeCephCreatePoolParams{Name: pool, Size: new(int64(3)), MinSize: new(int64(2)), PgNum: new(int64(8)), Application: new("rbd")})
	}); err != nil {
		return err
	}
	pools, err := first.Pool(ctx)
	if err != nil {
		return err
	}
	for _, entry := range pools {
		if entry.PoolName == pool && entry.Size == 3 {
			if _, err := l.nodes[0].ssh(ctx, `set -eu
echo sdk-data > /run/probe
rados -p sdkpool put probe /run/probe
rados -p sdkpool get probe /run/received
cmp /run/probe /run/received
rados -p sdkpool rm probe`); err != nil {
				return failure("Ceph object round trip")
			}
			return l.worker(ctx, "delete Ceph pool", func() (string, error) { return first.DeletePoolByName(ctx, pool, nil) })
		}
	}
	return failure("replicated pool missing")
}
