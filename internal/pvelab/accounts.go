//go:build linux && amd64

package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	_ "embed"
	"encoding/base32"
	"encoding/binary"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

//go:embed issuer.py
var issuerLogin string

func openID(ctx context.Context, l *lab) error {
	m := l.nodes[0]
	secret, err := m.ssh(ctx, "cat /run/identity/client")
	if err != nil {
		return err
	}
	const realm = "laboidc"
	const callback = "https://localhost:8542/callback"
	a := l.client.Access()
	if err := a.CreateDomain(ctx, pve.AccessCreateDomainParams{Realm: realm, Type: "openid", ClientID: new("sdk"), ClientKey: new(strings.TrimSpace(string(secret))), IssuerURL: new("https://localhost:8542"), Autocreate: new(true), UsernameClaim: new("name")}); err != nil {
		return err
	}
	url, err := a.OpenIDAuthURL(ctx, pve.AccessOpenIDAuthURLParams{Realm: realm, RedirectURL: callback})
	if err != nil {
		return err
	}
	if _, err := m.sshInput(ctx, "cat >/run/identity/grant.py", strings.NewReader(issuerLogin)); err != nil {
		return err
	}
	grant, err := m.sshInput(ctx, "python3 /run/identity/grant.py", strings.NewReader(url))
	if err != nil {
		return failure("private issuer login")
	}
	var reply struct {
		Code  string `json:"code"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(grant, &reply); err != nil {
		return err
	}
	session, err := a.OpenIDLogin(ctx, pve.AccessOpenIDLoginParams{Code: reply.Code, State: reply.State, RedirectURL: callback})
	if err != nil {
		return err
	}
	if session.Username != "labuser@laboidc" || session.Ticket == "" || session.CSRFPreventionToken == "" {
		return failure("unexpected OpenID identity")
	}
	if err := a.DeleteUser(ctx, session.Username); err != nil {
		return err
	}
	return a.DeleteDomain(ctx, realm)
}

func secondFactor(ctx context.Context, l *lab) error {
	const user = "labpass@pve"
	a := l.client.Access()
	if err := a.CreateUser(ctx, pve.AccessCreateUserParams{UserID: user}); err != nil {
		return err
	}
	if err := a.UpdatePassword(ctx, pve.AccessUpdatePasswordParams{UserID: user, Password: rand.Text()}); err != nil {
		return err
	}
	secret := make([]byte, 20)
	rand.Read(secret)
	uri := "otpauth://totp/labpass?secret=" + base32.StdEncoding.EncodeToString(secret) + "&issuer=Lab"
	clock, err := l.node().Time(ctx)
	if err != nil {
		return err
	}
	// RFC 6238, using the disposable node's clock.
	h := hmac.New(sha1.New, secret)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(clock.Time)/30))
	mac := h.Sum(nil)
	offset := mac[len(mac)-1] & 15
	code := fmt.Sprintf("%06d", (binary.BigEndian.Uint32(mac[offset:])&0x7fffffff)%1000000)
	created, err := a.CreateTFAByUserID(ctx, user, pve.AccessCreateTFAByUserIDParams{Type: "totp", Totp: &uri, Value: &code, Description: new("initial")})
	if err != nil {
		return err
	}
	if _, err := a.UsersTFA(ctx, user, nil); err != nil {
		return err
	}
	items, err := a.TFAByUserID(ctx, user)
	if err != nil {
		return err
	}
	if len(items) != 1 || items[0].ID != created.ID {
		return failure("second factor not registered")
	}
	if _, err := a.UpdateUsersUnlockTFA(ctx, user); err != nil {
		return err
	}
	if err := a.UpdateTFAByID(ctx, user, created.ID, &pve.AccessUpdateTFAByIDParams{Description: new("verified")}); err != nil {
		return err
	}
	entry, err := a.TFAByID(ctx, user, created.ID)
	if err != nil {
		return err
	}
	if entry.Description != "verified" || entry.Type != "totp" {
		return failure("second factor mismatch")
	}
	if err := a.DeleteTFAByID(ctx, user, created.ID, nil); err != nil {
		return err
	}
	return a.DeleteUser(ctx, user)
}

func remoteMigration(ctx context.Context, l *lab) error {
	peer := l.remote
	const user = "root@pam"
	const name = "transfer"
	a := peer.client.Access()
	token, err := a.CreateToken(ctx, user, name, &pve.AccessCreateTokenParams{Privsep: new(false), Expire: new(time.Now().Add(15 * time.Minute).Unix())})
	if err != nil {
		return err
	}
	endpoint := "host=" + peer.ip + ",fingerprint=" + peer.fingerprint + ",apitoken=PVEAPIToken=" + token.FullTokenID + "=" + token.Value
	if err := l.worker(ctx, "remote VM", func() (string, error) {
		return l.node().VM(vmID).RemoteMigrate(ctx, pve.VMRemoteMigrateParams{TargetVMID: new(int64(8701)), TargetBridge: "vmbr0", TargetEndpoint: endpoint, TargetStorage: "local-lvm"})
	}); err != nil {
		return err
	}
	if err := l.worker(ctx, "remote container", func() (string, error) {
		return l.node().Container(ctID).RemoteMigrate(ctx, pve.ContainerRemoteMigrateParams{TargetVMID: new(int64(8702)), TargetBridge: "vmbr0", TargetEndpoint: endpoint, TargetStorage: "local-lvm"})
	}); err != nil {
		return err
	}
	if err := a.DeleteToken(ctx, user, name); err != nil {
		return err
	}
	n := peer.client.Node(peer.name)
	vm, err := n.VM(8701).Config(ctx, nil)
	if err != nil {
		return err
	}
	ct, err := n.Container(8702).Config(ctx, nil)
	if err != nil {
		return err
	}
	if vm.SCSI[0] == "" || ct.RootFS == nil {
		return failure("remote guest volumes absent")
	}
	for _, call := range []func() (string, error){func() (string, error) { return n.VM(8701).Delete(ctx, nil) }, func() (string, error) { return n.Container(8702).Delete(ctx, nil) }} {
		id, err := call()
		if err != nil {
			return err
		}
		if _, err := peer.client.Wait(ctx, id); err != nil {
			return err
		}
	}
	// PVE retains the source migration locks until the remote copies are gone.
	_, err = l.nodes[0].ssh(ctx, `set -eu
grep -qx 'lock: migrate' /etc/pve/qemu-server/8101.conf
grep -qx 'lock: migrate' /etc/pve/lxc/8201.conf
qm unlock 8101
pct unlock 8201`)
	return err
}

// pveproxy changes identity during the task, so observe its exit over pinned SSH.
func certificateTask(ctx context.Context, l *lab, submit func(pve.Node) (string, error)) error {
	m := l.nodes[2]
	old := m.fingerprint
	id, err := submit(m.client.Node(m.name))
	if err != nil {
		return err
	}
	if !strings.HasPrefix(id, "UPID:"+m.name+":") || strings.ContainsAny(id, "/\r\n") {
		return failure("invalid ACME task")
	}
	if err := eventually(ctx, 3*time.Minute, func(ctx context.Context) (bool, error) {
		out, err := m.sshInput(ctx, `read -r job
for log in /var/log/pve/tasks/?/"$job"; do
  if test -f "$log"; then grep -Eo '^TASK (OK|ERROR)' "$log" || :; fi
done`, strings.NewReader(id+"\n"))
		if err != nil {
			return false, err
		}
		state := strings.TrimSpace(string(out))
		if state == "TASK ERROR" {
			return false, failure("ACME task failed")
		}
		return state == "TASK OK", nil
	}); err != nil {
		return err
	}
	if _, err := m.ssh(ctx, "systemctl restart pveproxy.service"); err != nil {
		return err
	}
	if err := m.connect(ctx, l.report); err != nil {
		return err
	}
	if m.fingerprint == old {
		return failure("unchanged serving certificate")
	}
	_, err = m.client.Wait(ctx, id)
	return err
}
