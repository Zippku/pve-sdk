//go:build linux && amd64

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	pve "github.com/Zippku/pve-sdk"
)

func agentReady(ctx context.Context, vm pve.VM) error {
	return eventually(ctx, 90*time.Second, func(ctx context.Context) (bool, error) {
		_, err := vm.Agent().Ping(ctx)
		if e, ok := errors.AsType[*pve.APIError](err); ok && e.StatusCode == 500 {
			return false, nil
		}
		return err == nil, err
	})
}

func guestExec(ctx context.Context, l *lab) error {
	a := l.node().VM(vmID).Agent()
	job, err := a.Exec(ctx, pve.GuestAgentExecParams{Command: []string{"/bin/busybox", "echo", "lab"}})
	if err != nil {
		return err
	}
	if err := eventually(ctx, 15*time.Second, func(ctx context.Context) (bool, error) {
		status, err := a.ExecStatus(ctx, pve.GuestAgentExecStatusParams{PID: job.PID})
		if err != nil || !status.Exited {
			return false, err
		}
		if status.ExitCode == nil || *status.ExitCode != 0 || status.OutData == nil || strings.TrimSpace(*status.OutData) != "lab" {
			return false, failure("guest command mismatch")
		}
		return true, nil
	}); err != nil {
		return err
	}
	if _, err := a.FSFreezeFreeze(ctx); err != nil {
		return err
	}
	status, err := a.FSFreezeStatus(ctx)
	if _, thawErr := a.FSFreezeThaw(ctx); thawErr != nil {
		return thawErr
	}
	if err != nil {
		return err
	}
	if len(status) == 0 {
		return failure("empty freeze status")
	}
	return nil
}

func sleepCount(ctx context.Context, a pve.GuestAgent) (int, error) {
	v, err := a.FileRead(ctx, pve.GuestAgentFileReadParams{File: "/sys/power/suspend_stats/success"})
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(v.Content))
}

func guestSleep(ctx context.Context, l *lab) error {
	vm := l.node().VM(vmID)
	a := vm.Agent()
	const path = "/nodes/{node}/qemu/{vmid}"
	err := vm.DBusVMState(ctx, pve.VMDBusVMStateParams{Action: "start"})
	if err != nil {
		if err := l.expect("POST", path+"/dbus-vmstate", 400, "not running locally", err); err != nil {
			return err
		}
	} else if err := vm.DBusVMState(ctx, pve.VMDBusVMStateParams{Action: "stop"}); err != nil {
		return err
	}
	_, err = a.SuspendDisk(ctx)
	if err := l.expect("POST", path+"/agent/suspend-disk", 200, "No such device", err); err != nil {
		return err
	}
	_, err = a.SuspendHybrid(ctx)
	if err := l.expect("POST", path+"/agent/suspend-hybrid", 200, "not supported", err); err != nil {
		return err
	}
	before, err := sleepCount(ctx, a)
	if err != nil {
		return err
	}
	// QGA omits the success reply for suspend. Confirm a real kernel transition.
	if _, err := a.SuspendRAM(ctx); err != nil {
		if err := l.expect("POST", path+"/agent/suspend-ram", 500, "timeout", err); err != nil {
			return err
		}
	}
	if err := vm.SendKey(ctx, pve.VMSendKeyParams{Key: "a"}); err != nil {
		return err
	}
	if err := agentReady(ctx, vm); err != nil {
		return err
	}
	after, err := sleepCount(ctx, a)
	if err != nil {
		return err
	}
	if after <= before {
		return failure("guest never entered suspend")
	}
	if _, err := a.Shutdown(ctx); err != nil {
		return err
	}
	if err := eventually(ctx, time.Minute, func(ctx context.Context) (bool, error) { s, err := vm.Status(ctx); return s.Status == "stopped", err }); err != nil {
		return err
	}
	return vm.UpdateConfig(ctx, &pve.VMUpdateConfigParams{Delete: new("ide0,ide2,serial0,vga"), Boot: new("order=scsi0")})
}

func resumeContainer(ctx context.Context, l *lab, ct pve.Container) error {
	// PVE runs lxc-checkpoint --foreground until the restored init exits.
	id, err := ct.Resume(ctx)
	if err != nil {
		return err
	}
	if err := eventually(ctx, time.Minute, func(ctx context.Context) (bool, error) {
		out, err := l.nodes[0].ssh(ctx, "timeout 4 pct exec 8201 -- /bin/busybox echo restored")
		return err == nil && strings.TrimSpace(string(out)) == "restored", nil
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "stop restored container", func() (string, error) { return ct.Stop(ctx, nil) }); err != nil {
		return err
	}
	return l.waitTask(ctx, id)
}

func ctConsole(ctx context.Context, l *lab, ct pve.Container) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	p, err := ct.VNCProxy(ctx, &pve.ContainerVNCProxyParams{WebSocket: new(true)})
	if err != nil {
		return err
	}
	if err := l.client.Access().VerifyVNCTicket(ctx, pve.AccessVerifyVNCTicketParams{AuthID: p.User, Path: "/vms/8201", Privs: "VM.Console", Port: &p.Port, VNCTicket: p.Ticket}); err != nil {
		return err
	}
	ws, err := ct.VNCWebSocket(ctx, pve.ContainerVNCWebSocketParams{Port: p.Port, VNCTicket: p.Ticket})
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	return checkRFB(ctx, ws)
}

func nodeConsole(ctx context.Context, l *lab) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	n := l.node()
	p, err := n.VNCShell(ctx, &pve.NodeVNCShellParams{WebSocket: new(true)})
	if err != nil {
		return err
	}
	ws, err := n.VNCWebSocket(ctx, pve.NodeVNCWebSocketParams{Port: p.Port, VNCTicket: p.Ticket})
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	if err := checkRFB(ctx, ws); err != nil {
		return err
	}
	proxy, err := n.TermProxy(ctx, nil)
	if err != nil {
		return err
	}
	task := n.Task(proxy.UPID)
	if _, err := task.Index(ctx); err != nil {
		return err
	}
	if err := task.Stop(ctx); err != nil {
		return err
	}
	return eventually(ctx, 10*time.Second, func(ctx context.Context) (bool, error) {
		state, err := task.Status(ctx)
		return state.Status == "stopped" && state.UPID == proxy.UPID, err
	})
}

func tunnels(ctx context.Context, l *lab) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	node := l.node()
	vm := node.VM(8136)
	info, err := vm.MigrationTunnel(ctx, &pve.VMMigrationTunnelParams{Storages: new("local-lvm"), Bridges: new("vmbr0")})
	if err != nil {
		return err
	}
	ws, err := vm.MigrationWebSocket(ctx, pve.VMMigrationWebSocketParams{Socket: info.Socket, Ticket: info.Ticket})
	if err != nil {
		return err
	}
	if err := l.checkTunnel(ctx, ws, info.UPID); err != nil {
		return err
	}
	ct := node.Container(8236)
	c, err := ct.MigrationTunnel(ctx, &pve.ContainerMigrationTunnelParams{Storages: new("local-lvm"), Bridges: new("vmbr0")})
	if err != nil {
		return err
	}
	ws, err = ct.MigrationWebSocket(ctx, pve.ContainerMigrationWebSocketParams{Socket: c.Socket, Ticket: c.Ticket})
	if err != nil {
		return err
	}
	return l.checkTunnel(ctx, ws, c.UPID)
}

func (l *lab) checkTunnel(ctx context.Context, ws *websocket.Conn, id string) error {
	defer ws.CloseNow()
	for _, command := range []string{`{"cmd":"version"}`, `{"cmd":"quit","cleanup":1}`} {
		if err := ws.Write(ctx, websocket.MessageBinary, []byte(command+"\n")); err != nil {
			return err
		}
		_, data, err := ws.Read(ctx)
		if err != nil {
			return err
		}
		var reply pve.Object
		if err := json.Unmarshal(data, &reply); err != nil {
			return err
		}
		if string(reply["success"]) != "true" || strings.Contains(command, "version") && len(bytes.TrimSpace(reply["api"])) == 0 {
			return failure("invalid migration handshake")
		}
	}
	// The worker exits only after the client disconnects.
	if err := ws.CloseNow(); err != nil {
		return err
	}
	return l.waitTask(ctx, id)
}
