//go:build linux && amd64

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

func (l *lab) worker(ctx context.Context, action string, submit func() (string, error)) error {
	l.step = action
	fmt.Println("Requesting", action)
	id, err := submit()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	_, err = l.client.Wait(ctx, id)
	return err
}

// Cluster creation and joining restart pmxcfs, temporarily removing API auth keys.
func (m *machine) bootstrapReady(ctx context.Context, job string) error {
	return eventually(ctx, 2*time.Minute, func(ctx context.Context) (bool, error) {
		state, err := m.ssh(ctx, `log=$(find /var/log/pve/tasks -name 'UPID:*:`+job+`:*' -type f -print -quit)
if [ -n "$log" ]; then grep -Eo '^TASK (OK|ERROR)' "$log"; fi`)
		if err != nil {
			return false, nil
		}
		switch strings.TrimSpace(string(state)) {
		case "TASK ERROR":
			return false, failure("cluster bootstrap worker failed")
		case "TASK OK":
			return true, nil
		default:
			return false, nil
		}
	})
}

func cluster(ctx context.Context, l *lab) error {
	first := l.nodes[0]
	l.step = "create cluster"
	id, err := l.client.Cluster().Create(ctx, pve.ClusterCreateParams{ClusterName: "sdklab"})
	if err != nil {
		return err
	}
	if err := first.bootstrapReady(ctx, "clustercreate"); err != nil {
		return err
	}
	if _, err := l.client.Wait(ctx, id); err != nil {
		return err
	}
	if err := quorum(ctx, l.client, 1); err != nil {
		return err
	}
	for i, peer := range l.nodes[1:] {
		l.step = "join " + peer.name
		fmt.Println("Joining", peer.name)
		id, err := peer.client.Cluster().Join(ctx, pve.ClusterJoinParams{
			Hostname: first.ip, Fingerprint: first.fingerprint, Password: first.password,
		})
		if err != nil {
			return err
		}
		if err := peer.bootstrapReady(ctx, "clusterjoin"); err != nil {
			return err
		}
		if err := quorum(ctx, first.client, i+2); err != nil {
			return err
		}
		l.step = "refresh joined node trust"
		// A graceful reload can leave workers using pre-join signing keys.
		peer.http.CloseIdleConnections()
		if _, err := peer.ssh(ctx, "systemctl restart pvedaemon.service pveproxy.service"); err != nil {
			return failure("refresh joined node API daemons")
		}
		if err := peer.connect(ctx, l.report); err != nil {
			return err
		}
		if _, err := peer.client.Wait(ctx, id); err != nil {
			return err
		}
		l.step = "peer proxy readiness"
		if err := eventually(ctx, 90*time.Second, func(ctx context.Context) (bool, error) {
			_, err := first.client.Node(peer.name).Status(ctx)
			// Peer fingerprints are cached independently by pveproxy workers.
			if e, ok := errors.AsType[*pve.APIError](err); ok && e.StatusCode == 596 {
				return false, nil
			}
			return err == nil, err
		}); err != nil {
			return err
		}
	}
	for _, m := range l.nodes {
		if err := quorum(ctx, m.client, len(l.nodes)); err != nil {
			return err
		}
	}
	info, err := l.client.Cluster().JoinInfo(ctx, nil)
	if err != nil {
		return err
	}
	if len(info.Nodelist) != len(l.nodes) {
		return failure("membership mismatch")
	}
	return l.probe(ctx, quorumReads)
}

func quorum(ctx context.Context, c *pve.Client, count int) error {
	return eventually(ctx, 2*time.Minute, func(ctx context.Context) (bool, error) {
		entries, err := c.Cluster().Status(ctx)
		if err != nil {
			return false, err
		}
		online := 0
		quorate := false
		for _, entry := range entries {
			if entry.Type == "cluster" && entry.Name == "sdklab" && entry.Quorate != nil && *entry.Quorate {
				quorate = true
			}
			if entry.Type == "node" && entry.Online != nil && *entry.Online {
				online++
			}
		}
		return quorate && online == count, nil
	})
}

func access(ctx context.Context, l *lab) error {
	const user = "auditor@pve"
	const name = "inventory"
	l.step = "renew ticket"
	client, err := l.client.Renew(ctx)
	if err != nil {
		return err
	}
	l.client = client
	a := client.Access()
	l.step = "create audit identity"
	if err := a.CreateUser(ctx, pve.AccessCreateUserParams{UserID: user, Expire: new(time.Now().Add(time.Hour).Unix())}); err != nil {
		return err
	}
	token, err := a.CreateToken(ctx, user, name, &pve.AccessCreateTokenParams{Privsep: new(true), Expire: new(time.Now().Add(45 * time.Minute).Unix())})
	if err != nil {
		return err
	}
	if token.FullTokenID != user+"!"+name || token.Value == "" {
		return failure("invalid token result")
	}
	if err := a.UpdateUser(ctx, user, &pve.AccessUpdateUserParams{Comment: new("audit")}); err != nil {
		return err
	}
	if _, err := a.UpdateToken(ctx, user, name, &pve.AccessUpdateTokenParams{Comment: new("audit")}); err != nil {
		return err
	}
	info, err := a.Token(ctx, user, name)
	if err != nil {
		return err
	}
	if info.Comment == nil || *info.Comment != "audit" {
		return failure("token update not applied")
	}
	if tokens, err := a.Tokens(ctx, user); err != nil {
		return err
	} else if len(tokens) != 1 {
		return failure("unexpected token list")
	}
	l.step = "apply audit ACL"
	acl := pve.AccessUpdateACLParams{Path: "/", Roles: "PVEAuditor", Users: new(user), Tokens: &token.FullTokenID}
	if err := a.UpdateACL(ctx, acl); err != nil {
		return err
	}
	if info, err := a.User(ctx, user); err != nil {
		return err
	} else if v, ok := info.Tokens[name]; !ok || v.Privsep == nil || !*v.Privsep {
		return failure("token privilege separation")
	}
	audit, err := pve.New(l.nodes[0].endpoint(), pve.Config{HTTPClient: l.nodes[0].http, TokenID: token.FullTokenID, TokenSecret: token.Value})
	if err != nil {
		return err
	}
	l.step = "check audit access"
	if _, err := audit.Node(l.nodes[0].name).Status(ctx); err != nil {
		return err
	}
	err = audit.Pools().Create(ctx, pve.PoolsCreateParams{PoolID: "denied"})
	if e, ok := errors.AsType[*pve.APIError](err); !ok || e.StatusCode != http.StatusForbidden {
		return failure("audit role did not deny pool creation")
	}
	acl.Delete = new(true)
	if err := a.UpdateACL(ctx, acl); err != nil {
		return err
	}
	if err := a.DeleteToken(ctx, user, name); err != nil {
		return err
	}
	if err := a.DeleteUser(ctx, user); err != nil {
		return err
	}
	pool := client.Pools()
	l.step = "pool lifecycle"
	if err := pool.Create(ctx, pve.PoolsCreateParams{PoolID: "sdklab"}); err != nil {
		return err
	}
	if err := pool.Update(ctx, pve.PoolsUpdateParams{PoolID: "sdklab", Comment: new("isolated")}); err != nil {
		return err
	}
	entries, err := pool.List(ctx, &pve.PoolsListParams{PoolID: new("sdklab")})
	if err != nil {
		return err
	}
	if len(entries) != 1 || entries[0].Comment == nil || *entries[0].Comment != "isolated" {
		return failure("pool change not visible")
	}
	return pool.Delete(ctx, pve.PoolsDeleteParams{PoolID: "sdklab"})
}

func inventory(ctx context.Context, l *lab) error {
	c := l.client
	root, err := c.Index(ctx)
	if err != nil {
		return err
	}
	if len(root) == 0 {
		return failure("empty API root")
	}
	nodes, err := c.Nodes(ctx)
	if err != nil {
		return err
	}
	if len(nodes) != len(l.nodes) {
		return failure("unexpected node count")
	}
	if _, err := c.Cluster().NextID(ctx, &pve.ClusterNextIDParams{VMID: new(vmID)}); err != nil {
		return err
	}
	for _, n := range l.nodes {
		l.step = "node inventory " + n.name
		node := n.client.Node(n.name)
		if err := eventually(ctx, 90*time.Second, func(ctx context.Context) (bool, error) {
			store, err := node.Storage("local-lvm").Status(ctx)
			if err != nil {
				return false, err
			}
			return store.Active != nil && *store.Active && store.Total != nil && *store.Total > 0, nil
		}); err != nil {
			return err
		}
		vms, err := node.VMs(ctx, nil)
		if err != nil {
			return err
		}
		cts, err := node.Containers(ctx)
		if err != nil {
			return err
		}
		if len(vms)+len(cts) != 0 {
			return failure("expected pristine guest inventory")
		}
	}
	return l.probe(ctx, inventoryReads)
}
