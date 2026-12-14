#!/bin/sh
set -eu
export DEBIAN_FRONTEND=noninteractive
mkdir -p /mnt/services
systemctl stop pve-daily-update.timer
mount -o ro /dev/disk/by-label/SDKSERVICES /mnt/services
cd /mnt/services

packages() {
  printf 'deb [trusted=yes] file:/mnt/services/%s ./\n' "$1" >/run/services.list
  shift
  apt update >/dev/null
  apt install -y --no-install-recommends --no-remove "$@" >/dev/null
}

apt() {
  apt-get -o Dir::Etc::sourcelist=/run/services.list \
    -o Dir::Etc::sourceparts=- -o APT::Update::Error-Mode=any "$@"
}

packages common dnsmasq-base
case "$(hostname -s)" in
  pve1)
    packages primary nfs-kernel-server slapd ldap-utils pdns-server \
      pdns-backend-sqlite3 sqlite3 tgt docker-registry python3-bcrypt umoci
    install -m 755 step-ca dex /usr/local/bin/
    ;;
  pve2)
    packages backup proxmox-backup-server samba smbclient libsmbclient0
    mkdir /srv/labshare
    printf '\n[labshare]\npath = /srv/labshare\nread only = yes\nguest ok = yes\n' >>/etc/samba/smb.conf
    systemctl restart smbd
    proxmox-backup-manager datastore create lab /srv/backup
    exit 0
    ;;
  pve3) exit 0 ;;
  *) exit 1 ;;
esac

mkdir -p /srv/export /etc/exports.d
echo '/srv/export 10.73.0.0/24(ro,sync,no_subtree_check)' >/etc/exports.d/lab.exports
exportfs -ra
systemctl start tgt
tgtadm --lld iscsi --mode target --op new --tid 1 --targetname iqn.2026-01.invalid.lab:sdk
tgtadm --lld iscsi --mode target --op bind --tid 1 -I 10.73.0.11
modprobe nvmet_tcp
cd /sys/kernel/config/nvmet
nqn=nqn.2026-01.invalid.lab:sdk
mkdir "subsystems/${nqn}" ports/1
echo 1 >"subsystems/${nqn}/attr_allow_any_host"
echo ipv4 >ports/1/addr_adrfam
echo tcp >ports/1/addr_trtype
echo 4420 >ports/1/addr_trsvcid
echo 10.73.0.11 >ports/1/addr_traddr
ln -s "${PWD}/subsystems/${nqn}" ports/1/subsystems/
dir="subsystems/${nqn}/namespaces/1"
mkdir "${dir}"
truncate -s 32M /var/tmp/ns.img
echo /var/tmp/ns.img >"${dir}/device_path"
echo 1 >"${dir}/enable"
nvme connect -t tcp -a 10.73.0.11 -s 4420 -n "${nqn}"

sqlite3 /var/lib/powerdns/lab.sqlite3 </usr/share/pdns-backend-sqlite3/schema/schema.sqlite3.sql
chown pdns:pdns /var/lib/powerdns/lab.sqlite3
umask 077
{
  printf '%s\n' 'launch=gsqlite3' 'gsqlite3-database=/var/lib/powerdns/lab.sqlite3' \
    'api=yes' 'webserver=yes' 'local-address=127.0.0.1' 'local-port=5353'
  echo "api-key=$(openssl rand -hex 16)"
} >/etc/powerdns/pdns.d/lab.conf
chown pdns:pdns /etc/powerdns/pdns.d/lab.conf
systemctl restart pdns
systemctl start frr

mkdir -p /srv/dist/images/system /var/lib/labstore/import
cp /mnt/services/alpine-*.tar.xz /srv/dist/images/system/
printf '127.0.0.1 download.proxmox.com\n10.73.0.13 pve3.lab.invalid\n' >>/etc/hosts
systemd-run -q --unit=labdist --working-directory=/srv/dist \
  /usr/bin/python3 -m http.server 80 --bind 127.0.0.1
systemd-run -q --unit=labmedia --working-directory=/var/lib/vz/template/iso \
  /usr/bin/python3 -m http.server 8812 --bind 127.0.0.1
cat > /var/lib/labstore/import/sdk.ovf <<'EOF'
<Envelope xmlns="http://schemas.dmtf.org/ovf/envelope/1" xmlns:ovf="http://schemas.dmtf.org/ovf/envelope/1"
          xmlns:rasd="http://schemas.dmtf.org/wbem/wscim/1/cim-schema/2/CIM_ResourceAllocationSettingData">
  <VirtualSystem ovf:id="labovf">
    <Name>labovf</Name>
    <OperatingSystemSection ovf:id="36"/>
    <VirtualHardwareSection>
      <Item><rasd:ResourceType>3</rasd:ResourceType><rasd:VirtualQuantity>1</rasd:VirtualQuantity></Item>
      <Item><rasd:ResourceType>4</rasd:ResourceType><rasd:VirtualQuantity>512</rasd:VirtualQuantity></Item>
    </VirtualHardwareSection>
  </VirtualSystem>
</Envelope>
EOF
