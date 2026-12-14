#!/bin/bash
# Launch a unique, offline cluster and export only the validated report.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
readonly iso=proxmox-ve_9.3-1.iso
readonly digest=cc4fc97b9ac3a5712ad5b665195753571923a18e11f5c2ebb113fdc29a50bd36
export LAB_PROFILE="${1:-ceph}"
case "${LAB_PROFILE}" in
  single) target=runtime; memory=4608; export LAB_LIMIT=5g ;;
  cluster) target=runtime; memory=8192; export LAB_LIMIT=9g ;;
  ceph) target=ceph; memory=9216; export LAB_LIMIT=10g ;;
  full) target=full; memory=18432; export LAB_LIMIT=19g ;;
  *) echo 'Usage: bash lab/run.sh [single|cluster|ceph|full]' >&2; exit 2 ;;
esac
if [[ "$(uname -sm)" != 'Linux x86_64' || ! -w /dev/kvm ]] ||
    ! grep -qsE '^(1|Y)$' /sys/module/kvm_{amd,intel}/parameters/nested; then
  echo 'Linux amd64 with writable /dev/kvm and nested KVM is required.' >&2
  exit 1
fi
if (( $(awk '/^MemAvailable:/ {print int($2/1024)}' /proc/meminfo) < memory )); then
  echo "At least ${memory} MiB of available RAM required." >&2
  exit 1
fi
if command -v docker >/dev/null && docker compose version >/dev/null; then
  engine=docker
  compose=(docker compose)
elif command -v podman-compose >/dev/null; then
  engine=podman
  compose=(podman-compose)
else
  echo 'Install Docker Compose or Podman Compose.' >&2
  exit 1
fi
tmp="$(mktemp -d /var/tmp/pve-sdk-lab.XXXXXXXXXX)"
project="pvesdk$(openssl rand -hex 8)"
report="${PVE_LAB_REPORT:-/var/tmp/${project}.json}"
if [[ -e "${report}" || -L "${report}" || ! -w "$(dirname "${report}")" ]]; then
  rmdir "${tmp}"
  echo 'Use a new report path in a writable directory.' >&2
  exit 1
fi
export LAB_IMAGE="localhost/pve-sdk-lab:${target}"
LAB_KVM_GROUP="$(stat -c %g /dev/kvm)"
export LAB_KVM_GROUP
export LAB_BINARY="${tmp}/runner"
export LAB_SCHEMA="${tmp}/schema.json"
export LAB_MEDIA="${tmp}/${iso}"
export LAB_OUTPUT="${tmp}/output"
compose+=(-p "${project}" -f lab/compose.yaml)
started=false
cleanup() {
  local rc=$1
  trap - EXIT INT TERM HUP
  if [[ "${started}" == true ]]; then
    "${compose[@]}" down --volumes --timeout 30 || rc=1
  fi
  rm -f "${LAB_MEDIA}" "${LAB_BINARY}" "${LAB_SCHEMA}" \
    "${LAB_OUTPUT}/report.json" "${LAB_OUTPUT}/report.tmp"
  rmdir "${LAB_OUTPUT}" "${tmp}" || rc=1
  exit "${rc}"
}
mkdir "${LAB_OUTPUT}"
trap 'cleanup "$?"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP
if [[ -n "${PVE_LAB_ISO:-}" ]]; then
  [[ -f "${PVE_LAB_ISO}" ]] || exit 1
  cp --reflink=auto "${PVE_LAB_ISO}" "${LAB_MEDIA}"
else
  curl -q --fail --silent --show-error --location --proto '=https' \
    --max-time 1800 --retry 2 -o "${LAB_MEDIA}" \
    "https://enterprise.proxmox.com/iso/${iso}"
fi
printf '%s  %s\n' "${digest}" "${LAB_MEDIA}" | sha256sum --check --status
cp internal/generate/schema.json "${LAB_SCHEMA}"
CGO_ENABLED=0 go build -trimpath -o "${LAB_BINARY}" ./internal/pvelab
# The outer directory is private. Container root has no DAC override.
chmod 755 "${LAB_BINARY}"
chmod 644 "${LAB_MEDIA}" "${LAB_SCHEMA}"
chmod 733 "${LAB_OUTPUT}"
if [[ -n "${PVE_LAB_IMAGE_ID:-}" ]]; then
  image_id="$("${engine}" image inspect --format '{{.Id}}' "${LAB_IMAGE}")"
  if [[ ! "${PVE_LAB_IMAGE_ID}" =~ ^sha256:[a-f0-9]{64}$ ||
        "sha256:${image_id#sha256:}" != "${PVE_LAB_IMAGE_ID}" ]]; then
    echo 'Local lab image does not match the required image ID.' >&2
    exit 1
  fi
else
  "${engine}" build --target "${target}" -t "${LAB_IMAGE}" -f lab/Dockerfile lab
fi
started=true
rc=0
timeout --kill-after=60s 55m "${compose[@]}" up --no-build \
  --abort-on-container-exit --exit-code-from lab || rc=$?
if [[ ! -f "${LAB_OUTPUT}/report.json" || -L "${LAB_OUTPUT}/report.json" ]]; then
  echo 'Lab stopped before producing a report.' >&2
  exit 1
fi
"${LAB_BINARY}" verify "${LAB_SCHEMA}" "${LAB_OUTPUT}/report.json" \
  "${LAB_PROFILE}" "${report}" || rc=1
printf 'Report destination: %s\n' "${report}"
cleanup "${rc}"
