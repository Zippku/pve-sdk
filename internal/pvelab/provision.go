//go:build linux && amd64

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

const (
	keyPath     = "/run/lab-key"
	images      = "/media/lab/"
	networkCIDR = "10.73.0.0/24"
)

type machine struct {
	id                 int
	name, ip, mac, dir string
	password           string
	server             *exec.Cmd
	http               *http.Client
	client             *pve.Client
	fingerprint        string
}

func newMachine(id int) *machine {
	return &machine{
		id: id, name: fmt.Sprintf("pve%d", id), ip: fmt.Sprintf("10.73.0.%d", 10+id),
		mac: fmt.Sprintf("52:54:00:73:00:%02x", id), dir: fmt.Sprintf("/work/instances/%d", id),
		password: rand.Text(),
	}
}

func checksum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func provision(ctx context.Context, l *lab) error {
	count := 3
	if l.profile == "single" {
		count = 1
	} else if l.profile == "full" {
		count = 4
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs("/work", &fs); err != nil || fs.Bavail*uint64(fs.Bsize) < uint64(count)*20<<30 {
		return failure("insufficient scratch storage")
	}
	if err := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "lab", "-f", keyPath).Run(); err != nil {
		return failure("create disposable SSH identity")
	}
	key, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		return err
	}
	for i := 1; i <= count; i++ {
		l.nodes = append(l.nodes, newMachine(i))
	}
	if err := parallel(ctx, l.nodes, func(ctx context.Context, m *machine) error {
		return m.install(ctx, strings.TrimSpace(string(key)))
	}); err != nil {
		return err
	}
	for _, m := range l.nodes {
		if err := m.start(ctx, count, l.profile); err != nil {
			return err
		}
	}
	if err := parallel(ctx, l.nodes, func(ctx context.Context, m *machine) error {
		if err := m.pin(ctx); err != nil {
			return err
		}
		return m.connect(ctx, l.report)
	}); err != nil {
		return err
	}
	if l.profile == "full" {
		l.remote = l.nodes[3]
		l.nodes = l.nodes[:3]
	}
	l.client = l.nodes[0].client
	return nil
}

func parallel(ctx context.Context, nodes []*machine, fn func(context.Context, *machine) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	for _, m := range nodes {
		wg.Go(func() {
			if err := fn(ctx, m); err != nil {
				cancel(err)
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

func (m *machine) answer(hash, publicKey string) string {
	return fmt.Sprintf(`[global]
keyboard = "en-us"
country = "us"
fqdn = "%s.lab.invalid"
mailto = "lab@example.invalid"
timezone = "UTC"
root-password-hashed = %q
root-ssh-keys = [%q]
reboot-mode = "power-off"

[network]
source = "from-answer"
cidr = "%s/24"
gateway = "10.73.0.2"
dns = "10.73.0.3"
filter.ID_NET_NAME_MAC = "*%s"

[disk-setup]
filesystem = "ext4"
disk-list = ["vda"]
lvm.swapsize = 1
lvm.minfree = 1

[first-boot]
source = "from-iso"
ordering = "fully-up"
`, m.name, hash, publicKey, m.ip, strings.ReplaceAll(m.mac, ":", ""))
}

func (m *machine) qemu(ctx context.Context, memory int, installISO string, args ...string) *exec.Cmd {
	root := "virtio-blk-pci,drive=system,serial=SDKROOT"
	if installISO == "" {
		root += ",bootindex=1"
	} else {
		args = append(args, "-cdrom", installISO, "-boot", "d")
	}
	base := []string{
		"-machine", "q35,accel=kvm", "-cpu", "host", "-smp", "3", "-m", strconv.Itoa(memory),
		"-name", m.name, "-display", "none", "-monitor", "none", "-no-reboot",
		"-drive", "file=root.qcow2,format=qcow2,if=none,id=system,discard=unmap",
		"-device", root,
		"-device", "virtio-net-pci,netdev=nic,mac=" + m.mac,
		"-device", "virtio-rng-pci",
	}
	cmd := exec.CommandContext(ctx, "qemu-system-x86_64", append(base, args...)...)
	cmd.Dir = m.dir
	return cmd
}

func (m *machine) install(ctx context.Context, publicKey string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	if err := os.Mkdir(m.dir, 0o700); err != nil {
		return err
	}
	password := exec.CommandContext(ctx, "openssl", "passwd", "-6", "-stdin")
	password.Stdin = strings.NewReader(m.password + "\n")
	hash, err := password.Output()
	if err != nil {
		return failure("hash installer password")
	}
	answer := m.dir + "/answer.toml"
	if err := os.WriteFile(answer, []byte(m.answer(strings.TrimSpace(string(hash)), publicKey)), 0o600); err != nil {
		return err
	}
	hook := m.dir + "/first.sh"
	const first = `#!/bin/sh
set -eu
for dev in /sys/class/net/*; do
  case "$(cat "$dev/address")" in
    52:54:00:74:00:*)
      nic="${dev##*/}"
      printf '\nauto %s\niface %s inet static\n\taddress 10.74.0.15/24\n' "$nic" "$nic" >> /etc/network/interfaces
      ifup "$nic"
      ;;
  esac
done
stty -F /dev/ttyS1 raw 115200
cat /etc/ssh/ssh_host_ed25519_key.pub > /dev/ttyS1
`
	if err := os.WriteFile(hook, []byte(first), 0o700); err != nil {
		return err
	}
	const assistant = "proxmox-auto-install-assistant"
	if err := exec.CommandContext(ctx, assistant, "validate-answer", answer).Run(); err != nil {
		return failure("installer answer validation")
	}
	iso := m.dir + "/install.iso"
	if err := exec.CommandContext(ctx, assistant, "prepare-iso", installer, "--fetch-from", "iso", "--tmp", m.dir,
		"--answer-file", answer, "--on-first-boot", hook, "--output", iso).Run(); err != nil {
		return failure("prepare installer media")
	}
	if err := exec.CommandContext(ctx, "qemu-img", "create", "-f", "qcow2", m.dir+"/root.qcow2", "64G").Run(); err != nil {
		return failure("create system disk")
	}
	fmt.Println("Starting installer", m.name)
	cmd := m.qemu(ctx, 2560, iso, "-netdev", "user,id=nic,restrict=on", "-serial", "file:install.log")
	if err := cmd.Run(); err != nil {
		return failure("PVE installation failed or timed out")
	}
	fmt.Println("Installed", m.name)
	return os.Remove(iso)
}

// Keep slirp off the cluster hub: it answers peer TCP traffic with resets.
func (m *machine) links(count int) []string {
	args := []string{
		"-netdev", fmt.Sprintf("user,id=control,restrict=on,net=10.74.0.0/24,hostfwd=tcp:127.0.0.1:%d-10.74.0.15:22,hostfwd=tcp:127.0.0.1:%d-10.74.0.15:8006", 11000+m.id, 12000+m.id),
		"-device", fmt.Sprintf("virtio-net-pci,netdev=control,mac=52:54:00:74:00:%02x", m.id),
	}
	if m.id != 1 {
		return append(args, "-netdev", fmt.Sprintf("socket,id=nic,connect=127.0.0.1:%d", 13000+m.id))
	}
	args = append(args, "-netdev", "hubport,id=nic,hubid=0")
	for i := 2; i <= count; i++ {
		args = append(args, "-netdev", fmt.Sprintf("socket,id=link%d,listen=127.0.0.1:%d", i, 13000+i),
			"-netdev", fmt.Sprintf("hubport,id=port%d,hubid=0,netdev=link%d", i, i))
	}
	return args
}

func (m *machine) start(ctx context.Context, count int, profile string) error {
	ceph := profile == "ceph" || profile == "full"
	args := append(m.links(count), "-serial", "file:boot.log", "-serial", "file:identity")
	if ceph {
		if err := exec.CommandContext(ctx, "qemu-img", "create", "-f", "qcow2", m.dir+"/osd.qcow2", "24G").Run(); err != nil {
			return failure("create disposable OSD")
		}
		args = append(args, "-drive", "file=osd.qcow2,format=qcow2,if=none,id=osd,discard=unmap",
			"-device", "virtio-blk-pci,drive=osd,serial=SDKOSD", "-cdrom", images+"ceph.iso")
	}
	memory := 2560
	if ceph || m.id == 1 {
		memory = 3072
	}
	if profile == "full" {
		memory = 4096
		args = append(args, "-device", "virtio-scsi-pci,id=labscsi",
			"-drive", "file="+images+"services.iso,if=none,media=cdrom,readonly=on,id=services,format=raw",
			"-device", "scsi-cd,bus=labscsi.0,scsi-id=6,drive=services")
		for i := range 5 {
			id := fmt.Sprintf("scratch%d", i)
			if err := exec.CommandContext(ctx, "qemu-img", "create", "-f", "qcow2", m.dir+"/"+id+".qcow2", "8G").Run(); err != nil {
				return failure("create test disk")
			}
			args = append(args, "-drive", "file="+id+".qcow2,format=qcow2,if=none,discard=unmap,id="+id,
				"-device", fmt.Sprintf("scsi-hd,bus=labscsi.0,scsi-id=%d,drive=%s,serial=SDKTEST%d", i, id, i))
		}
	}
	cmd := m.qemu(ctx, memory, "", args...)
	if err := cmd.Start(); err != nil {
		return failure("boot PVE")
	}
	m.server = cmd
	if m.id == 1 && count > 1 {
		return eventually(ctx, 15*time.Second, func(ctx context.Context) (bool, error) {
			var d net.Dialer
			conn, err := d.DialContext(ctx, "tcp", "127.0.0.1:11001")
			if err != nil {
				return false, nil
			}
			return true, conn.Close()
		})
	}
	return nil
}

func (l *lab) shutdown() {
	for _, m := range l.nodes {
		m.shutdown()
	}
	if l.remote != nil {
		l.remote.shutdown()
	}
}

func (m *machine) shutdown() {
	if m.http != nil {
		m.http.CloseIdleConnections()
	}
	if m.server != nil {
		m.server.Process.Kill()
		m.server.Wait()
	}
}

func (m *machine) pin(ctx context.Context) error {
	err := eventually(ctx, 4*time.Minute, func(context.Context) (bool, error) {
		data, err := os.ReadFile(m.dir + "/identity")
		if err != nil || !bytes.Contains(data, []byte("\n")) {
			return false, nil
		}
		fields := strings.Fields(string(data))
		if len(fields) < 2 || fields[0] != "ssh-ed25519" {
			return false, failure("invalid first boot identity")
		}
		known := fmt.Sprintf("[127.0.0.1]:%d ssh-ed25519 %s\n", 11000+m.id, fields[1])
		return true, os.WriteFile(m.dir+"/known_hosts", []byte(known), 0o600)
	})
	if err != nil {
		return failure("first boot identity unavailable")
	}
	fmt.Println("Received first boot identity", m.name)
	return nil
}

func (m *machine) ssh(ctx context.Context, command string) ([]byte, error) {
	return m.sshInput(ctx, command, nil)
}

func (m *machine) sshInput(ctx context.Context, command string, input io.Reader) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ssh", "-F", "/dev/null", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
		"-o", "ConnectTimeout=5", "-o", "StrictHostKeyChecking=yes", "-o", "HostKeyAlgorithms=ssh-ed25519",
		"-o", "UserKnownHostsFile="+m.dir+"/known_hosts", "-i", keyPath, "-p", strconv.Itoa(11000+m.id), "root@127.0.0.1", command)
	cmd.Stdin = input
	return cmd.Output()
}

func (m *machine) endpoint() string { return fmt.Sprintf("https://127.0.0.1:%d", 12000+m.id) }

func (m *machine) connect(ctx context.Context, report *report) error {
	var certs []byte
	if err := eventually(ctx, 90*time.Second, func(ctx context.Context) (bool, error) {
		var err error
		certs, err = m.ssh(ctx, `set -eu
test "$(hostname -s)" = `+m.name+`
test -c /dev/kvm
systemctl is-active --quiet pveproxy
if test -s /etc/pve/local/pveproxy-ssl.pem; then
  cat /etc/pve/local/pveproxy-ssl.pem /usr/local/share/ca-certificates/sdk-root.crt
else
  cat /etc/pve/local/pve-ssl.pem /etc/pve/pve-root-ca.pem
fi`)
		return err == nil && len(certs) > 0, nil
	}); err != nil {
		return failure("SSH, nested KVM or PVE readiness")
	}
	leaf, ca := pem.Decode(certs)
	roots := x509.NewCertPool()
	if leaf == nil || !roots.AppendCertsFromPEM(ca) {
		return failure("PVE cluster trust bundle")
	}
	m.fingerprint = fmt.Sprintf("% X", sha256.Sum256(leaf.Bytes))
	m.fingerprint = strings.ReplaceAll(m.fingerprint, " ", ":")
	if m.http != nil {
		m.http.CloseIdleConnections()
	}
	config := &tls.Config{RootCAs: roots, ServerName: m.name + ".lab.invalid", MinVersion: tls.VersionTLS12}
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if !bytes.Equal(state.PeerCertificates[0].Raw, leaf.Bytes) {
			return failure("unexpected PVE serving certificate")
		}
		return nil
	}
	// A join reloads multiple workers. A separate probe can hit a different one.
	dialer := tls.Dialer{Config: config, NetDialer: &net.Dialer{Timeout: 5 * time.Second}}
	rotation := time.Now().Add(time.Minute)
	m.http = &http.Client{Timeout: 3 * time.Minute, Transport: &meter{report: report, base: &http.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			for {
				conn, err := dialer.DialContext(ctx, network, addr)
				if err == nil || time.Now().After(rotation) {
					return conn, err
				}
				if _, stale := errors.AsType[x509.UnknownAuthorityError](err); !stale && !errors.Is(err, syscall.ECONNREFUSED) {
					return nil, err
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(time.Second):
				}
			}
		},
	}}}
	c, err := pve.New(m.endpoint(), pve.Config{HTTPClient: m.http})
	if err != nil {
		return err
	}
	m.client, err = c.Login(ctx, pve.AccessCreateTicketParams{Username: "root@pam", Password: m.password})
	if err != nil {
		return err
	}
	v, err := m.client.Version(ctx)
	if err != nil {
		return err
	}
	if v.Release != "9.3" {
		return failure("PVE version mismatch")
	}
	fmt.Println("Authenticated", m.name)
	return nil
}
