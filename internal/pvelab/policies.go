//go:build linux && amd64

package main

import (
	"context"

	pve "github.com/Zippku/pve-sdk"
)

func policies(ctx context.Context, l *lab) error {
	a := l.client.Access()
	l.step = "access group"
	const group = "labgroup"
	if err := a.CreateGroup(ctx, pve.AccessCreateGroupParams{GroupID: group}); err != nil {
		return err
	}
	if err := a.UpdateGroup(ctx, group, &pve.AccessUpdateGroupParams{Comment: new("updated")}); err != nil {
		return err
	}
	info, err := a.Group(ctx, group)
	if err != nil {
		return err
	}
	if info.Comment == nil || *info.Comment != "updated" {
		return failure("group update not applied")
	}
	if err := a.DeleteGroup(ctx, group); err != nil {
		return err
	}
	l.step = "custom audit role"
	const role = "LabAudit"
	if err := a.CreateRole(ctx, pve.AccessCreateRoleParams{RoleID: role, Privs: new("VM.Audit")}); err != nil {
		return err
	}
	if err := a.UpdateRole(ctx, role, &pve.AccessUpdateRoleParams{Append: new(true), Privs: new("Sys.Audit")}); err != nil {
		return err
	}
	privs, err := a.Role(ctx, role)
	if err != nil {
		return err
	}
	if privs.VMAudit == nil || !*privs.VMAudit || privs.SysAudit == nil || !*privs.SysAudit {
		return failure("audit privilege mismatch")
	}
	if err := a.DeleteRole(ctx, role); err != nil {
		return err
	}
	return clusterFirewall(ctx, l)
}

func clusterFirewall(ctx context.Context, l *lab) error {
	fw := l.client.Cluster().Firewall()
	const name = "sdknet"
	const prefix = "192.0.2.0/24"
	l.step = "firewall alias"
	if err := fw.CreateAlias(ctx, pve.ClusterFirewallCreateAliasParams{Name: name, CIDR: prefix}); err != nil {
		return err
	}
	if err := fw.UpdateAlias(ctx, name, &pve.ClusterFirewallUpdateAliasParams{Comment: new("verified")}); err != nil {
		return err
	}
	alias, err := fw.Alias(ctx, name)
	if err != nil {
		return err
	}
	if string(alias["comment"]) != `"verified"` {
		return failure("alias update not applied")
	}
	if err := fw.DeleteAlias(ctx, name, nil); err != nil {
		return err
	}
	l.step = "firewall IP set"
	if err := fw.CreateIPSet(ctx, pve.ClusterFirewallCreateIPSetParams{Name: name}); err != nil {
		return err
	}
	if err := fw.AddIPSetEntry(ctx, name, pve.ClusterFirewallAddIPSetEntryParams{CIDR: prefix}); err != nil {
		return err
	}
	if err := fw.UpdateIPSetEntry(ctx, name, prefix, &pve.ClusterFirewallUpdateIPSetEntryParams{Comment: new("verified")}); err != nil {
		return err
	}
	entry, err := fw.IPSetEntry(ctx, name, prefix)
	if err != nil {
		return err
	}
	if string(entry["comment"]) != `"verified"` {
		return failure("CIDR entry mismatch")
	}
	if rows, err := fw.IPSetEntries(ctx, name); err != nil {
		return err
	} else if len(rows) != 1 || rows[0].CIDR != prefix {
		return failure("IP set inventory mismatch")
	}
	if err := fw.DeleteIPSetEntry(ctx, name, prefix, nil); err != nil {
		return err
	}
	if err := fw.DeleteIPSet(ctx, name, nil); err != nil {
		return err
	}
	l.step = "firewall group rules"
	if err := fw.CreateGroup(ctx, pve.ClusterFirewallCreateGroupParams{Group: name}); err != nil {
		return err
	}
	if err := fw.CreateGroupRule(ctx, name, pve.ClusterFirewallCreateGroupRuleParams{Type: "in", Action: "ACCEPT", Source: new(prefix)}); err != nil {
		return err
	}
	if err := fw.UpdateGroupRule(ctx, name, 0, &pve.ClusterFirewallUpdateGroupRuleParams{Comment: new("verified")}); err != nil {
		return err
	}
	rule, err := fw.GroupRule(ctx, name, 0)
	if err != nil {
		return err
	}
	if rule.Comment == nil || *rule.Comment != "verified" {
		return failure("firewall group change missing")
	}
	if rules, err := fw.GroupRules(ctx, name); err != nil {
		return err
	} else if len(rules) != 1 {
		return failure("group rule count")
	}
	if err := fw.DeleteGroupRule(ctx, name, 0, nil); err != nil {
		return err
	}
	return fw.DeleteGroup(ctx, name)
}

func notifications(ctx context.Context, l *lab) error {
	const name = "labmail"
	n := l.client.Cluster().Notifications()
	if err := n.CreateEndpointsSendmail(ctx, pve.NotificationsCreateEndpointsSendmailParams{Name: name, Disable: new(true), Mailto: []string{"test@example.invalid"}}); err != nil {
		return err
	}
	if err := n.UpdateEndpointsSendmailByName(ctx, name, &pve.NotificationsUpdateEndpointsSendmailByNameParams{Comment: new("verified")}); err != nil {
		return err
	}
	info, err := n.EndpointsSendmailByName(ctx, name)
	if err != nil {
		return err
	}
	if info.Disable == nil || !*info.Disable || info.Comment == nil || *info.Comment != "verified" {
		return failure("notification configuration mismatch")
	}
	return n.DeleteEndpointsSendmailByName(ctx, name)
}
