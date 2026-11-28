#!/usr/bin/env bash
set -euo pipefail
umask 022

[[ $EUID == 0 ]] || { echo "Run as root" >&2; exit 1; }
cd "$(dirname "$0")"
seed=${1:-/root/personal-seed}
export DEBIAN_FRONTEND=noninteractive LC_ALL=C

if ! command -v tailscale >/dev/null; then
    apt-get update -qq
    apt-get install -qy ca-certificates curl
    curl -fsSL https://pkgs.tailscale.com/stable/debian/trixie.noarmor.gpg \
        -o /usr/share/keyrings/tailscale-archive-keyring.gpg
    curl -fsSL https://pkgs.tailscale.com/stable/debian/trixie.tailscale-keyring.list \
        -o /etc/apt/sources.list.d/tailscale.list
fi
apt-get update -qq
apt-get install -qy caddy locales rsync tailscale ufw unattended-upgrades
if ! locale -a | grep -Fxq en_US.utf8; then
    sed -i 's/^# *en_US.UTF-8 UTF-8$/en_US.UTF-8 UTF-8/' /etc/locale.gen
    locale-gen
fi
update-locale LANG=en_US.UTF-8

# Keep the host name across reboots and use it for the Tailscale device.
if [[ -d /etc/cloud/cloud.cfg.d ]]; then
    printf 'preserve_hostname: true\n' > /etc/cloud/cloud.cfg.d/99-skiros-hostname.cfg
fi
if [[ $(hostnamectl --static) != skiros ]]; then
    hostnamectl set-hostname skiros
fi
if ! grep -Eq '^[[:space:]]*127\.0\.1\.1[[:space:]].*\bskiros\b' /etc/hosts; then
    printf '127.0.1.1 skiros\n' >> /etc/hosts
fi
cat > /etc/sysctl.d/99-tailscale-forwarding.conf <<'EOF'
net.ipv4.ip_forward = 1
net.ipv6.conf.all.forwarding = 1
EOF
sysctl -p /etc/sysctl.d/99-tailscale-forwarding.conf
if tailscale ip -4 >/dev/null 2>&1; then
    tailscale set --hostname=skiros --advertise-exit-node
fi

# Install private files once. Subsequent repairs and deploys preserve them.
install -d -m750 -o root -g caddy /etc/caddy/auth
target=/etc/caddy/auth/ynabexpenseform
if [[ ! -e $target && -s $seed/private/auth/ynabexpenseform ]]; then
    install -m640 -o root -g caddy "$seed/private/auth/ynabexpenseform" "$target"
fi
[[ -s $target ]] || { echo "Missing auth file for ynabexpenseform" >&2; exit 1; }

restart=()
for app in libroai ynabexpenseform; do
    if ! id "$app" >/dev/null 2>&1; then
        useradd --system --user-group --home-dir "/srv/$app" --shell /usr/sbin/nologin "$app"
    fi
    install -d -m755 "/srv/$app/bin"
    install -d -m700 -o "$app" -g "$app" "/srv/$app/data"
    if [[ -d $seed/data/$app && ! -e /srv/$app/.data-seeded ]]; then
        systemctl is-active --quiet "$app" && { echo "$app must be stopped to seed data" >&2; exit 1; }
        rsync -a --ignore-existing --chown="$app:$app" "$seed/data/$app/" "/srv/$app/data/"
        chmod 700 "/srv/$app/data"
        touch "/srv/$app/.data-seeded"
    fi
    if [[ -s $seed/bin/$app ]] && ! cmp -s "$seed/bin/$app" "/srv/$app/bin/$app"; then
        install -m755 "$seed/bin/$app" "/srv/$app/bin/$app.new"
        mv -f "/srv/$app/bin/$app.new" "/srv/$app/bin/$app"
        restart+=("$app")
    fi
done
if [[ ! -e /srv/libroai/.keyring && -s $seed/private/libroai.keyring ]]; then
    install -m600 -o libroai -g libroai "$seed/private/libroai.keyring" /srv/libroai/.keyring
fi
if [[ ! -e /srv/libroai/libroai.json ]]; then
    printf '{}\n' > /srv/libroai/libroai.json
fi
install -d /srv/tarantsov-www/versions
if [[ -d $seed/blog ]]; then
    # Build the content hash relative to the site so the staging path is irrelevant.
    release=$(cd "$seed/blog" && find . -type f -print0 | sort -z | xargs -0r sha256sum | sha256sum | cut -c1-16)
    if [[ ! -d /srv/tarantsov-www/versions/$release ]]; then
        mkdir -p "/srv/tarantsov-www/versions/$release.new"
        rsync -a --delete --chmod=D755,F644 "$seed/blog/" "/srv/tarantsov-www/versions/$release.new/"
        mv -T "/srv/tarantsov-www/versions/$release.new" "/srv/tarantsov-www/versions/$release"
    fi
    ln -sfn "versions/$release" /srv/tarantsov-www/upcoming
    mv -Tf /srv/tarantsov-www/upcoming /srv/tarantsov-www/current
fi
test -f /srv/tarantsov-www/current/index.html

for app in libroai ynabexpenseform; do
    args=
    case $app in
        libroai) args='-e prod' ;;
        ynabexpenseform) args='-listen 127.0.0.1:3320' ;;
    esac
    cat > "/etc/systemd/system/$app.service" <<EOF
[Unit]
Description=$app
After=network-online.target

[Service]
User=$app
WorkingDirectory=/srv/$app
ExecStart=/srv/$app/bin/$app $args
Restart=on-failure
RestartSec=2s
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
EOF
done

if [[ -d $seed/tls ]]; then
    install -d -m700 -o caddy -g caddy /var/lib/caddy/.local/share/caddy
    rsync -a --ignore-existing --chown=caddy:caddy "$seed/tls/" /var/lib/caddy/.local/share/caddy/
fi

# Require a root public key before turning off password authentication.
test -s /root/.ssh/authorized_keys
cat > /etc/ssh/sshd_config.d/00-personal.conf <<'EOF'
PermitRootLogin prohibit-password
PasswordAuthentication no
KbdInteractiveAuthentication no
EOF
sshd -t
systemctl reload ssh

# Tailscale authentication and the switch to tailnet-only SSH are separate steps.
ufw default deny incoming
ufw default allow outgoing
ufw allow 80/tcp
ufw allow 443/tcp
ufw allow 443/udp
ufw allow in on tailscale0 to any port 22 proto tcp
if [[ ! -e /etc/personal-ssh-tailnet-only ]]; then
    ufw allow 22/tcp
fi
ufw --force enable

caddy validate --config "$PWD/Caddyfile" --adapter caddyfile
install -m644 Caddyfile /etc/caddy/Caddyfile
systemctl daemon-reload
systemctl enable --now tailscaled caddy unattended-upgrades
systemctl reload caddy

for app in ynabexpenseform libroai; do
    case $app in
        libroai) private=/srv/libroai/.keyring ;;
        ynabexpenseform) private=/etc/caddy/auth/$app ;;
    esac
    if [[ -x /srv/$app/bin/$app && -s $private ]]; then
        systemctl enable --now "$app"
        if [[ " ${restart[*]} " == *" $app "* ]]; then
            systemctl restart "$app"
        fi
    else
        echo "$app staged but inactive: executable or private config missing" >&2
    fi
done
