#!/bin/bash
# Package a local APT source for the offline PVE nodes.
set -euo pipefail
echo 'deb [signed-by=/usr/share/keyrings/proxmox.gpg] https://download.proxmox.com/debian/ceph-tentacle trixie no-subscription' > /etc/apt/sources.list.d/ceph.list
apt-get -o APT::Update::Error-Mode=any update
apt-get install -y --no-install-recommends dpkg-dev xorriso
mkdir -p /repo/partial
apt-get -o Dir::Cache::archives=/repo --download-only -y --no-install-recommends \
  install ceph-mon ceph-mgr ceph-osd ceph-volume ceph-mds
cd /repo
dpkg-scanpackages . /dev/null | gzip -9 > Packages.gz
xorriso -as mkisofs -V SDKCEPH -r -o /ceph.iso .
