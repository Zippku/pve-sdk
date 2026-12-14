#!/bin/sh
# Private CA and issuer. No identity files leave this guest.
set -eu
umask 077
mkdir /run/identity
cd /run/identity
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
  -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -subj /CN=LabCA -keyout root.key -out root.crt -days 2
issue() {
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
    -subj "/CN=$1" -keyout "$1.key" -out request
  echo "$2" > extensions
  openssl x509 -req -in request -CA root.crt -CAkey root.key \
    -CAcreateserial -out "$1.crt" -extfile extensions -days 1
}
issue intermediary 'basicConstraints=critical,CA:TRUE,pathlen:0
keyUsage=critical,keyCertSign,cRLSign'
issue localhost 'subjectAltName=DNS:localhost,DNS:pve1.lab.invalid,IP:127.0.0.1,IP:10.73.0.11'
install -m 644 root.crt /usr/local/share/ca-certificates/sdk-root.crt
update-ca-certificates
cat > ca.json <<'EOF'
{
  "root": "root.crt", "crt": "intermediary.crt", "key": "intermediary.key",
  "address": ":8447", "dnsNames": ["localhost", "pve1.lab.invalid", "10.73.0.11"],
  "db": {"type": "badgerv2", "dataSource": "/run/identity/db"},
  "authority": {"provisioners": [{"type": "ACME", "name": "lab"}]}
}
EOF
systemd-run -q --unit=lab-ca --working-directory=/run/identity \
  /usr/local/bin/step-ca ca.json
openssl rand -hex 24 > client
openssl rand -hex 24 > login
hash=$(python3 -c 'import bcrypt; print(bcrypt.hashpw(open("login","rb").read().strip(),bcrypt.gensalt()).decode())')
cat > dex.yaml <<EOF
issuer: https://localhost:8542
storage:
  type: memory
web:
  https: 127.0.0.1:8542
  tlsCert: /run/identity/localhost.crt
  tlsKey: /run/identity/localhost.key
oauth2:
  skipApprovalScreen: true
enablePasswordDB: true
staticClients:
  - id: sdk
    name: SDK
    secret: $(cat client)
    redirectURIs: ['https://localhost:8542/callback']
staticPasswords:
  - email: 'login@lab.invalid'
    hash: '$hash'
    username: 'labuser'
    userID: '175483a6-c257-4e3d-9023-cfd4fd494017'
EOF
systemd-run -q --unit=lab-issuer --working-directory=/run/identity \
  /usr/local/bin/dex serve dex.yaml
mkdir /srv/oci
cat > registry.yml <<'EOF'
version: 0.1
storage:
  filesystem:
    rootdirectory: /srv/oci
http:
  addr: 127.0.0.1:9445
  tls:
    certificate: /run/identity/localhost.crt
    key: /run/identity/localhost.key
EOF
systemd-run -q --unit lab-registry /usr/bin/docker-registry serve /run/identity/registry.yml
umoci init --layout /srv/fixture
umoci new --image /srv/fixture:latest
gzip -dc /var/lib/vz/template/cache/guest.tar.gz > /run/identity/rootfs.tar
umoci raw add-layer --image /srv/fixture:latest rootfs.tar
curl --retry 8 --retry-connrefused --retry-delay 1 -fsS https://localhost:9445/v2/ >/dev/null
skopeo copy oci:/srv/fixture:latest docker://localhost:9445/lab/fixture:latest
