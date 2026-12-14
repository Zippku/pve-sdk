//go:build linux && amd64

package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"net/http"
	"strings"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

//go:embed services.sh
var serviceScript string

//go:embed identity.sh
var identityScript string

func fullScenarios() []scenario {
	return []scenario{
		{"services", installServices},
		{"host-settings", hostSettings},
		{"host-services", hostServices},
		{"directory", scheduling},
		{"second-factor", secondFactor},
		{"openid", openID},
		{"notification-settings", notificationSettings},
		{"mappings", mappings},
		{"subscription", subscription},
		{"packages", packageManagement},
		{"legacy", legacy},
		{"statistics", statistics},
		{"node-console", nodeConsole},
		{"firewall-rules", firewallRules},
		{"virtual-networks", virtualNetworks},
		{"subnet", localSubnet},
		{"evpn", evpn},
		{"fabric", fabricNetwork},
		{"change-lock", changeLock},
		{"storage-discovery", storageDiscovery},
		{"transfer", transfer},
		{"file-recovery", fileRecovery},
		{"scratch-disks", scratchDisks},
		{"replication", replicateZFS},
		{"guest-disks", guestDisks},
		{"volumes", localVolumes},
		{"attach-media", attachMedia},
		{"guest-info", guestInfo},
		{"guest-account", guestSetup},
		{"guest-exec", guestExec},
		{"power", machinePower},
		{"guest-sleep", guestSleep},
		{"container-power", containerPower},
		{"bulk", bulk},
		{"ha-moves", haMoves},
		{"tunnels", tunnels},
		{"remote-migration", remoteMigration},
		{"checkpoint", containerCheckpoint},
		{"ceph-management", cephManagement},
		{"ceph-fs", cephFilesystem},
		{"membership", membership},
		{"certificates", certificates},
		{"ceph-remove", cephRemove},
	}
}

func installServices(ctx context.Context, l *lab) error {
	if err := parallel(ctx, l.nodes, func(ctx context.Context, m *machine) error {
		_, err := m.sshInput(ctx, "sh -s", strings.NewReader(serviceScript))
		if err != nil {
			return failure("offline packages on " + m.name)
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := l.nodes[0].sshInput(ctx, "sh -s", strings.NewReader(identityScript)); err != nil {
		return failure("private issuer and registry")
	}
	ca, err := l.nodes[0].ssh(ctx, "cat /run/identity/root.crt")
	if err != nil {
		return err
	}
	_, err = l.nodes[2].sshInput(ctx, "cat >/usr/local/share/ca-certificates/sdk-root.crt && update-ca-certificates", bytes.NewReader(ca))
	return err
}

func (l *lab) waitTask(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	status, err := l.client.Wait(ctx, id)
	if err != nil {
		return err
	}
	if status.UPID != id {
		return failure("wrong task completed")
	}
	return nil
}

func negativeCase(op operation) bool {
	switch op.Path {
	case "/nodes/{node}/qemu/{vmid}/dbus-vmstate", "/nodes/{node}/qemu/{vmid}/agent/suspend-ram",
		"/nodes/{node}/qemu/{vmid}/agent/suspend-disk", "/nodes/{node}/qemu/{vmid}/agent/suspend-hybrid":
		return op.Method == http.MethodPost
	case "/nodes/{node}/subscription":
		return op.Method == http.MethodPut
	}
	return false
}

// Accept only a specific rejection of an observed operation, never a transport failure.
func (l *lab) expect(method, path string, code int, reason string, err error) error {
	matched := false
	want := attempted
	if e, ok := errors.AsType[*pve.GuestAgentError](err); ok && code == http.StatusOK {
		matched = e.Class == "GenericError" && strings.Contains(e.Description, reason)
		want = passed
	} else if e, ok := errors.AsType[*pve.APIError](err); ok && e.StatusCode == code {
		matched = strings.Contains(e.Message, reason)
		for field, msg := range e.Errors {
			matched = matched || field == reason || strings.Contains(msg, reason)
		}
	}
	if !matched {
		return failure("unexpected rejection reason for " + path)
	}
	for i, state := range l.report.active {
		op := l.report.Operations[i]
		if state == want && op.Method == method && op.Path == path && negativeCase(op) {
			l.report.active[i] = rejected
			return nil
		}
	}
	return failure("unobserved rejection")
}

func retire(ctx context.Context, l *lab) error {
	last := l.nodes[2]
	if err := last.client.Node(last.name).UpdateConfig(ctx, &pve.NodeUpdateConfigParams{WakeOnLAN: &last.mac}); err != nil {
		return err
	}
	if err := last.client.Node(last.name).Command(ctx, pve.NodeCommandParams{Command: "shutdown"}); err != nil {
		return err
	}
	exit := make(chan error, 1)
	go func() { exit <- last.server.Wait() }()
	select {
	case err := <-exit:
		last.server = nil
		if err != nil {
			return err
		}
	case <-time.After(3 * time.Minute):
		last.server.Process.Kill()
		<-exit
		last.server = nil
		return failure("PVE did not shut down")
	case <-ctx.Done():
		last.server.Process.Kill()
		<-exit
		last.server = nil
		return ctx.Err()
	}
	if err := quorum(ctx, l.client, 2); err != nil {
		return err
	}
	_, err := l.client.Node(last.name).WakeOnLAN(ctx)
	return err
}
