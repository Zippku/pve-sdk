//go:build linux && amd64

package main

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

func legacy(ctx context.Context, l *lab) error {
	peer := l.remote
	if _, err := peer.ssh(ctx, `set -eu
test ! -f /etc/pve/corosync.conf
test ! -e /etc/pve/ha/groups.cfg
printf 'group: existing\n\tnodes pve4\n' >/etc/pve/ha/groups.cfg
cd /var/lib/rrdcached/db
mkdir -p pve2-storage/pve4
cp -n pve-storage-9.0/pve4/local pve2-storage/pve4/local`); err != nil {
		return err
	}
	ha := peer.client.Cluster().HA()
	node := peer.client.Node(peer.name)
	if _, err := ha.Groups(ctx); err != nil {
		return err
	}
	if err := ha.CreateGroup(ctx, pve.HACreateGroupParams{Group: "labha", Nodes: "pve4"}); err != nil {
		return err
	}
	if err := ha.UpdateGroup(ctx, "labha", &pve.HAUpdateGroupParams{Comment: new("verified")}); err != nil {
		return err
	}
	if _, err := ha.Group(ctx, "labha"); err != nil {
		return err
	}
	if err := ha.DeleteGroup(ctx, "labha"); err != nil {
		return err
	}
	graph, err := node.Storage("local").RRD(ctx, pve.NodeStorageRRDParams{Ds: "used", Timeframe: "hour"})
	if err != nil {
		return err
	}
	if !strings.HasSuffix(graph.Filename, "local_used.png") || len(graph.Extra["image"]) < 100 {
		return failure("legacy graph not returned")
	}
	return nil
}

func certificates(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	acme := c.Cluster().ACME()
	cert, err := l.nodes[0].ssh(ctx, "cat /etc/pve/local/pve-ssl.pem")
	if err != nil {
		return err
	}
	key, err := l.nodes[0].ssh(ctx, "cat /etc/pve/local/pve-ssl.key")
	if err != nil {
		return err
	}
	if _, err := node.CertificatesCustom(ctx, pve.NodeCertificatesCustomParams{Certificates: string(cert), Key: new(string(key)), Restart: new(false)}); err != nil {
		return err
	}
	if err := node.DeleteCertificatesCustom(ctx, &pve.NodeDeleteCertificatesCustomParams{Restart: new(false)}); err != nil {
		return err
	}
	if err := acme.CreatePlugin(ctx, pve.ACMECreatePluginParams{ID: "labdns", Type: "dns", API: new("nsupdate"), Disable: new(true), Data: new(base64.StdEncoding.EncodeToString([]byte("NSUPDATE_SERVER=127.0.0.1")))}); err != nil {
		return err
	}
	if err := acme.UpdatePlugin(ctx, "labdns", &pve.ACMEUpdatePluginParams{ValidationDelay: new(int64(32))}); err != nil {
		return err
	}
	if _, err := acme.Plugin(ctx, "labdns"); err != nil {
		return err
	}
	if err := acme.DeletePlugin(ctx, "labdns"); err != nil {
		return err
	}
	if _, err := acme.Meta(ctx, &pve.ACMEMetaParams{Directory: new("https://10.73.0.11:8447/acme/lab/directory")}); err != nil {
		return err
	}
	if _, err := acme.TOS(ctx, &pve.ACMETOSParams{Directory: new("https://10.73.0.11:8447/acme/lab/directory")}); err != nil {
		return err
	}
	if err := l.worker(ctx, "ACME.CreateAccount", func() (string, error) {
		return acme.CreateAccount(ctx, pve.ACMECreateAccountParams{Directory: new("https://10.73.0.11:8447/acme/lab/directory"), Contact: "lab@example.invalid", Name: new("lablocal")})
	}); err != nil {
		return err
	}
	if v, err := acme.AccountByName(ctx, "lablocal"); err != nil {
		return err
	} else if v.Directory == nil || *v.Directory != "https://10.73.0.11:8447/acme/lab/directory" {
		return failure("ACME.AccountByName result mismatch")
	}
	if err := l.worker(ctx, "ACME.UpdateAccountByName", func() (string, error) {
		return acme.UpdateAccountByName(ctx, "lablocal", &pve.ACMEUpdateAccountByNameParams{Contact: new("user@example.invalid")})
	}); err != nil {
		return err
	}
	node = l.nodes[2].client.Node("pve3")
	if err := node.UpdateConfig(ctx, &pve.NodeUpdateConfigParams{ACME: new("account=lablocal"), Acmedomain: map[int]string{0: "pve3.lab.invalid"}}); err != nil {
		return err
	}
	if err := certificateTask(ctx, l, func(node pve.Node) (string, error) { return node.CertificatesACMECertificate(ctx, nil) }); err != nil {
		return err
	}
	if _, err := l.nodes[2].ssh(ctx, "openssl verify -CAfile /usr/local/share/ca-certificates/sdk-root.crt -untrusted /etc/pve/local/pveproxy-ssl.pem /etc/pve/local/pveproxy-ssl.pem"); err != nil {
		return failure("certificate chain not trusted")
	}
	if err := certificateTask(ctx, l, func(node pve.Node) (string, error) {
		return node.UpdateCertificatesACMECertificate(ctx, &pve.NodeUpdateCertificatesACMECertificateParams{Force: new(true)})
	}); err != nil {
		return err
	}
	if err := certificateTask(ctx, l, func(node pve.Node) (string, error) { return node.DeleteCertificatesACMECertificate(ctx) }); err != nil {
		return err
	}
	if err := l.worker(ctx, "ACME.DeleteAccountByName", func() (string, error) { return acme.DeleteAccountByName(ctx, "lablocal") }); err != nil {
		return err
	}
	return l.nodes[2].client.Node("pve3").UpdateConfig(ctx, &pve.NodeUpdateConfigParams{Delete: new("acme,acmedomain0")})
}

func membership(ctx context.Context, l *lab) error {
	c := l.client
	cluster := c.Cluster()
	if _, err := cluster.CreateConfigNode(ctx, "labempty", &pve.ClusterCreateConfigNodeParams{NewNodeIP: new("10.73.0.23"), NodeID: new(int64(23)), APIVersion: new(int64(1)), Votes: new(int64(0))}); err != nil {
		return err
	}
	if err := cluster.DeleteConfigNode(ctx, "labempty"); err != nil {
		return err
	}
	if err := quorum(ctx, l.client, 3); err != nil {
		return err
	}
	return nil
}

func subscription(ctx context.Context, l *lab) error {
	node := l.node()
	if err := node.RefreshSubscription(ctx, nil); err != nil {
		return err
	}
	err := node.UpdateSubscription(ctx, pve.NodeUpdateSubscriptionParams{Key: "invalid-format"})
	if err := l.expect("PUT", "/nodes/{node}/subscription", 400, "key", err); err != nil {
		return err
	}
	if err := node.DeleteSubscription(ctx); err != nil {
		return err
	}
	return nil
}

func haMoves(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	ha := c.Cluster().HA()
	if err := ha.CreateResource(ctx, pve.HACreateResourceParams{SID: "ct:8201", State: new("stopped")}); err != nil {
		return err
	}
	if err := ha.CreateRule(ctx, pve.HACreateRuleParams{Rule: "labpin", Type: "node-affinity", Resources: "ct:8201", Nodes: new("pve1,pve2")}); err != nil {
		return err
	}
	if err := ha.UpdateRule(ctx, "labpin", &pve.HAUpdateRuleParams{Comment: new("verified"), Type: new("node-affinity")}); err != nil {
		return err
	}
	if v, err := ha.Rule(ctx, "labpin"); err != nil {
		return err
	} else if v.Rule != "labpin" {
		return failure("HA.Rule result mismatch")
	}
	if err := ha.DeleteRule(ctx, "labpin"); err != nil {
		return err
	}
	if err := waitLocation(ctx, l, "pve1"); err != nil {
		return err
	}
	if _, err := ha.ResourcesMigrate(ctx, "ct:8201", pve.HAResourcesMigrateParams{Node: "pve2"}); err != nil {
		return err
	}
	if err := waitLocation(ctx, l, "pve2"); err != nil {
		return err
	}
	if _, err := ha.ResourcesRelocate(ctx, "ct:8201", pve.HAResourcesRelocateParams{Node: "pve1"}); err != nil {
		return err
	}
	if err := waitLocation(ctx, l, "pve1"); err != nil {
		return err
	}
	if err := ha.DeleteResource(ctx, "ct:8201", nil); err != nil {
		return err
	}
	if err := node.UpdateMaintenance(ctx, pve.NodeUpdateMaintenanceParams{MaintenanceMode: "enable"}); err != nil {
		return err
	}
	if err := node.UpdateMaintenance(ctx, pve.NodeUpdateMaintenanceParams{MaintenanceMode: "disable"}); err != nil {
		return err
	}
	if err := ha.StatusDisarmHA(ctx, pve.HAStatusDisarmHAParams{ResourceMode: "freeze"}); err != nil {
		return err
	}
	if err := ha.StatusArmHA(ctx); err != nil {
		return err
	}
	return nil
}

func bulk(ctx context.Context, l *lab) error {
	c := l.client
	node := l.node()
	cluster := c.Cluster()
	if err := l.worker(ctx, "Node.StartAll", func() (string, error) {
		return node.StartAll(ctx, &pve.NodeStartAllParams{VMs: new("8201"), Force: new(true)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Node.StopAll", func() (string, error) {
		return node.StopAll(ctx, &pve.NodeStopAllParams{VMs: new("8201"), ForceStop: new(true), Timeout: new(12)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Cluster.BulkActionGuestStart", func() (string, error) {
		return cluster.BulkActionGuestStart(ctx, &pve.ClusterBulkActionGuestStartParams{VMs: []int64{int64(8201)}})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Cluster.BulkActionGuestShutdown", func() (string, error) {
		return cluster.BulkActionGuestShutdown(ctx, &pve.ClusterBulkActionGuestShutdownParams{VMs: []int64{int64(8201)}, ForceStop: new(true), Timeout: new(12)})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "Cluster.BulkActionGuestMigrate", func() (string, error) {
		return cluster.BulkActionGuestMigrate(ctx, pve.ClusterBulkActionGuestMigrateParams{VMs: []int64{int64(8201)}, Target: "pve2"})
	}); err != nil {
		return err
	}
	node = l.nodes[1].client.Node("pve2")
	if err := l.worker(ctx, "Node.MigrateAll", func() (string, error) {
		return node.MigrateAll(ctx, pve.NodeMigrateAllParams{VMs: new("8201"), Target: "pve1", WithLocalDisks: new(true), MaxWorkers: new(int64(1))})
	}); err != nil {
		return err
	}
	if _, err := l.node().Container(ctID).Config(ctx, nil); err != nil {
		return err
	}
	return nil
}

func waitLocation(ctx context.Context, l *lab, want string) error {
	return eventually(ctx, 3*time.Minute, func(ctx context.Context) (bool, error) {
		entries, err := l.client.Cluster().HA().StatusCurrent(ctx)
		if err != nil {
			return false, err
		}
		for _, entry := range entries {
			if entry.SID != nil && *entry.SID == "ct:8201" && entry.State != nil && *entry.State == "stopped" && entry.Node == want {
				return true, nil
			}
		}
		return false, nil
	})
}
