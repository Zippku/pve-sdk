#!/bin/bash
# Keep Debian, PBS and PVE package sets in separate offline indexes.
set -euo pipefail
echo 'deb [signed-by=/usr/share/keyrings/proxmox.gpg] https://download.proxmox.com/debian/pbs trixie pbs-no-subscription' > /etc/apt/sources.list.d/pbs.list
apt-get -o APT::Update::Error-Mode=any update
apt-get install -y --no-install-recommends dpkg-dev xorriso

packages() {
  local directory="/tools/$1"
  shift
  mkdir -p "${directory}/partial"
  apt-get -o Dir::Cache::archives="${directory}" --download-only -y \
    --no-install-recommends install "$@"
  (cd "${directory}" && dpkg-scanpackages . /dev/null | gzip > Packages.gz)
}

packages common dnsmasq-base
packages primary nfs-kernel-server slapd ldap-utils pdns-server \
  pdns-backend-sqlite3 sqlite3 tgt docker-registry python3-bcrypt umoci
packages backup proxmox-backup-server samba smbclient libsmbclient0
curl -fsSL --proto '=https' -o /step.tgz \
  https://github.com/smallstep/certificates/releases/download/v0.30.2/step-ca_linux_amd64.tar.gz
echo '1726ee7b6a24c67abb8c9e96ad671623b29b3d34f6a712f7087495f31331e54b  /step.tgz' | sha256sum -c -
tar -xOzf /step.tgz step-ca_linux_amd64/step-ca > /tools/step-ca
template=alpine-3.24-default_20261105_amd64.tar.xz
digest=5f2ab800b1cf9b9eed768b0cd4b4c395d5bc00a7eda7a185c89111067a25e7ce28d86ffb6d1b3f3181d43d9935e708c713f6b3937f39a5f2839cb56214889c8b
curl -fsSL --proto '=https' -o "/tools/${template}" \
  "https://download.proxmox.com/images/system/${template}"
printf '%s  %s\n' "${digest}" "/tools/${template}" | sha512sum -c -
xorriso -as mkisofs -V SDKSERVICES -r -o /services.iso /tools
