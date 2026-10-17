#!/bin/bash
set -euo pipefail

# ===========================================================================
caddy_user=andreyvit
caddy_plugins=http.cache,http.cgi,http.cors,http.expires,http.filter,http.forwardproxy,http.git,http.ipfilter,http.mailout,http.minify,http.ratelimit,http.webdav
gogs_user=andreyvit
gogs_version=0.12.10

# ===========================================================================
upgrading=false
test "${1-}" = "--upgrade" && { upgrading=true; shift; }
hostname="${1-}"
test "${hostname/.*}" = "$hostname" && { echo "** hostname expected."; exit 1; }

# ===========================================================================
is_root=false
test "$(id -u)" = 0 && is_root=true

STEP() { echo; echo "=== $* ==="; }
DO() { echo "$ $@"; "$@"; }
SUDOCMD=sudo
$is_root && SUDOCMD=
SUDO() { echo "# $@"; $SUDOCMD "$@"; }

export DEBIAN_FRONTEND=noninteractive
# solves Perl complaining about invalid locales
export LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8

interimdir=~/interim.serverconf/
mkdir -p $interimdir

define_group() {
    local groupname=$1
    if ! getent group $groupname &>/dev/null; then
        SUDO groupadd --system $groupname
    fi
}
define_user() {
    local username=$1 groups="$2"
    if ! id "$username" &>/dev/null; then
        SUDO useradd -s /bin/bash -m -G "$groups" $username
    else
        SUDO usermod -G "$groups" $username
    fi
    test -d /home/$username/.ssh || SUDO install -d -m700 -o$username -g$username /home/$username/.ssh
}
checksum() { sha512sum $1 | cut -f1 '-d '; }

# ===========================================================================
if $is_root; then
    STEP "Enabling passwordless sudo"
    SUDO perl -i -pe 's/ALL\) ALL/ALL) NOPASSWD:ALL/' /etc/sudoers
fi

# ===========================================================================
STEP "Configuring sshd"
prior_sum="$(checksum /etc/ssh/sshd_config)"
SUDO perl -i -pe 's/^#?PasswordAuthentication .*$/PasswordAuthentication no/' /etc/ssh/sshd_config
if test "$prior_sum" != "$(checksum /etc/ssh/sshd_config)"; then
    SUDO /usr/sbin/sshd -t
    SUDO service ssh restart
fi

# ===========================================================================
STEP "installing packages"
if $upgrading; then
    SUDO apt-get update
fi
SUDO apt install -qy debconf-utils man apt-transport-https software-properties-common ca-certificates gnupg2 curl wget gnupg figlet tree mosh ntp mtr htop glances fail2ban ufw logwatch nodejs npm git rtorrent

# need_second_sources_update=false
# if ! test -f /usr/share/keyrings/plex.gpg; then
#     curl -fsSL https://downloads.plex.tv/plex-keys/PlexSign.key | gpg --dearmor | SUDO install -m644 -groot -oroot /dev/stdin /usr/share/keyrings/plex.gpg
# fi
# if ! test -f /etc/apt/sources.list.d/plexmediaserver.list; then
#     echo deb [signed-by=/usr/share/keyrings/plex.gpg] https://downloads.plex.tv/repo/deb public main | SUDO install -m644 -groot -oroot /dev/stdin /etc/apt/sources.list.d/plexmediaserver.list
#     need_second_sources_update=true
# fi
#
# $need_second_sources_update && SUDO apt-get update
#
# SUDO apt install -qy plexmediaserver

# ===========================================================================
STEP "User accounts"
define_group admin
define_group dummy
define_user andreyvit admin
define_user plex dummy

SUDO install -m600 -o root -g root /dev/stdin /root/.ssh/authorized_keys <<EOF
ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAACAQC+0QKFkwIsWe1M2vGpC7muP18C1BcYd8q2b0p/DQSjW2eT43/TnzZk2OQa8d4AfZjnkEYjZOCVYQF4/U0+EQsHW45c+SX2mNIDdU/IpR/F/GtvJogJEFvib+mIYp2ED9N4IYiwHqS0ygI32pmObsPTa0j3AsO0ExuOzseE7cNPFy0iDxj85gT+zp/D5pZcG5n64UwAyyGHrzHwGsOfK6EjgBVpD3Y5PqLS/4krB3ynSeSptmPLzP/v+tWgLTxYAUlcxr9p7JrC2fBYDlbFxE/7pyryrguNf4IkftQLHJWz3PQ++wNCeIqFRBeQoWBbhOOwF4ZNNArSLEuJFzM+WzKBpkHzRtMifJCDx3CNs8YeSLsAvtU/VEoouH1Cco4rtfiuwsCBcNM25d7eWSnG4h9loTTq4AAWxHddQ4KKGiKnlpBn3/W80XG1LPzMuWoXbYn7gxHiEtGz9IXw/ubvNn/96esfXinzwky0Zl4r1LS61XEakRTmoyO2UXWztePdqPRU9yC2fMbAFbWJDi2s/BvbKlVvH/7w4OpV2CXv5BG/vihBzXXpixBN0x0pZz2pdUE9y9FPGGI/r22Zu6OOr2O6kWbC2hlDKtYLVGavknXNS3/7k4VFICH6wKHk9XOLT52rklt3399bQAZ3t7y5x4HoHvt2+GXOsH6GV3aaRMZ49Q== andreyvit@imac2016jun
EOF
SUDO chmod 700 /home/andreyvit/.ssh
SUDO install -m600 -o andreyvit -g andreyvit /root/.ssh/authorized_keys /home/andreyvit/.ssh/authorized_keys
# SUDO install -d -m750 -g plex -o plex /var/lib/plexmediaserver
# SUDO install -d -m700 -g plex -o plex /var/lib/plexmediaserver/.ssh
# SUDO install -m600 -o plex -g plex /root/.ssh/authorized_keys /var/lib/plexmediaserver/.ssh/authorized_keys
# SUDO chsh -s /bin/bash plex

# ===========================================================================
STEP "setting hostname"
if ! test "$(hostname)" == "$hostname"; then
    SUDO hostnamectl set-hostname "$hostname"
fi
figlet -f standard "${hostname/.*}" | SUDO install -m644 -groot -oroot /dev/stdin /etc/motd
SUDO chmod -x /etc/update-motd.d/10-help-text
SUDO chmod -x /etc/update-motd.d/50-motd-news
SUDO chmod -x /etc/update-motd.d/50-landscape-sysinfo

# ===========================================================================
if ! test -d /var/log/journal; then
    STEP "enabling persistent systemd log"
    SUDO mkdir -p /var/log/journal
    SUDO systemd-tmpfiles --create --prefix /var/log/journal
    SUDO systemctl restart systemd-journald
fi

# ===========================================================================
STEP "ulimits"
SUDO install -m644 -groot -oroot /dev/stdin /etc/security/limits.d/99-openfiles.conf <<EOF
#<domain>      <type>  <item>         <value>
*              soft    nofile         2048
*              hard    nofile         2048
andreyvit      soft    nofile         8192
andreyvit      hard    nofile         8192
EOF


# ===========================================================================
STEP "Plex"

SUDO install -d -m755 -g plex -o plex /srv/plex/shows
SUDO install -d -m755 -g plex -o plex /srv/plex/movies


# ===========================================================================
STEP "Caddy"

SUDO install -d -m755 -g$caddy_user -o$caddy_user /srv/caddy/bin

if $upgrading || ! test -e /srv/caddy/bin/caddy; then
    DO rm -f $interimdir/caddy
    DO curl -fSL -o $interimdir/caddy "https://caddyserver.com/api/download?os=linux&arch=amd64&p=github.com%2Fabiosoft%2Fcaddy-exec"
    SUDO install -m755 -g$caddy_user -o$caddy_user $interimdir/caddy /srv/caddy/bin/caddy
    SUDO /sbin/setcap cap_net_bind_service=+ep /srv/caddy/bin/caddy
fi

SUDO install -m644 -groot -oroot /dev/stdin /etc/Caddyfile <<EOF
{
    email andrey@tarantsov.com
}

import /srv/*/Caddyfile

rhodes.tarantsov.com {
    respond "Hello, world!"
#     root /srv/empty
#     expvar
#     tls andrey@tarantsov.com
}
EOF

SUDO install -m644 -groot -oroot /dev/stdin /etc/systemd/system/caddy.service <<EOF
[Unit]
Description=Caddy
After=network.target
StartLimitBurst=2
StartLimitIntervalSec=10

[Service]
User=$caddy_user
Restart=always
PIDFile=/var/run/caddy.pid
Type=simple
ExecStart=/srv/caddy/bin/caddy run --config /etc/Caddyfile
KillMode=process

[Install]
WantedBy=multi-user.target
EOF

# ===========================================================================
STEP "configuring firewall"
SUDO ufw allow http
SUDO ufw allow https
SUDO ufw allow ssh
# SUDO ufw allow 3389
SUDO ufw allow 32400
SUDO ufw --force enable

# ===========================================================================
STEP "daemons"
SUDO systemctl daemon-reload
SUDO systemctl enable caddy plexmediaserver
/srv/caddy/bin/caddy reload --config /etc/Caddyfile
