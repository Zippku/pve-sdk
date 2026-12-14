//go:build linux && amd64

package main

import (
	"context"
	"crypto/rand"
	"io"
	"strings"

	pve "github.com/Zippku/pve-sdk"
)

func hostSettings(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	cluster := c.Cluster()
	access := c.Access()
	if err := node.UpdateConfig(ctx, &pve.NodeUpdateConfigParams{Description: new("isolated"), WakeOnLAN: new("52:54:00:73:00:01")}); err != nil {
		return err
	}
	if err := node.UpdateDNS(ctx, pve.NodeUpdateDNSParams{Search: "lab.invalid", DNS1: new("10.73.0.3")}); err != nil {
		return err
	}
	if err := node.UpdateTime(ctx, pve.NodeUpdateTimeParams{Timezone: "UTC"}); err != nil {
		return err
	}
	if _, err := node.Execute(ctx, pve.NodeExecuteParams{Commands: "[{\"method\":\"GET\",\"path\":\"status\"}]"}); err != nil {
		return err
	}
	if v, err := node.HardwarePCIByPCIIDOrMapping(ctx, "0000:00:00.0"); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("Node.HardwarePCIByPCIIDOrMapping result mismatch")
	}
	if _, err := node.HardwarePCIMdev(ctx, "0000:00:00.0"); err != nil {
		return err
	}
	hosts, err := node.Hosts(ctx)
	if err != nil {
		return err
	}
	if err := node.WriteHosts(ctx, pve.NodeWriteHostsParams{Data: hosts.Data, Digest: hosts.Digest}); err != nil {
		return err
	}
	if err := cluster.UpdateOptions(ctx, &pve.ClusterUpdateOptionsParams{Description: new("Lab cluster")}); err != nil {
		return err
	}
	if _, err := cluster.ConfigQDevice(ctx); err != nil {
		return err
	}
	if err := access.Ticket(ctx); err != nil {
		return err
	}
	if _, err := node.Subscription(ctx); err != nil {
		return err
	}
	if v, err := node.Report(ctx); err != nil {
		return err
	} else if len(v) == 0 {
		return failure("Node.Report result mismatch")
	}
	stream, err := node.Journal(ctx, &pve.NodeJournalParams{LastEntries: new(int64(2))})
	if err != nil {
		return err
	}
	defer stream.Close()
	if n, err := io.Copy(io.Discard, io.LimitReader(stream, 1<<20)); err != nil {
		return err
	} else if n == 0 {
		return failure("empty journal")
	}
	if err := node.CreateInterface(ctx, pve.NodeCreateInterfaceParams{Type: "bridge", Iface: "vmbr73"}); err != nil {
		return err
	}
	if err := node.UpdateInterface(ctx, "vmbr73", pve.NodeUpdateInterfaceParams{Type: "bridge", Comments: new("isolated")}); err != nil {
		return err
	}
	if err := node.RevertNetwork(ctx); err != nil {
		return err
	}
	return nil
}

func hostServices(ctx context.Context, l *lab) error {
	node := l.node()
	if err := l.worker(ctx, "Node.ServicesStop", func() (string, error) { return node.ServicesStop(ctx, "postfix") }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.ServicesStart", func() (string, error) { return node.ServicesStart(ctx, "postfix") }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.ServicesRestart", func() (string, error) { return node.ServicesRestart(ctx, "postfix") }); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.ServicesReload", func() (string, error) { return node.ServicesReload(ctx, "postfix") }); err != nil {
		return err
	}
	state, err := node.ServicesState(ctx, "postfix")
	if err != nil {
		return err
	}
	if state.ActiveState != "active" {
		return failure("postfix not active")
	}
	return nil
}

func notificationSettings(ctx context.Context, l *lab) error {
	c := l.client
	notifications := c.Cluster().Notifications()
	cluster := c.Cluster()
	if err := notifications.CreateEndpointsGotify(ctx, pve.NotificationsCreateEndpointsGotifyParams{Name: "labgotify", Disable: new(true), Server: "https://notify.lab.invalid", Token: rand.Text()}); err != nil {
		return err
	}
	if err := notifications.UpdateEndpointsGotifyByName(ctx, "labgotify", &pve.NotificationsUpdateEndpointsGotifyByNameParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := notifications.EndpointsGotifyByName(ctx, "labgotify"); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Notifications.EndpointsGotifyByName result mismatch")
	}
	if err := notifications.DeleteEndpointsGotifyByName(ctx, "labgotify"); err != nil {
		return err
	}
	if err := notifications.CreateEndpointsSMTP(ctx, pve.NotificationsCreateEndpointsSMTPParams{Name: "labsmtp", Disable: new(true), Server: "smtp.lab.invalid", FromAddress: "sender@lab.invalid", Mailto: []string{"user@lab.invalid"}}); err != nil {
		return err
	}
	if err := notifications.UpdateEndpointsSMTPByName(ctx, "labsmtp", &pve.NotificationsUpdateEndpointsSMTPByNameParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := notifications.EndpointsSMTPByName(ctx, "labsmtp"); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Notifications.EndpointsSMTPByName result mismatch")
	}
	if err := notifications.DeleteEndpointsSMTPByName(ctx, "labsmtp"); err != nil {
		return err
	}
	if err := notifications.CreateEndpointsWebhook(ctx, pve.NotificationsCreateEndpointsWebhookParams{Name: "labwebhook", Disable: new(true), URL: "https://notify.lab.invalid", Method: "post"}); err != nil {
		return err
	}
	if err := notifications.UpdateEndpointsWebhookByName(ctx, "labwebhook", &pve.NotificationsUpdateEndpointsWebhookByNameParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := notifications.EndpointsWebhookByName(ctx, "labwebhook"); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Notifications.EndpointsWebhookByName result mismatch")
	}
	if err := notifications.DeleteEndpointsWebhookByName(ctx, "labwebhook"); err != nil {
		return err
	}
	if err := notifications.CreateMatcher(ctx, pve.NotificationsCreateMatcherParams{Name: "labmatcher", Disable: new(true), Target: []string{"mail-to-root"}}); err != nil {
		return err
	}
	if err := notifications.UpdateMatcher(ctx, "labmatcher", &pve.NotificationsUpdateMatcherParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := notifications.Matcher(ctx, "labmatcher", nil); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Notifications.Matcher result mismatch")
	}
	if err := notifications.DeleteMatcher(ctx, "labmatcher"); err != nil {
		return err
	}
	if err := notifications.TargetsTest(ctx, "mail-to-root"); err != nil {
		return err
	}
	if err := cluster.CreateMetricsServerByID(ctx, "labgraph", pve.ClusterCreateMetricsServerByIDParams{Port: 2003, Server: "127.0.0.1", Type: "graphite", Disable: new(true)}); err != nil {
		return err
	}
	if err := cluster.UpdateMetricsServerByID(ctx, "labgraph", pve.ClusterUpdateMetricsServerByIDParams{Port: 2004, Server: "127.0.0.1", Disable: new(true)}); err != nil {
		return err
	}
	if _, err := cluster.MetricsServerByID(ctx, "labgraph"); err != nil {
		return err
	}
	if err := cluster.DeleteMetricsServerByID(ctx, "labgraph"); err != nil {
		return err
	}
	return nil
}

func scheduling(ctx context.Context, l *lab) error {
	c := l.client
	cluster := c.Cluster()
	access := c.Access()
	if err := cluster.CreateQEMUCustomCPUModel(ctx, pve.ClusterCreateQEMUCustomCPUModelParams{CPUType: "sdkcpu", ReportedModel: "kvm64"}); err != nil {
		return err
	}
	if err := cluster.UpdateQEMUCustomCPUModel(ctx, "sdkcpu", &pve.ClusterUpdateQEMUCustomCPUModelParams{ReportedModel: new("qemu64")}); err != nil {
		return err
	}
	if v, err := cluster.QEMUCustomCPUModel(ctx, "sdkcpu"); err != nil {
		return err
	} else if v.ReportedModel == nil || *v.ReportedModel != "qemu64" {
		return failure("Cluster.QEMUCustomCPUModel result mismatch")
	}
	if err := cluster.DeleteQEMUCustomCPUModel(ctx, "sdkcpu"); err != nil {
		return err
	}
	if err := cluster.CreateBackup(ctx, &pve.ClusterCreateBackupParams{ID: new("sdkbackup"), Schedule: new("03:00"), Enabled: new(false), Storage: new("local"), VMID: new("8101")}); err != nil {
		return err
	}
	if err := cluster.UpdateBackupByID(ctx, "sdkbackup", &pve.ClusterUpdateBackupByIDParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := cluster.BackupByID(ctx, "sdkbackup"); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Cluster.BackupByID result mismatch")
	}
	if _, err := cluster.BackupIncludedVolumes(ctx, "sdkbackup"); err != nil {
		return err
	}
	if err := cluster.DeleteBackupByID(ctx, "sdkbackup"); err != nil {
		return err
	}
	if v, err := cluster.JobsScheduleAnalyze(ctx, pve.ClusterJobsScheduleAnalyzeParams{Schedule: "03:00", Iterations: new(int64(3))}); err != nil {
		return err
	} else if len(v) != 3 {
		return failure("Cluster.JobsScheduleAnalyze result mismatch")
	}
	if err := access.CreateDomain(ctx, pve.AccessCreateDomainParams{Realm: "labldap", Type: "ldap", BaseDn: new("dc=lab,dc=invalid"), Server1: new("127.0.0.1"), UserAttr: new("uid"), CheckConnection: new(false)}); err != nil {
		return err
	}
	if err := access.UpdateDomain(ctx, "labldap", &pve.AccessUpdateDomainParams{Comment: new("verified")}); err != nil {
		return err
	}
	if _, err := access.Domain(ctx, "labldap"); err != nil {
		return err
	}
	if err := cluster.CreateJobsRealmSyncByID(ctx, "labsync", pve.ClusterCreateJobsRealmSyncByIDParams{Schedule: "04:00", Enabled: new(false), Realm: new("labldap"), Scope: new("users")}); err != nil {
		return err
	}
	if err := cluster.UpdateJobsRealmSyncByID(ctx, "labsync", pve.ClusterUpdateJobsRealmSyncByIDParams{Schedule: "05:00"}); err != nil {
		return err
	}
	if _, err := cluster.JobsRealmSyncByID(ctx, "labsync"); err != nil {
		return err
	}
	if err := cluster.DeleteJobsRealmSyncByID(ctx, "labsync"); err != nil {
		return err
	}
	if err := l.worker(ctx, "Access.DomainsSync", func() (string, error) {
		return access.DomainsSync(ctx, "labldap", &pve.AccessDomainsSyncParams{DryRun: new(true), Scope: new("users")})
	}); err != nil {
		return err
	}
	if err := access.DeleteDomain(ctx, "labldap"); err != nil {
		return err
	}
	return nil
}

func mappings(ctx context.Context, l *lab) error {
	c := l.client
	cluster := c.Cluster()
	pools := c.Pools()
	plugins := c.Plugins()
	if err := cluster.CreateMappingDir(ctx, pve.ClusterCreateMappingDirParams{ID: "labdir", Map: []string{"node=pve1,path=/var/tmp"}}); err != nil {
		return err
	}
	if err := cluster.UpdateMappingDirByID(ctx, "labdir", &pve.ClusterUpdateMappingDirByIDParams{Description: new("verified"), Map: []string{"node=pve1,path=/var/tmp"}}); err != nil {
		return err
	}
	if _, err := cluster.MappingDirByID(ctx, "labdir"); err != nil {
		return err
	}
	if err := cluster.DeleteMappingDirByID(ctx, "labdir"); err != nil {
		return err
	}
	if err := cluster.CreateMappingPCI(ctx, pve.ClusterCreateMappingPCIParams{ID: "labpci", Map: []string{"node=pve1,path=0000:00:00.0,id=8086:29c0"}}); err != nil {
		return err
	}
	if err := cluster.UpdateMappingPCIByID(ctx, "labpci", &pve.ClusterUpdateMappingPCIByIDParams{Description: new("verified"), Map: []string{"node=pve1,path=0000:00:00.0,id=8086:29c0"}}); err != nil {
		return err
	}
	if _, err := cluster.MappingPCIByID(ctx, "labpci"); err != nil {
		return err
	}
	if err := cluster.DeleteMappingPCIByID(ctx, "labpci"); err != nil {
		return err
	}
	if err := cluster.CreateMappingUSB(ctx, pve.ClusterCreateMappingUSBParams{ID: "labusb", Map: []string{"node=pve1,id=1d6b:0002"}}); err != nil {
		return err
	}
	if err := cluster.UpdateMappingUSBByID(ctx, "labusb", pve.ClusterUpdateMappingUSBByIDParams{Description: new("verified"), Map: []string{"node=pve1,id=1d6b:0002"}}); err != nil {
		return err
	}
	if _, err := cluster.MappingUSBByID(ctx, "labusb"); err != nil {
		return err
	}
	if err := cluster.DeleteMappingUSBByID(ctx, "labusb"); err != nil {
		return err
	}
	if err := cluster.UpdateMultipathOverrides(ctx, &pve.ClusterUpdateMultipathOverridesParams{Overrides: new("")}); err != nil {
		return err
	}
	if err := cluster.CreateMultipathWWID(ctx, pve.ClusterCreateMultipathWWIDParams{WWID: "36001405aabbccddeeff0011223344556", Alias: new("labpath")}); err != nil {
		return err
	}
	if err := cluster.UpdateMultipathWWIDByWWID(ctx, "36001405aabbccddeeff0011223344556", &pve.ClusterUpdateMultipathWWIDByWWIDParams{Alias: new("labpath2")}); err != nil {
		return err
	}
	if v, err := cluster.MultipathWWIDByWWID(ctx, "36001405aabbccddeeff0011223344556"); err != nil {
		return err
	} else if v.Alias == nil || *v.Alias != "labpath2" {
		return failure("Cluster.MultipathWWIDByWWID result mismatch")
	}
	if err := cluster.DeleteMultipathWWIDByWWID(ctx, "36001405aabbccddeeff0011223344556", nil); err != nil {
		return err
	}
	if err := pools.Create(ctx, pve.PoolsCreateParams{PoolID: "labteam"}); err != nil {
		return err
	}
	if err := pools.UpdateByPoolID(ctx, "labteam", &pve.PoolsUpdateByPoolIDParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := pools.ByPoolID(ctx, "labteam", nil); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("Pools.ByPoolID result mismatch")
	}
	if err := pools.DeleteByPoolID(ctx, "labteam"); err != nil {
		return err
	}
	if _, err := plugins.StoragePluginByType(ctx, "dir"); err != nil {
		return err
	}
	return nil
}

func firewallRules(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	clusterFirewall := c.Cluster().Firewall()
	nodeFirewall := node.Firewall()
	vmFirewall := node.VM(vmID).Firewall()
	containerFirewall := node.Container(ctID).Firewall()
	if err := clusterFirewall.UpdateOptions(ctx, &pve.ClusterFirewallUpdateOptionsParams{Enable: new(int64(0))}); err != nil {
		return err
	}
	if err := clusterFirewall.CreateRule(ctx, pve.ClusterFirewallCreateRuleParams{Action: "ACCEPT", Type: "in", Source: new("192.0.2.0/24")}); err != nil {
		return err
	}
	if err := clusterFirewall.UpdateRule(ctx, 0, &pve.ClusterFirewallUpdateRuleParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := clusterFirewall.Rule(ctx, 0); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("ClusterFirewall.Rule result mismatch")
	}
	if err := clusterFirewall.DeleteRule(ctx, 0, nil); err != nil {
		return err
	}
	if err := nodeFirewall.UpdateOptions(ctx, &pve.NodeFirewallUpdateOptionsParams{Enable: new(false)}); err != nil {
		return err
	}
	if err := nodeFirewall.CreateRule(ctx, pve.NodeFirewallCreateRuleParams{Action: "ACCEPT", Type: "in", Source: new("192.0.2.0/24")}); err != nil {
		return err
	}
	if err := nodeFirewall.UpdateRule(ctx, 0, &pve.NodeFirewallUpdateRuleParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := nodeFirewall.Rule(ctx, 0); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("NodeFirewall.Rule result mismatch")
	}
	if err := nodeFirewall.DeleteRule(ctx, 0, nil); err != nil {
		return err
	}
	if err := vmFirewall.CreateAlias(ctx, pve.VMFirewallCreateAliasParams{Name: "probe", CIDR: "192.0.2.0/24"}); err != nil {
		return err
	}
	if err := vmFirewall.UpdateAlias(ctx, "probe", &pve.VMFirewallUpdateAliasParams{Comment: new("verified")}); err != nil {
		return err
	}
	if _, err := vmFirewall.Alias(ctx, "probe"); err != nil {
		return err
	}
	if err := vmFirewall.DeleteAlias(ctx, "probe", nil); err != nil {
		return err
	}
	if err := vmFirewall.CreateIPSet(ctx, pve.VMFirewallCreateIPSetParams{Name: "probe"}); err != nil {
		return err
	}
	if err := vmFirewall.AddIPSetEntry(ctx, "probe", pve.VMFirewallAddIPSetEntryParams{CIDR: "192.0.2.0/24"}); err != nil {
		return err
	}
	if err := vmFirewall.UpdateIPSetEntry(ctx, "probe", "192.0.2.0/24", &pve.VMFirewallUpdateIPSetEntryParams{Comment: new("verified")}); err != nil {
		return err
	}
	if _, err := vmFirewall.IPSetEntries(ctx, "probe"); err != nil {
		return err
	}
	if _, err := vmFirewall.IPSetEntry(ctx, "probe", "192.0.2.0/24"); err != nil {
		return err
	}
	if err := vmFirewall.DeleteIPSetEntry(ctx, "probe", "192.0.2.0/24", nil); err != nil {
		return err
	}
	if err := vmFirewall.DeleteIPSet(ctx, "probe", nil); err != nil {
		return err
	}
	if err := containerFirewall.CreateAlias(ctx, pve.ContainerFirewallCreateAliasParams{Name: "probe", CIDR: "192.0.2.0/24"}); err != nil {
		return err
	}
	if err := containerFirewall.UpdateAlias(ctx, "probe", &pve.ContainerFirewallUpdateAliasParams{Comment: new("verified")}); err != nil {
		return err
	}
	if _, err := containerFirewall.Alias(ctx, "probe"); err != nil {
		return err
	}
	if err := containerFirewall.DeleteAlias(ctx, "probe", nil); err != nil {
		return err
	}
	if err := containerFirewall.CreateIPSet(ctx, pve.ContainerFirewallCreateIPSetParams{Name: "probe"}); err != nil {
		return err
	}
	if err := containerFirewall.AddIPSetEntry(ctx, "probe", pve.ContainerFirewallAddIPSetEntryParams{CIDR: "192.0.2.0/24"}); err != nil {
		return err
	}
	if err := containerFirewall.UpdateIPSetEntry(ctx, "probe", "192.0.2.0/24", &pve.ContainerFirewallUpdateIPSetEntryParams{Comment: new("verified")}); err != nil {
		return err
	}
	if _, err := containerFirewall.IPSetEntries(ctx, "probe"); err != nil {
		return err
	}
	if _, err := containerFirewall.IPSetEntry(ctx, "probe", "192.0.2.0/24"); err != nil {
		return err
	}
	if err := containerFirewall.DeleteIPSetEntry(ctx, "probe", "192.0.2.0/24", nil); err != nil {
		return err
	}
	if err := containerFirewall.DeleteIPSet(ctx, "probe", nil); err != nil {
		return err
	}
	if err := containerFirewall.UpdateOptions(ctx, &pve.ContainerFirewallUpdateOptionsParams{Enable: new(false)}); err != nil {
		return err
	}
	if err := containerFirewall.CreateRule(ctx, pve.ContainerFirewallCreateRuleParams{Action: "ACCEPT", Type: "in", Source: new("192.0.2.0/24")}); err != nil {
		return err
	}
	if err := containerFirewall.UpdateRule(ctx, 0, &pve.ContainerFirewallUpdateRuleParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := containerFirewall.Rule(ctx, 0); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("ContainerFirewall.Rule result mismatch")
	}
	if err := containerFirewall.DeleteRule(ctx, 0, nil); err != nil {
		return err
	}
	return nil
}

func virtualNetworks(ctx context.Context, l *lab) error {
	c := l.client
	sdn := c.Cluster().SDN()
	if err := sdn.CreatePrefixList(ctx, pve.SDNCreatePrefixListParams{ID: "labpre"}); err != nil {
		return err
	}
	if err := sdn.UpdatePrefixList(ctx, "labpre", &pve.SDNUpdatePrefixListParams{Entries: []string{"seq=20,action=permit,prefix=203.0.113.0/24"}}); err != nil {
		return err
	}
	if _, err := sdn.PrefixList(ctx, "labpre"); err != nil {
		return err
	}
	if err := sdn.CreatePrefixListEntry(ctx, "labpre", pve.SDNCreatePrefixListEntryParams{Seq: new(int64(10)), Prefix: "192.0.2.0/24", Action: "permit"}); err != nil {
		return err
	}
	if _, err := sdn.PrefixListEntries(ctx, "labpre"); err != nil {
		return err
	}
	if err := sdn.UpdatePrefixListEntry(ctx, "labpre", 10, &pve.SDNUpdatePrefixListEntryParams{Action: new("deny")}); err != nil {
		return err
	}
	if _, err := sdn.PrefixListEntry(ctx, "labpre", 10); err != nil {
		return err
	}
	if err := sdn.DeletePrefixListEntry(ctx, "labpre", 10, nil); err != nil {
		return err
	}
	if err := sdn.DeletePrefixList(ctx, "labpre", nil); err != nil {
		return err
	}
	if err := sdn.CreateRouteMapEntry(ctx, pve.SDNCreateRouteMapEntryParams{RouteMapID: "labroute", Order: int64(10), Action: "permit"}); err != nil {
		return err
	}
	if err := sdn.UpdateRouteMapEntry(ctx, "labroute", 10, &pve.SDNUpdateRouteMapEntryParams{Action: new("deny")}); err != nil {
		return err
	}
	if _, err := sdn.RouteMapEntries(ctx, "labroute", nil); err != nil {
		return err
	}
	if _, err := sdn.RouteMapEntry(ctx, "labroute", 10); err != nil {
		return err
	}
	if err := sdn.DeleteRouteMapEntry(ctx, "labroute", 10, nil); err != nil {
		return err
	}
	if err := sdn.CreateController(ctx, pve.SDNCreateControllerParams{Controller: "labctrl", Type: "evpn", Asn: new(int64(64515)), Peers: new("192.0.2.5")}); err != nil {
		return err
	}
	if err := sdn.UpdateController(ctx, "labctrl", &pve.SDNUpdateControllerParams{Peers: new("192.0.2.6")}); err != nil {
		return err
	}
	if _, err := sdn.Controller(ctx, "labctrl", nil); err != nil {
		return err
	}
	if err := sdn.DeleteController(ctx, "labctrl", nil); err != nil {
		return err
	}
	if err := sdn.CreateIPAM(ctx, pve.SDNCreateIPAMParams{IPAM: "labip", Type: "pve"}); err != nil {
		return err
	}
	if err := sdn.UpdateIPAM(ctx, "labip", nil); err != nil {
		return err
	}
	if _, err := sdn.IPAM(ctx, "labip"); err != nil {
		return err
	}
	if err := sdn.DeleteIPAM(ctx, "labip", nil); err != nil {
		return err
	}
	key, err := l.nodes[0].ssh(ctx, "sed -n 's/^api-key=//p' /etc/powerdns/pdns.d/lab.conf")
	if err != nil {
		return err
	}
	if err := sdn.CreateDNS(ctx, pve.SDNCreateDNSParams{DNS: "labdns", Type: "powerdns", URL: "http://127.0.0.1:8081/api/v1/servers/localhost", Key: strings.TrimSpace(string(key))}); err != nil {
		return err
	}
	if err := sdn.UpdateDNSProvider(ctx, "labdns", &pve.SDNUpdateDNSProviderParams{Ttl: new(int64(120))}); err != nil {
		return err
	}
	if _, err := sdn.DNSProvider(ctx, "labdns"); err != nil {
		return err
	}
	if err := sdn.DeleteDNSProvider(ctx, "labdns", nil); err != nil {
		return err
	}
	return nil
}

func localSubnet(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	sdn := c.Cluster().SDN()
	nodeSDN := node.SDN()
	if err := sdn.CreateZone(ctx, pve.SDNCreateZoneParams{Type: "simple", Zone: "sdkzone", IPAM: new("pve"), DHCP: new("dnsmasq")}); err != nil {
		return err
	}
	if err := sdn.UpdateZone(ctx, "sdkzone", &pve.SDNUpdateZoneParams{MTU: new(int64(1450))}); err != nil {
		return err
	}
	if err := sdn.CreateVNet(ctx, pve.SDNCreateVNetParams{VNet: "sdknet", Zone: "sdkzone"}); err != nil {
		return err
	}
	if err := sdn.UpdateVNet(ctx, "sdknet", &pve.SDNUpdateVNetParams{Alias: new("sdknet")}); err != nil {
		return err
	}
	if err := sdn.CreateVNetsSubnet(ctx, "sdknet", pve.SDNCreateVNetsSubnetParams{Type: "subnet", Subnet: "192.0.2.0/24", Gateway: new("192.0.2.1"), DHCPRange: []string{"start-address=192.0.2.32,end-address=192.0.2.64"}}); err != nil {
		return err
	}
	if _, err := sdn.VNetsSubnets(ctx, "sdknet", nil); err != nil {
		return err
	}
	if err := sdn.UpdateVNetsSubnet(ctx, "sdknet", "sdkzone-192.0.2.0-24", &pve.SDNUpdateVNetsSubnetParams{Gateway: new("192.0.2.2")}); err != nil {
		return err
	}
	if _, err := sdn.VNetsSubnet(ctx, "sdknet", "sdkzone-192.0.2.0-24", nil); err != nil {
		return err
	}
	if _, err := sdn.DryRun(ctx, pve.SDNDryRunParams{Node: "pve1"}); err != nil {
		return err
	}
	if err := l.worker(ctx, "SDN.Apply", func() (string, error) { return sdn.Apply(ctx, nil) }); err != nil {
		return err
	}
	if _, err := sdn.VNetsFirewall(ctx, "sdknet"); err != nil {
		return err
	}
	if _, err := sdn.VNetsFirewallRules(ctx, "sdknet"); err != nil {
		return err
	}
	if _, err := sdn.VNetsFirewallOptions(ctx, "sdknet"); err != nil {
		return err
	}
	if err := sdn.UpdateVNetsFirewallOptions(ctx, "sdknet", &pve.SDNUpdateVNetsFirewallOptionsParams{Enable: new(false)}); err != nil {
		return err
	}
	if err := sdn.CreateVNetsFirewallRule(ctx, "sdknet", pve.SDNCreateVNetsFirewallRuleParams{Action: "ACCEPT", Type: "forward", Source: new("192.0.2.0/24")}); err != nil {
		return err
	}
	if err := sdn.UpdateVNetsFirewallRule(ctx, "sdknet", 0, &pve.SDNUpdateVNetsFirewallRuleParams{Comment: new("verified")}); err != nil {
		return err
	}
	if v, err := sdn.VNetsFirewallRule(ctx, "sdknet", 0); err != nil {
		return err
	} else if v.Comment == nil || *v.Comment != "verified" {
		return failure("SDN.VNetsFirewallRule result mismatch")
	}
	if err := sdn.DeleteVNetsFirewallRule(ctx, "sdknet", 0, nil); err != nil {
		return err
	}
	if err := sdn.CreateVNetIP(ctx, "sdknet", pve.SDNCreateVNetIPParams{IP: "192.0.2.21", MAC: new("52:54:00:77:10:10"), Zone: new("sdkzone")}); err != nil {
		return err
	}
	if err := sdn.UpdateVNetIP(ctx, "sdknet", pve.SDNUpdateVNetIPParams{IP: "192.0.2.22", MAC: new("52:54:00:77:10:10"), Zone: new("sdkzone"), VMID: new(8101)}); err != nil {
		return err
	}
	if _, err := sdn.IPAMsStatus(ctx, "pve"); err != nil {
		return err
	}
	if err := sdn.DeleteVNetIP(ctx, "sdknet", pve.SDNDeleteVNetIPParams{IP: "192.0.2.22", Zone: new("sdkzone")}); err != nil {
		return err
	}
	if _, err := nodeSDN.Zone(ctx, "sdkzone"); err != nil {
		return err
	}
	if _, err := nodeSDN.ZonesContent(ctx, "sdkzone"); err != nil {
		return err
	}
	if _, err := nodeSDN.ZonesBridges(ctx, "sdkzone"); err != nil {
		return err
	}
	if _, err := nodeSDN.VNet(ctx, "sdknet"); err != nil {
		return err
	}
	if err := sdn.DeleteVNetsSubnet(ctx, "sdknet", "sdkzone-192.0.2.0-24", nil); err != nil {
		return err
	}
	if err := sdn.DeleteVNet(ctx, "sdknet", nil); err != nil {
		return err
	}
	if err := sdn.DeleteZone(ctx, "sdkzone", nil); err != nil {
		return err
	}
	if err := l.worker(ctx, "SDN.Apply", func() (string, error) { return sdn.Apply(ctx, nil) }); err != nil {
		return err
	}
	return nil
}

func evpn(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	sdn := c.Cluster().SDN()
	nodeSDN := node.SDN()
	if err := sdn.CreateController(ctx, pve.SDNCreateControllerParams{Controller: "ctrl1", Type: "evpn", Asn: new(int64(64515)), Peers: new("10.73.0.11,10.73.0.12,10.73.0.13")}); err != nil {
		return err
	}
	if err := sdn.CreateZone(ctx, pve.SDNCreateZoneParams{Zone: "labevpn", Type: "evpn", Controller: new("ctrl1"), VRFVxlan: new(int64(10401))}); err != nil {
		return err
	}
	if err := sdn.CreateVNet(ctx, pve.SDNCreateVNetParams{VNet: "labevnet", Zone: "labevpn", Tag: new(int64(10402))}); err != nil {
		return err
	}
	if err := l.worker(ctx, "SDN.Apply", func() (string, error) { return sdn.Apply(ctx, nil) }); err != nil {
		return err
	}
	if _, err := nodeSDN.ZonesIPVRF(ctx, "labevpn"); err != nil {
		return err
	}
	if _, err := nodeSDN.VNetsMACVRF(ctx, "labevnet"); err != nil {
		return err
	}
	if err := sdn.DeleteVNet(ctx, "labevnet", nil); err != nil {
		return err
	}
	if err := sdn.DeleteZone(ctx, "labevpn", nil); err != nil {
		return err
	}
	if err := sdn.DeleteController(ctx, "ctrl1", nil); err != nil {
		return err
	}
	if err := l.worker(ctx, "SDN.Apply", func() (string, error) { return sdn.Apply(ctx, nil) }); err != nil {
		return err
	}
	return nil
}

func fabricNetwork(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	sdn := c.Cluster().SDN()
	nodeSDN := node.SDN()
	if err := sdn.CreateFabricsFabric(ctx, pve.SDNCreateFabricsFabricParams{ID: "labfab", Protocol: "ospf", Redistribute: []string{"source=connected"}, IPPrefix: new("198.51.100.0/24"), Area: new("0.0.0.0")}); err != nil {
		return err
	}
	if err := sdn.UpdateFabricsFabricByID(ctx, "labfab", pve.SDNUpdateFabricsFabricByIDParams{Protocol: "ospf", Redistribute: []string{"source=connected"}, Delete: []string{"route_filter"}, Area: new("0.0.0.0")}); err != nil {
		return err
	}
	if v, err := sdn.FabricsFabricByID(ctx, "labfab"); err != nil {
		return err
	} else if v.ID != "labfab" || v.Protocol != "ospf" {
		return failure("SDN.FabricsFabricByID result mismatch")
	}
	if err := sdn.CreateFabricsNodeByFabricID(ctx, "labfab", pve.SDNCreateFabricsNodeByFabricIDParams{NodeID: "pve1", Protocol: "ospf", Interfaces: []string{"name=vmbr0"}, IP: new("198.51.100.1")}); err != nil {
		return err
	}
	if err := sdn.UpdateFabricsNodeByNodeID(ctx, "labfab", "pve1", pve.SDNUpdateFabricsNodeByNodeIDParams{Protocol: "ospf", Interfaces: []string{"name=vmbr0"}, Delete: []string{"ip6"}, IP: new("198.51.100.2")}); err != nil {
		return err
	}
	if _, err := sdn.FabricsNodeByFabricID(ctx, "labfab", nil); err != nil {
		return err
	}
	if v, err := sdn.FabricsNodeByNodeID(ctx, "labfab", "pve1"); err != nil {
		return err
	} else if v.NodeID != "pve1" || v.IP == nil || *v.IP != "198.51.100.2" {
		return failure("SDN.FabricsNodeByNodeID result mismatch")
	}
	if err := l.worker(ctx, "SDN.Apply", func() (string, error) { return sdn.Apply(ctx, nil) }); err != nil {
		return err
	}
	if _, err := nodeSDN.Fabric(ctx, "labfab"); err != nil {
		return err
	}
	if _, err := nodeSDN.FabricsNeighbors(ctx, "labfab"); err != nil {
		return err
	}
	if _, err := nodeSDN.FabricsInterfaces(ctx, "labfab"); err != nil {
		return err
	}
	if _, err := nodeSDN.FabricsRoutes(ctx, "labfab"); err != nil {
		return err
	}
	if err := sdn.DeleteFabricsNodeByNodeID(ctx, "labfab", "pve1"); err != nil {
		return err
	}
	if err := sdn.DeleteFabricsFabricByID(ctx, "labfab"); err != nil {
		return err
	}
	if err := l.worker(ctx, "SDN.Apply", func() (string, error) { return sdn.Apply(ctx, nil) }); err != nil {
		return err
	}
	return nil
}

func changeLock(ctx context.Context, l *lab) error {
	c := l.client
	sdn := c.Cluster().SDN()
	token, err := sdn.Lock(ctx, &pve.SDNLockParams{AllowPending: new(true)})
	if err != nil {
		return err
	}
	if token == "" {
		return failure("empty SDN lock")
	}
	if err := sdn.Rollback(ctx, &pve.SDNRollbackParams{LockToken: &token}); err != nil {
		return err
	}
	if err := sdn.DeleteLock(ctx, &pve.SDNDeleteLockParams{LockToken: &token}); err != nil {
		return err
	}
	return nil
}
