FROM docker.io/library/debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS base
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && curl -fsS https://enterprise.proxmox.com/debian/proxmox-archive-keyring-trixie.gpg -o /usr/share/keyrings/proxmox.gpg \
    && echo '136673be77aba35dcce385b28737689ad64fd785a797e57897589aed08db6e45  /usr/share/keyrings/proxmox.gpg' | sha256sum -c - \
    && echo 'deb [signed-by=/usr/share/keyrings/proxmox.gpg] https://download.proxmox.com/debian/pve trixie pve-no-subscription' > /etc/apt/sources.list.d/pve.list \
    && apt-get -o APT::Update::Error-Mode=any update

FROM base AS guests
RUN apt-get install -y --no-install-recommends busybox-static cpio grub-pc-bin grub-common passwd qemu-guest-agent xorriso \
    && apt-get download "$(apt-cache depends linux-image-cloud-amd64 | awk '/Depends: linux-image-/{print $2;exit}')" \
    && dpkg-deb -x linux-image-*.deb /kernel
COPY guest.sh guest-init container-init /build/
RUN bash /build/guest.sh

FROM base AS packages
COPY ceph.sh /build/
RUN bash /build/ceph.sh

FROM base AS runtime
RUN apt-get install -y --no-install-recommends openssh-client openssl proxmox-auto-install-assistant qemu-system-x86 qemu-utils xorriso \
    && mkdir /work /out /media/lab
COPY --from=guests /images/ /media/lab/
WORKDIR /work
ENTRYPOINT ["/runner"]

FROM runtime AS ceph
COPY --from=packages /ceph.iso /media/lab/ceph.iso

FROM ghcr.io/dexidp/dex@sha256:65b72ca0f4b0bf6d4ada84ec21da8851782563404ac7b8f926923d27ceced9ab AS dex
FROM base AS services
COPY --from=dex /usr/local/bin/dex /tools/dex
COPY services.sh /build/
RUN bash /build/services.sh

FROM ceph AS full
COPY --from=services /services.iso /media/lab/services.iso
