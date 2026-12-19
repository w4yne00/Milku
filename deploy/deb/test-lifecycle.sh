#!/bin/bash
# Run as root only in a fresh, network-disabled Ubuntu 24.04 Docker container.
set -euo pipefail
[[ $EUID == 0 && -f /.dockerenv && $(ls /sys/class/net) == lo && ! -d /run/systemd/system ]]
[[ ! -e /var/lib/milku && ! -e /var/lib/milku-recovery && ! -e /etc/milku && ! -e /opt/milku ]]
cd /tests
export DPKG_MAINTSCRIPT_PACKAGE=milku
mkdir -p /opt/milku/share/{doc,liblangtag/common/test} /usr/lib/systemd/system
touch /opt/milku/share/{UTC,doc/docreader.env,liblangtag/a.xml,liblangtag/common/test/b.xml}
cp milku.service /usr/lib/systemd/system/
install -m 755 run.sh /opt/milku/run
reject() {
    if "$@" > /tmp/output 2>&1; then
        echo "Unexpected success: $*" >&2
        exit 1
    fi
}

useradd --system --user-group --home-dir /var/lib/milku --no-create-home --shell /bin/bash milku
reject sh postinst configure
test ! -e /etc/milku/milku.env
usermod -s /usr/sbin/nologin milku
useradd --system --no-create-home --groups milku other
reject sh postinst configure
usermod -G '' other
sh postinst configure
config=/etc/milku/milku.env
test "$(stat -c '%U:%G:%a' "$config")" = root:milku:640
cp -p "$config" /root/original
chmod 644 "$config"
reject sh postinst configure 1
chmod 640 "$config"
sed -i '/^GRPC_AUTH_TOKEN=/d' "$config"
reject sh postinst configure 1
cp -p /root/original "$config"
mv "$config" /root/backup
ln -s /root/backup "$config"
reject sh postinst configure 1
unlink "$config"
reject sh postinst configure 1
mkdir /var/lib/milku/postgres
touch /var/lib/milku/postgres/interrupted
reject sh postinst configure
test ! -e "$config"
mv /root/backup "$config"
sh postinst configure 1
cmp /root/original "$config"

# A foreground instance holds the same lock as the systemd supervisor.
runuser -u milku -- touch /var/lib/milku/run.lock
exec 9</var/lib/milku/run.lock
flock -n 9
reject sh prerm remove
reject sh prerm upgrade 2
reject sh prerm failed-upgrade 1 2
exec 9<&-
sh prerm upgrade 2

# Exercise Ubuntu's actual deb-systemd-* helpers with a simulated service manager.
mkdir -p /run/systemd/system
cat > /usr/local/bin/systemctl <<'SH'
#!/bin/sh
case " $* " in
    *" daemon-reload "*) ;;
    *" is-enabled "*) test -L /etc/systemd/system/multi-user.target.wants/milku.service && echo enabled ;;
    *" is-active "*) test -e /run/active ;;
    *" start "*) touch /run/active ;;
    *" stop "*) rm -f /run/active ;;
    *) echo "Unexpected systemctl $*" >&2; exit 1 ;;
esac
SH
chmod 755 /usr/local/bin/systemctl
wants=/etc/systemd/system/multi-user.target.wants/milku.service
test -L "$wants"
printf '#!/bin/sh\nexit 101\n' > /usr/sbin/policy-rc.d
chmod 755 /usr/sbin/policy-rc.d
sh postinst configure
test ! -e /run/active
touch /run/active
reject sh prerm upgrade 2
test -e /run/active
printf '#!/bin/sh\nexit 0\n' > /usr/sbin/policy-rc.d
sh prerm upgrade 2
test ! -e /run/active
sh postinst configure 1
test -e /run/active
sh prerm upgrade 3
sh postinst abort-upgrade 3
test -e /run/active
rm /run/active
sh prerm upgrade 3
sh postinst configure 2
test ! -e /run/active
unlink "$wants"
sh prerm upgrade 4
sh postinst configure 3
test ! -L "$wants"
test ! -e /run/active

sh prerm remove
sh postrm remove
cmp /root/original "$config"
sh postinst configure 4
test ! -L "$wants"
test ! -e /run/active
sh prerm remove
sh postrm remove
sh postrm purge
saved=/var/lib/milku-recovery/milku.env
test ! -e "$config"
test -f /var/lib/milku/postgres/interrupted
test "$(stat -c '%U:%G:%a' "$saved")" = root:root:600
cmp /root/original "$saved"
reject sh postinst configure
install -o root -g milku -m 640 "$saved" "$config"
sh postinst configure
cmp /root/original "$config"
sh prerm remove
sh postrm remove
echo '# customized' >> "$config"
reject sh postrm purge
cmp /root/original "$saved"
grep -q '^# customized' "$config"
mv "$saved" /root/archive
sh postrm purge
grep -q '^# customized' "$saved"
echo 'PASS: dedicated account, configuration, upgrade, policy, removal and key recovery'
