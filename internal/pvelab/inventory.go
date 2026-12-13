//go:build linux && amd64

package main

import (
	"context"
	"reflect"

	pve "github.com/Zippku/pve-sdk"
)

type readProbe struct{}

type readCall struct {
	name string
	run  func() (any, error)
}

func (l *lab) probe(ctx context.Context, batch func(context.Context, *pve.Client, pve.Node) []readCall) error {
	ctx = context.WithValue(ctx, readProbe{}, true)
	for _, call := range batch(ctx, l.client, l.node()) {
		l.step = "inventory " + call.name
		value, err := call.run()
		if err != nil {
			return err
		}
		v := reflect.ValueOf(value)
		if !v.IsValid() || ((v.Kind() == reflect.Map || v.Kind() == reflect.Slice) && v.IsNil()) {
			return failure("missing inventory result")
		}
	}
	return nil
}

// Only include reads with prerequisites supplied by the current scenario.
func inventoryReads(ctx context.Context, c *pve.Client, node pve.Node) []readCall {
	return []readCall{
		{"Access.Index", func() (any, error) { return c.Access().Index(ctx) }},
		{"Access.ACL", func() (any, error) { return c.Access().ACL(ctx) }},
		{"Access.Domains", func() (any, error) { return c.Access().Domains(ctx) }},
		{"Access.Groups", func() (any, error) { return c.Access().Groups(ctx) }},
		{"Access.OpenID", func() (any, error) { return c.Access().OpenID(ctx) }},
		{"Access.Permissions", func() (any, error) { return c.Access().Permissions(ctx, nil) }},
		{"Access.Roles", func() (any, error) { return c.Access().Roles(ctx) }},
		{"Access.TFA", func() (any, error) { return c.Access().TFA(ctx) }},
		{"Access.Users", func() (any, error) { return c.Access().Users(ctx, nil) }},
		{"Cluster.Index", func() (any, error) { return c.Cluster().Index(ctx) }},
		{"ACME.Index", func() (any, error) { return c.Cluster().ACME().Index(ctx) }},
		{"ACME.Account", func() (any, error) { return c.Cluster().ACME().Account(ctx) }},
		{"ACME.ChallengeSchema", func() (any, error) { return c.Cluster().ACME().ChallengeSchema(ctx) }},
		{"ACME.Directories", func() (any, error) { return c.Cluster().ACME().Directories(ctx) }},
		{"ACME.Plugins", func() (any, error) { return c.Cluster().ACME().Plugins(ctx, nil) }},
		{"Cluster.Backup", func() (any, error) { return c.Cluster().Backup(ctx) }},
		{"Cluster.BackupInfo", func() (any, error) { return c.Cluster().BackupInfo(ctx) }},
		{"Cluster.BackupInfoNotBackedUp", func() (any, error) { return c.Cluster().BackupInfoNotBackedUp(ctx) }},
		{"Cluster.BulkAction", func() (any, error) { return c.Cluster().BulkAction(ctx) }},
		{"Cluster.BulkActionGuest", func() (any, error) { return c.Cluster().BulkActionGuest(ctx) }},
		{"Cluster.Config", func() (any, error) { return c.Cluster().Config(ctx) }},
		{"Cluster.ConfigAPIVersion", func() (any, error) { return c.Cluster().ConfigAPIVersion(ctx) }},
		{"ClusterFirewall.Index", func() (any, error) { return c.Cluster().Firewall().Index(ctx) }},
		{"ClusterFirewall.Aliases", func() (any, error) { return c.Cluster().Firewall().Aliases(ctx) }},
		{"ClusterFirewall.Groups", func() (any, error) { return c.Cluster().Firewall().Groups(ctx) }},
		{"ClusterFirewall.IPSet", func() (any, error) { return c.Cluster().Firewall().IPSet(ctx) }},
		{"ClusterFirewall.Macros", func() (any, error) { return c.Cluster().Firewall().Macros(ctx) }},
		{"ClusterFirewall.Options", func() (any, error) { return c.Cluster().Firewall().Options(ctx) }},
		{"ClusterFirewall.Refs", func() (any, error) { return c.Cluster().Firewall().Refs(ctx, nil) }},
		{"ClusterFirewall.Rules", func() (any, error) { return c.Cluster().Firewall().Rules(ctx) }},
		{"HA.Index", func() (any, error) { return c.Cluster().HA().Index(ctx) }},
		{"HA.Resources", func() (any, error) { return c.Cluster().HA().Resources(ctx, nil) }},
		{"HA.Rules", func() (any, error) { return c.Cluster().HA().Rules(ctx, nil) }},
		{"HA.Status", func() (any, error) { return c.Cluster().HA().Status(ctx) }},
		{"HA.StatusCurrent", func() (any, error) { return c.Cluster().HA().StatusCurrent(ctx) }},
		{"HA.ManagerStatus", func() (any, error) { return c.Cluster().HA().ManagerStatus(ctx) }},
		{"Cluster.Jobs", func() (any, error) { return c.Cluster().Jobs(ctx) }},
		{"Cluster.JobsRealmSync", func() (any, error) { return c.Cluster().JobsRealmSync(ctx) }},
		{"Cluster.Log", func() (any, error) { return c.Cluster().Log(ctx, nil) }},
		{"Cluster.Mapping", func() (any, error) { return c.Cluster().Mapping(ctx) }},
		{"Cluster.MappingDir", func() (any, error) { return c.Cluster().MappingDir(ctx, nil) }},
		{"Cluster.MappingPCI", func() (any, error) { return c.Cluster().MappingPCI(ctx, nil) }},
		{"Cluster.MappingUSB", func() (any, error) { return c.Cluster().MappingUSB(ctx, nil) }},
		{"Cluster.Metrics", func() (any, error) { return c.Cluster().Metrics(ctx) }},
		{"Cluster.MetricsExport", func() (any, error) { return c.Cluster().MetricsExport(ctx, nil) }},
		{"Cluster.MetricsServer", func() (any, error) { return c.Cluster().MetricsServer(ctx) }},
		{"Cluster.Multipath", func() (any, error) { return c.Cluster().Multipath(ctx) }},
		{"Cluster.MultipathOverrides", func() (any, error) { return c.Cluster().MultipathOverrides(ctx) }},
		{"Cluster.MultipathWWID", func() (any, error) { return c.Cluster().MultipathWWID(ctx) }},
		{"Notifications.Index", func() (any, error) { return c.Cluster().Notifications().Index(ctx) }},
		{"Notifications.Endpoints", func() (any, error) { return c.Cluster().Notifications().Endpoints(ctx) }},
		{"Notifications.EndpointsGotify", func() (any, error) { return c.Cluster().Notifications().EndpointsGotify(ctx) }},
		{"Notifications.EndpointsSendmail", func() (any, error) { return c.Cluster().Notifications().EndpointsSendmail(ctx) }},
		{"Notifications.EndpointsSMTP", func() (any, error) { return c.Cluster().Notifications().EndpointsSMTP(ctx) }},
		{"Notifications.EndpointsWebhook", func() (any, error) { return c.Cluster().Notifications().EndpointsWebhook(ctx) }},
		{"Notifications.MatcherFieldValues", func() (any, error) { return c.Cluster().Notifications().MatcherFieldValues(ctx) }},
		{"Notifications.MatcherFields", func() (any, error) { return c.Cluster().Notifications().MatcherFields(ctx) }},
		{"Notifications.Matchers", func() (any, error) { return c.Cluster().Notifications().Matchers(ctx) }},
		{"Notifications.Targets", func() (any, error) { return c.Cluster().Notifications().Targets(ctx) }},
		{"Cluster.Options", func() (any, error) { return c.Cluster().Options(ctx) }},
		{"Cluster.QEMU", func() (any, error) { return c.Cluster().QEMU(ctx) }},
		{"Cluster.QEMUCPUFlags", func() (any, error) { return c.Cluster().QEMUCPUFlags(ctx, nil) }},
		{"Cluster.QEMUCustomCPUModels", func() (any, error) { return c.Cluster().QEMUCustomCPUModels(ctx) }},
		{"Cluster.Replication", func() (any, error) { return c.Cluster().Replication(ctx) }},
		{"Cluster.Resources", func() (any, error) { return c.Cluster().Resources(ctx, nil) }},
		{"Cluster.SAN", func() (any, error) { return c.Cluster().SAN(ctx) }},
		{"Cluster.SANStatus", func() (any, error) { return c.Cluster().SANStatus(ctx) }},
		{"SDN.Index", func() (any, error) { return c.Cluster().SDN().Index(ctx) }},
		{"SDN.Controllers", func() (any, error) { return c.Cluster().SDN().Controllers(ctx, nil) }},
		{"SDN.DNS", func() (any, error) { return c.Cluster().SDN().DNS(ctx, nil) }},
		{"SDN.Fabrics", func() (any, error) { return c.Cluster().SDN().Fabrics(ctx) }},
		{"SDN.FabricsAll", func() (any, error) { return c.Cluster().SDN().FabricsAll(ctx, nil) }},
		{"SDN.FabricsFabric", func() (any, error) { return c.Cluster().SDN().FabricsFabric(ctx, nil) }},
		{"SDN.FabricsNode", func() (any, error) { return c.Cluster().SDN().FabricsNode(ctx, nil) }},
		{"SDN.IPAMs", func() (any, error) { return c.Cluster().SDN().IPAMs(ctx, nil) }},
		{"SDN.PrefixLists", func() (any, error) { return c.Cluster().SDN().PrefixLists(ctx, nil) }},
		{"SDN.RouteMaps", func() (any, error) { return c.Cluster().SDN().RouteMaps(ctx, nil) }},
		{"SDN.AllRouteMapEntries", func() (any, error) { return c.Cluster().SDN().AllRouteMapEntries(ctx, nil) }},
		{"SDN.VNets", func() (any, error) { return c.Cluster().SDN().VNets(ctx, nil) }},
		{"SDN.Zones", func() (any, error) { return c.Cluster().SDN().Zones(ctx, nil) }},
		{"Cluster.Status", func() (any, error) { return c.Cluster().Status(ctx) }},
		{"Cluster.Tasks", func() (any, error) { return c.Cluster().Tasks(ctx) }},
		{"Node.Index", func() (any, error) { return node.Index(ctx) }},
		{"Node.AccessLog", func() (any, error) { return node.AccessLog(ctx, nil) }},
		{"Node.AccessLogStats", func() (any, error) { return node.AccessLogStats(ctx, nil) }},
		{"Node.APT", func() (any, error) { return node.APT(ctx) }},
		{"Node.APTHistory", func() (any, error) { return node.APTHistory(ctx, nil) }},
		{"Node.APTRepositories", func() (any, error) { return node.APTRepositories(ctx) }},
		{"Node.APTVersions", func() (any, error) { return node.APTVersions(ctx) }},
		{"Node.Capabilities", func() (any, error) { return node.Capabilities(ctx) }},
		{"Node.CapabilitiesQEMU", func() (any, error) { return node.CapabilitiesQEMU(ctx) }},
		{"Node.CapabilitiesQEMUCPU", func() (any, error) { return node.CapabilitiesQEMUCPU(ctx, nil) }},
		{"Node.CapabilitiesQEMUCPUFlags", func() (any, error) { return node.CapabilitiesQEMUCPUFlags(ctx, nil) }},
		{"Node.CapabilitiesQEMUMachines", func() (any, error) { return node.CapabilitiesQEMUMachines(ctx, nil) }},
		{"Node.CapabilitiesQEMUMigration", func() (any, error) { return node.CapabilitiesQEMUMigration(ctx) }},
		{"Node.Certificates", func() (any, error) { return node.Certificates(ctx) }},
		{"Node.CertificatesACME", func() (any, error) { return node.CertificatesACME(ctx) }},
		{"Node.CertificatesInfo", func() (any, error) { return node.CertificatesInfo(ctx) }},
		{"Node.Config", func() (any, error) { return node.Config(ctx, nil) }},
		{"Node.Disks", func() (any, error) { return node.Disks(ctx) }},
		{"Node.DisksDirectory", func() (any, error) { return node.DisksDirectory(ctx) }},
		{"Node.DisksList", func() (any, error) { return node.DisksList(ctx, nil) }},
		{"Node.DisksLVM", func() (any, error) { return node.DisksLVM(ctx) }},
		{"Node.DisksLVMThin", func() (any, error) { return node.DisksLVMThin(ctx) }},
		{"Node.DisksZFS", func() (any, error) { return node.DisksZFS(ctx) }},
		{"Node.DNS", func() (any, error) { return node.DNS(ctx) }},
		{"NodeFirewall.Index", func() (any, error) { return node.Firewall().Index(ctx) }},
		{"NodeFirewall.Log", func() (any, error) { return node.Firewall().Log(ctx, nil) }},
		{"NodeFirewall.Options", func() (any, error) { return node.Firewall().Options(ctx) }},
		{"NodeFirewall.Rules", func() (any, error) { return node.Firewall().Rules(ctx) }},
		{"Node.Hardware", func() (any, error) { return node.Hardware(ctx) }},
		{"Node.HardwarePCI", func() (any, error) { return node.HardwarePCI(ctx, nil) }},
		{"Node.HardwareUSB", func() (any, error) { return node.HardwareUSB(ctx) }},
		{"Node.Hosts", func() (any, error) { return node.Hosts(ctx) }},
		{"Node.Netstat", func() (any, error) { return node.Netstat(ctx) }},
		{"Node.Network", func() (any, error) { return node.Network(ctx, nil) }},
		{"Node.Replication", func() (any, error) { return node.Replication(ctx, nil) }},
		{"Node.SAN", func() (any, error) { return node.SAN(ctx) }},
		{"Node.SANISCSI", func() (any, error) { return node.SANISCSI(ctx) }},
		{"Node.SANISCSIStatus", func() (any, error) { return node.SANISCSIStatus(ctx) }},
		{"Node.SANISCSITarget", func() (any, error) { return node.SANISCSITarget(ctx) }},
		{"Node.SANLUNs", func() (any, error) { return node.SANLUNs(ctx) }},
		{"Node.SANNVMeOF", func() (any, error) { return node.SANNVMeOF(ctx) }},
		{"Node.SANNVMeOFController", func() (any, error) { return node.SANNVMeOFController(ctx) }},
		{"Node.SANNVMeOFStatus", func() (any, error) { return node.SANNVMeOFStatus(ctx) }},
		{"Node.Scan", func() (any, error) { return node.Scan(ctx) }},
		{"Node.ScanLVM", func() (any, error) { return node.ScanLVM(ctx) }},
		{"Node.ScanZFS", func() (any, error) { return node.ScanZFS(ctx) }},
		{"NodeSDN.Index", func() (any, error) { return node.SDN().Index(ctx) }},
		{"NodeSDN.Zones", func() (any, error) { return node.SDN().Zones(ctx) }},
		{"Node.Services", func() (any, error) { return node.Services(ctx) }},
		{"Node.Service", func() (any, error) { return node.Service(ctx, "pveproxy") }},
		{"Node.ServicesState", func() (any, error) { return node.ServicesState(ctx, "pveproxy") }},
		{"Node.Status", func() (any, error) { return node.Status(ctx) }},
		{"Node.Storages", func() (any, error) { return node.Storages(ctx, nil) }},
		{"NodeStorage.Index", func() (any, error) { return node.Storage("local").Index(ctx) }},
		{"NodeStorage.Content", func() (any, error) { return node.Storage("local").Content(ctx, nil) }},
		{"NodeStorage.Status", func() (any, error) { return node.Storage("local").Status(ctx) }},
		{"Node.Syslog", func() (any, error) { return node.Syslog(ctx, nil) }},
		{"Node.Tasks", func() (any, error) { return node.Tasks(ctx, nil) }},
		{"Node.Time", func() (any, error) { return node.Time(ctx) }},
		{"Node.Version", func() (any, error) { return node.Version(ctx) }},
		{"Node.VZDumpDefaults", func() (any, error) { return node.VZDumpDefaults(ctx, nil) }},
		{"Plugins.Index", func() (any, error) { return c.Plugins().Index(ctx) }},
		{"Plugins.Storages", func() (any, error) { return c.Plugins().Storages(ctx) }},
		{"Plugins.StoragePlugin", func() (any, error) { return c.Plugins().StoragePlugin(ctx, nil) }},
		{"Pools.List", func() (any, error) { return c.Pools().List(ctx, nil) }},
		{"Storage.List", func() (any, error) { return c.Storage().List(ctx, nil) }},
		{"Storage.Config", func() (any, error) { return c.Storage().Config(ctx, "local") }},
	}
}

func quorumReads(ctx context.Context, c *pve.Client, _ pve.Node) []readCall {
	return []readCall{
		{"Cluster.ConfigNodes", func() (any, error) { return c.Cluster().ConfigNodes(ctx) }},
		{"Cluster.ConfigTotem", func() (any, error) { return c.Cluster().ConfigTotem(ctx) }},
	}
}

func cephReads(ctx context.Context, c *pve.Client, node pve.Node) []readCall {
	return []readCall{
		{"ClusterCeph.Index", func() (any, error) { return c.Cluster().Ceph().Index(ctx) }},
		{"ClusterCeph.Flags", func() (any, error) { return c.Cluster().Ceph().Flags(ctx) }},
		{"ClusterCeph.HealthMute", func() (any, error) { return c.Cluster().Ceph().HealthMute(ctx) }},
		{"ClusterCeph.Metadata", func() (any, error) { return c.Cluster().Ceph().Metadata(ctx, nil) }},
		{"ClusterCeph.Status", func() (any, error) { return c.Cluster().Ceph().Status(ctx) }},
		{"NodeCeph.Index", func() (any, error) { return node.Ceph().Index(ctx) }},
		{"NodeCeph.Cfg", func() (any, error) { return node.Ceph().Cfg(ctx) }},
		{"NodeCeph.CfgDB", func() (any, error) { return node.Ceph().CfgDB(ctx) }},
		{"NodeCeph.CfgRaw", func() (any, error) { return node.Ceph().CfgRaw(ctx) }},
		{"NodeCeph.Crush", func() (any, error) { return node.Ceph().Crush(ctx) }},
		{"NodeCeph.FS", func() (any, error) { return node.Ceph().FS(ctx) }},
		{"NodeCeph.Log", func() (any, error) { return node.Ceph().Log(ctx, nil) }},
		{"NodeCeph.MDS", func() (any, error) { return node.Ceph().MDS(ctx) }},
		{"NodeCeph.Mgr", func() (any, error) { return node.Ceph().Mgr(ctx) }},
		{"NodeCeph.Mon", func() (any, error) { return node.Ceph().Mon(ctx) }},
		{"NodeCeph.OSD", func() (any, error) { return node.Ceph().OSD(ctx) }},
		{"NodeCeph.OSDByOSDID", func() (any, error) { return node.Ceph().OSDByOSDID(ctx, 0) }},
		{"NodeCeph.OSDLvInfo", func() (any, error) { return node.Ceph().OSDLvInfo(ctx, 0, nil) }},
		{"NodeCeph.OSDMetadata", func() (any, error) { return node.Ceph().OSDMetadata(ctx, 0) }},
		{"NodeCeph.Rules", func() (any, error) { return node.Ceph().Rules(ctx) }},
		{"NodeCeph.Status", func() (any, error) { return node.Ceph().Status(ctx) }},
	}
}

func vmReads(ctx context.Context, _ *pve.Client, node pve.Node) []readCall {
	return []readCall{
		{"VM.Index", func() (any, error) { return node.VM(vmID).Index(ctx) }},
		{"GuestAgent.Index", func() (any, error) { return node.VM(vmID).Agent().Index(ctx) }},
		{"VM.CloudInit", func() (any, error) { return node.VM(vmID).CloudInit(ctx) }},
		{"VMFirewall.Index", func() (any, error) { return node.VM(vmID).Firewall().Index(ctx) }},
		{"VMFirewall.Aliases", func() (any, error) { return node.VM(vmID).Firewall().Aliases(ctx) }},
		{"VMFirewall.IPSet", func() (any, error) { return node.VM(vmID).Firewall().IPSet(ctx) }},
		{"VMFirewall.Log", func() (any, error) { return node.VM(vmID).Firewall().Log(ctx, nil) }},
		{"VMFirewall.Options", func() (any, error) { return node.VM(vmID).Firewall().Options(ctx) }},
		{"VMFirewall.Refs", func() (any, error) { return node.VM(vmID).Firewall().Refs(ctx, nil) }},
		{"VMFirewall.Rules", func() (any, error) { return node.VM(vmID).Firewall().Rules(ctx) }},
		{"VM.Pending", func() (any, error) { return node.VM(vmID).Pending(ctx) }},
		{"VM.StatusIndex", func() (any, error) { return node.VM(vmID).StatusIndex(ctx) }},
	}
}

func containerReads(ctx context.Context, _ *pve.Client, node pve.Node) []readCall {
	return []readCall{
		{"Container.Index", func() (any, error) { return node.Container(ctID).Index(ctx) }},
		{"ContainerFirewall.Index", func() (any, error) { return node.Container(ctID).Firewall().Index(ctx) }},
		{"ContainerFirewall.Aliases", func() (any, error) { return node.Container(ctID).Firewall().Aliases(ctx) }},
		{"ContainerFirewall.IPSet", func() (any, error) { return node.Container(ctID).Firewall().IPSet(ctx) }},
		{"ContainerFirewall.Log", func() (any, error) { return node.Container(ctID).Firewall().Log(ctx, nil) }},
		{"ContainerFirewall.Options", func() (any, error) { return node.Container(ctID).Firewall().Options(ctx) }},
		{"ContainerFirewall.Refs", func() (any, error) { return node.Container(ctID).Firewall().Refs(ctx, nil) }},
		{"ContainerFirewall.Rules", func() (any, error) { return node.Container(ctID).Firewall().Rules(ctx) }},
		{"Container.Pending", func() (any, error) { return node.Container(ctID).Pending(ctx) }},
		{"Container.StatusIndex", func() (any, error) { return node.Container(ctID).StatusIndex(ctx) }},
	}
}
