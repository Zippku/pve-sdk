package main

import "strings"

type resource struct {
	Name     string
	Parent   string
	Accessor string
	Path     string
}

var resources = []resource{
	{"Client", "", "", ""},
	{"Access", "Client", "Access", "/access"},
	{"Cluster", "Client", "Cluster", "/cluster"},
	{"ACME", "Cluster", "ACME", "/cluster/acme"},
	{"ClusterCeph", "Cluster", "Ceph", "/cluster/ceph"},
	{"ClusterFirewall", "Cluster", "Firewall", "/cluster/firewall"},
	{"HA", "Cluster", "HA", "/cluster/ha"},
	{"Notifications", "Cluster", "Notifications", "/cluster/notifications"},
	{"SDN", "Cluster", "SDN", "/cluster/sdn"},
	{"Node", "Client", "Node", "/nodes/{node}"},
	{"NodeCeph", "Node", "Ceph", "/nodes/{node}/ceph"},
	{"NodeFirewall", "Node", "Firewall", "/nodes/{node}/firewall"},
	{"NodeSDN", "Node", "SDN", "/nodes/{node}/sdn"},
	{"NodeStorage", "Node", "Storage", "/nodes/{node}/storage/{storage}"},
	{"Task", "Node", "Task", "/nodes/{node}/tasks/{upid}"},
	{"VM", "Node", "VM", "/nodes/{node}/qemu/{vmid}"},
	{"VMFirewall", "VM", "Firewall", "/nodes/{node}/qemu/{vmid}/firewall"},
	{"GuestAgent", "VM", "Agent", "/nodes/{node}/qemu/{vmid}/agent"},
	{"Container", "Node", "Container", "/nodes/{node}/lxc/{vmid}"},
	{"ContainerFirewall", "Container", "Firewall", "/nodes/{node}/lxc/{vmid}/firewall"},
	{"Plugins", "Client", "Plugins", "/plugins"},
	{"Pools", "Client", "Pools", "/pools"},
	{"Storage", "Client", "Storage", "/storage"},
}

func owner(path string) resource {
	match := resources[0]
	for _, r := range resources[1:] {
		if len(r.Path) > len(match.Path) && (path == r.Path || strings.HasPrefix(path, r.Path+"/")) {
			match = r
		}
	}
	return match
}

func variables(path string) []string {
	var vars []string
	for part := range strings.SplitSeq(path, "/") {
		if strings.HasPrefix(part, "{") {
			vars = append(vars, strings.Trim(part, "{}"))
		}
	}
	return vars
}

var spellings = map[string]string{
	"acpi": "ACPI", "aplinfo": "ApplianceInfo", "dbus": "DBus", "diskread": "DiskRead", "diskwrite": "DiskWrite",
	"diskstats": "DiskStats", "endcursor": "EndCursor", "fsfreeze": "FSFreeze", "fstrim": "FSTrim",
	"icmp": "ICMP", "initgpt": "InitGPT", "ipversion": "IPVersion", "lastentries": "LastEntries",
	"lockwait": "LockWait", "luns": "LUNs", "memhost": "MemHost", "osinfo": "OSInfo", "prodid": "ProductID",
	"pressurecpufull": "PressureCPUFull", "pressurecpusome": "PressureCPUSome", "pressureiofull": "PressureIOFull",
	"pressureiosome": "PressureIOSome", "pressurememoryfull": "PressureMemoryFull", "pressurememorysome": "PressureMemorySome",
	"pstart": "PStart", "qdevice": "QDevice", "ram": "RAM", "rng0": "RNG0", "runningcpu": "RunningCPU",
	"serverid": "ServerID", "smart": "SMART", "smbios1": "SMBIOS1", "smp": "SMP", "snaptime": "SnapTime",
	"spice": "SPICE", "spiceshell": "SPICEShell", "startcursor": "StartCursor", "startdate": "StartDate",
	"tos": "TOS", "tpmstate0": "TPMState0", "ugid": "UGID", "vendid": "VendorID", "vmgenid": "VMGenID",
	"vmstate": "VMState", "vmstatestorage": "VMStateStorage", "vnet": "VNet", "vnets": "VNets",
	"acl": "ACL", "acme": "ACME", "api": "API", "apiversion": "APIVersion", "apt": "APT",
	"authid": "AuthID", "bios": "BIOS", "bwlimit": "BWLimit", "ca": "CA", "cdrom": "CDROM",
	"cidr": "CIDR", "cidr6": "CIDR6", "cifs": "CIFS", "cloudinit": "CloudInit", "clustername": "ClusterName",
	"cicustom": "CICustom", "cipassword": "CIPassword", "citype": "CIType", "ciupgrade": "CIUpgrade", "ciuser": "CIUser",
	"cpu": "CPU", "cpuinfo": "CPUInfo", "cpulimit": "CPULimit", "cpus": "CPUs", "cpustats": "CPUStats",
	"cputype": "CPUType", "cpuunits": "CPUUnits", "db": "DB", "dhcp": "DHCP", "dns": "DNS",
	"dns1": "DNS1", "dns2": "DNS2", "dns3": "DNS3", "efidisk0": "EFIDisk0", "endtime": "EndTime",
	"exitcode": "ExitCode", "exitstatus": "ExitStatus", "extractconfig": "ExtractConfig", "fs": "FS",
	"fsinfo": "FSInfo", "fstype": "FSType", "groupid": "GroupID", "ha": "HA", "hastate": "HAState",
	"hostpci": "HostPCI", "http": "HTTP", "https": "HTTPS", "id": "ID", "ide": "IDE", "io": "IO",
	"ip": "IP", "ip6": "IP6", "ipam": "IPAM", "ipams": "IPAMs", "ipconfig": "IPConfig", "ips": "IPs",
	"ipset": "IPSet", "ipv4": "IPv4", "ipv6": "IPv6", "iscsi": "ISCSI", "iso": "ISO", "kvm": "KVM",
	"ldap": "LDAP", "lvm": "LVM", "lvmthin": "LVMThin", "lxc": "LXC", "mac": "MAC", "maxcpu": "MaxCPU",
	"maxdisk": "MaxDisk", "maxmem": "MaxMem", "maxswap": "MaxSwap", "maxworkers": "MaxWorkersLegacy",
	"mds": "MDS", "migrateall": "MigrateAll", "monid": "MonID", "mp": "MP", "mtu": "MTU",
	"mtunnel": "MigrationTunnel", "mtunnelwebsocket": "MigrationWebSocket", "netin": "NetIn", "netout": "NetOut",
	"newid": "NewID", "nextid": "NextID", "nfs": "NFS", "nodeid": "NodeID", "numa": "NUMA",
	"nvmeof": "NVMeOF", "oci": "OCI", "onboot": "OnBoot", "openid": "OpenID", "os": "OS", "osd": "OSD",
	"osdid": "OSDID", "ostemplate": "OSTemplate", "ostype": "OSType", "otp": "OTP", "pbs": "PBS", "pci": "PCI",
	"pid": "PID", "poolid": "PoolID", "prunebackups": "PruneBackups", "qemu": "QEMU", "qmpstatus": "QMPStatus",
	"repoid": "RepoID", "roleid": "RoleID", "rootfs": "RootFS", "rrd": "RRD", "rrddata": "RRDData",
	"san": "SAN", "sata": "SATA", "scsi": "SCSI", "scsihw": "SCSIHW", "sdn": "SDN", "sid": "SID",
	"smtp": "SMTP", "snapname": "SnapName", "spiceproxy": "SPICEProxy", "ssh": "SSH", "sshkeys": "SSHKeys",
	"ssl": "SSL", "startall": "StartAll", "starttime": "StartTime", "stopall": "StopAll", "suspendall": "SuspendAll",
	"tcp": "TCP", "termproxy": "TermProxy", "tfa": "TFA", "tls": "TLS", "tokenid": "TokenID",
	"udp": "UDP", "uid": "UID", "upid": "UPID", "url": "URL", "usb": "USB", "userid": "UserID", "uuid": "UUID",
	"vcpus": "VCPUs", "vga": "VGA", "virtio": "VirtIO", "virtiofs": "VirtIOFS", "vlan": "VLAN", "vm": "VM",
	"vmid": "VMID", "vms": "VMs", "vncproxy": "VNCProxy", "vncshell": "VNCShell", "vncticket": "VNCTicket",
	"vncwebsocket": "VNCWebSocket", "volid": "VolID", "vrf": "VRF", "vzdump": "VZDump", "wakeonlan": "WakeOnLAN",
	"websocket": "WebSocket", "wwid": "WWID", "zfs": "ZFS",
}

func identifier(name string) string {
	if name == "numa[n]" {
		return "NUMANodes"
	}
	var b strings.Builder
	for _, word := range strings.FieldsFunc(strings.TrimSuffix(name, "[n]"), func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == '/'
	}) {
		if spelling := spellings[word]; spelling != "" {
			b.WriteString(spelling)
		} else {
			b.WriteString(strings.ToUpper(word[:1]))
			b.WriteString(word[1:])
		}
	}
	return b.String()
}

var actionNames = map[string]string{
	"GET /qemu": "VMs", "POST /qemu": "CreateVM",
	"GET /lxc": "Containers", "POST /lxc": "CreateContainer",
	"GET /storage":               "Storages",
	"GET /status/manager_status": "ManagerStatus", "PUT /disks/wipedisk": "WipeDisk",
	"POST /vnets/{vnet}/ips": "CreateVNetIP", "PUT /vnets/{vnet}/ips": "UpdateVNetIP",
	"DELETE /vnets/{vnet}/ips": "DeleteVNetIP", "GET /dns/{dns}": "DNSProvider",
	"PUT /dns/{dns}": "UpdateDNSProvider", "DELETE /dns/{dns}": "DeleteDNSProvider",
	"GET /prefix-lists/{id}/entries":              "PrefixListEntries",
	"GET /prefix-lists/{id}/entries/{url_seq}":    "PrefixListEntry",
	"PUT /prefix-lists/{id}/entries/{url_seq}":    "UpdatePrefixListEntry",
	"DELETE /prefix-lists/{id}/entries/{url_seq}": "DeletePrefixListEntry",
	"GET /route-maps/entries":                     "AllRouteMapEntries", "GET /route-maps/entries/{route-map-id}": "RouteMapEntries",
	"GET /route-maps/entries/{route-map-id}/entry/{order}":    "RouteMapEntry",
	"PUT /route-maps/entries/{route-map-id}/entry/{order}":    "UpdateRouteMapEntry",
	"DELETE /route-maps/entries/{route-map-id}/entry/{order}": "DeleteRouteMapEntry",
	"POST /status": "Command", "POST /config": "UpdateConfigAsync",
	"GET /snapshot": "Snapshots", "POST /snapshot": "CreateSnapshot",
	"DELETE /snapshot/{snapname}": "DeleteSnapshot", "POST /snapshot/{snapname}/rollback": "Rollback",
	"GET /migrate": "MigrationPreconditions", "POST /migrate": "Migrate",
	"PUT /resize": "Resize", "PUT /unlink": "Unlink", "PUT /sendkey": "SendKey",
	"GET /content/{volume}": "Volume", "POST /content/{volume}": "CopyVolume",
	"PUT /content/{volume}": "UpdateVolume", "DELETE /content/{volume}": "DeleteVolume",
	"POST /content": "Allocate", "GET /prunebackups": "PreviewPrune", "DELETE /prunebackups": "PruneBackups",
	"POST /vzdump": "Backup", "POST /ticket": "CreateTicket", "POST /vncticket": "VerifyVNCTicket",
	"GET /{storage}": "Config", "PUT /{storage}": "Update", "DELETE /{storage}": "Delete",
	"DELETE /network": "RevertNetwork", "PUT /network": "ReloadNetwork",
	"POST /network": "CreateInterface", "GET /network/{iface}": "Interface",
	"DELETE /network/{iface}": "DeleteInterface", "PUT /network/{iface}": "UpdateInterface",
	"POST /users/{userid}/token/{tokenid}": "CreateToken", "GET /users/{userid}/token/{tokenid}": "Token",
	"DELETE /users/{userid}/token/{tokenid}": "DeleteToken", "PUT /users/{userid}/token/{tokenid}": "UpdateToken",
	"GET /users/{userid}/token": "Tokens", "POST /config/join": "Join", "GET /config/join": "JoinInfo",
	"POST /groups/{group}":      "CreateGroupRule",
	"GET /groups/{group}/{pos}": "GroupRule", "PUT /groups/{group}/{pos}": "UpdateGroupRule",
	"DELETE /groups/{group}/{pos}": "DeleteGroupRule", "POST /aliases": "CreateAlias",
	"GET /ipset/{name}": "IPSetEntries", "POST /ipset/{name}": "AddIPSetEntry",
	"GET /ipset/{name}/{cidr}": "IPSetEntry", "PUT /ipset/{name}/{cidr}": "UpdateIPSetEntry",
	"DELETE /ipset/{name}/{cidr}": "DeleteIPSetEntry", "DELETE /ipset/{name}": "DeleteIPSet",
	"POST /prefix-lists/{id}/entries": "CreatePrefixListEntry", "POST /route-maps/entries": "CreateRouteMapEntry",
	"POST /hosts": "WriteHosts", "POST /aplinfo": "DownloadTemplate",
	"POST /subscription": "RefreshSubscription", "POST /apt/update": "RefreshAPT",
	"POST /apt/repositories": "ChangeRepository", "PUT /apt/repositories": "AddRepository",
}

func methodName(r resource, method, path string, hasGet bool) string {
	if path == "" {
		switch {
		case r.Name == "Task" && method == "DELETE":
			return "Stop"
		case r.Name == "GuestAgent" && method == "POST":
			return "Command"
		case r.Name == "SDN" && method == "PUT":
			return "Apply"
		case (r.Name == "Storage" || r.Name == "Pools") && method == "GET":
			return "List"
		}
		return map[string]string{"GET": "Index", "PUT": "Update", "POST": "Create", "DELETE": "Delete"}[method]
	}
	if r.Name == "Cluster" && method == "POST" && path == "/config" {
		return "Create"
	}
	if r.Name == "Cluster" && path == "/qemu" {
		return "QEMU"
	}
	if r.Name == "ClusterFirewall" && method == "GET" && path == "/groups/{group}" {
		return "GroupRules"
	}
	if r.Name == "VM" || r.Name == "Container" {
		if path == "/status" {
			return "StatusIndex"
		}
		path = strings.TrimPrefix(path, "/status")
		if method == "GET" && path == "/current" {
			return "Status"
		}
	}
	if name := actionNames[method+" "+path]; name != "" {
		return name
	}
	var stem string
	parts := strings.Split(path[1:], "/")
	for i, part := range parts {
		if !strings.HasPrefix(part, "{") {
			stem += identifier(part)
		} else if i == len(parts)-1 {
			switch {
			case strings.HasSuffix(stem, "Aliases"):
				stem = strings.TrimSuffix(stem, "es")
			case strings.HasSuffix(stem, "Entries"):
				stem = strings.TrimSuffix(stem, "ies") + "y"
			case strings.HasSuffix(stem, "s"):
				stem = strings.TrimSuffix(stem, "s")
			default:
				stem += "By" + identifier(strings.Trim(part, "{}"))
			}
		}
	}
	switch method {
	case "POST":
		if hasGet || strings.HasSuffix(path, "}") {
			return "Create" + strings.TrimSuffix(stem, "s")
		}
	case "PUT":
		return "Update" + stem
	case "DELETE":
		return "Delete" + stem
	}
	return stem
}
