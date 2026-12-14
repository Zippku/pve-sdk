#!/bin/bash
# Build throwaway guests without pulling preconfigured cloud images.
set -euo pipefail

mkdir -p /images /iso/boot/grub /ram/{bin,dev,proc,sys,run,tmp,etc,sbin,usr/sbin}
grep -q '^CONFIG_VIRTIO_PCI=y$' /kernel/boot/config-*
grep -q '^CONFIG_VIRTIO_CONSOLE=y$' /kernel/boot/config-*
cp /kernel/boot/vmlinuz-* /iso/boot/linux
cp /usr/bin/busybox /ram/bin/
cp /build/guest-init /ram/init
chmod 755 /ram/init
for applet in sh mount sleep; do
  ln -s busybox "/ram/bin/${applet}"
done
printf 'root:x:0:0:Root:/root:/bin/sh\nlab:x:1000:1000:Lab:/tmp:/bin/sh\n' > /ram/etc/passwd
printf 'root:x:0:\nlab:x:1000:\n' > /ram/etc/group
printf 'lab:!:19000:0:99999:7:::\n' > /ram/etc/shadow
chmod 600 /ram/etc/shadow
cp /usr/sbin/chpasswd /ram/usr/sbin/
cp /etc/login.defs /ram/etc/
cat > /ram/sbin/shutdown <<'EOF'
#!/bin/sh
sleep 1
case " $* " in
  *' -r '*) exec /bin/busybox reboot -f ;;
  *) exec /bin/busybox poweroff -f ;;
esac
EOF
chmod 755 /ram/sbin/shutdown
agent="$(command -v qemu-ga)"
cp "${agent}" /ram/bin/qemu-ga
ldd "${agent}" /usr/sbin/chpasswd | awk '/=> \// {print $3} $1 ~ /^\/.*ld-linux/ {print $1}' | sort -u > /libs
while read -r file; do
  cp -L --parents "${file}" /ram
done < /libs
cd /ram
find . -print0 | cpio --null -o -H newc | gzip -1 > /iso/boot/initrd
cat > /iso/boot/grub/grub.cfg <<'EOF'
set timeout=0
menuentry 'PVE SDK guest' {
  linux /boot/linux console=ttyS0 quiet
  initrd /boot/initrd
}
EOF
grub-mkrescue -o /images/agent.iso /iso

mkdir -p /ct/{bin,sbin,dev,proc,sys,run,tmp,root,etc,usr/bin,var/log}
cp /usr/bin/busybox /ct/bin/
touch /ct/tmp/stdin
ln -s busybox /ct/bin/sh
cp /build/container-init /ct/sbin/init
chmod 755 /ct/sbin/init
printf 'root:x:0:0:root:/root:/bin/sh\n' > /ct/etc/passwd
printf 'root:x:0:\n' > /ct/etc/group
tar --numeric-owner -C /ct -czf /images/guest.tar.gz .
