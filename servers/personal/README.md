# Skiros

Debian 13 on Prepaid-Host in Frankfurt. Admin over Tailscale with `ssh skiros`. The env SSH config also sends `ssh root@skiros.tarantsov.com` to Skiros’s Tailscale address. Caddy serves the blog and terminates HTTPS. Each app has its own user, binary, and systemd unit.

| Site | Source checkout under `~/Developer` | On the server |
| --- | --- | --- |
| `tarantsov.com`, `www.tarantsov.com` | `pub/tarantsov` | `/srv/tarantsov-www/current` points to a versioned static build |
| `assistant-budget.tarantsov.com` | `andreyvit/ynabexpenseform` | `ynabexpenseform.service`, loopback port 3320 |
| LibroAI | `andreyvit/buddyd`, LibroAI revision | `libroai.service`, loopback port 4001. Public `libroai.com` points elsewhere. |

Virtual Demir is retired and Buddy is skipped. Their old files are outside the deploy.

Each app has its executable in `/srv/APP/bin/APP` and writes data under `/srv/APP/data`. Use `journalctl -u APP` for logs. Caddy routes live in `/etc/caddy/Caddyfile`, password hashes in `/etc/caddy/auth/`, and Caddy-managed TLS under `/var/lib/caddy/.local/share/caddy/`.

## WhatsApp MCP

- `gowa.service` runs GOWA v10.12.0 on `127.0.0.1:3301`. It uses `/srv/gowa/bin/whatsapp`, stores data in `/srv/gowa/data`, and reads `/srv/gowa/gowa.env` outside Git.
- `gowa-mcp-proxy` listens on `127.0.0.1:3302` and rewrites the Host header for `/mcp` only.
- Tailscale Serve exposes the proxy over HTTPS on port `8445` to the tailnet only. Access requires Basic Auth and excludes `family-t3`. Keep client credentials in `~/.secrets/gowa-skiros.env` (mode `0600`).

## Build and deploy

Run [build.sh](build.sh) on the Mac with the source checkouts. Pass an app name to build just that app. The script builds fresh Linux binaries. It pins the LibroAI revision that ran on Rhodes and the matching dependency snapshots. YNAB uses its standalone `cmd/ynabexpenseform` and its private local build config.

```sh
out=$(mktemp -d)
./build.sh "$out" ynabexpenseform
host=root@skiros
ssh "$host" 'install -d -m700 /root/personal-setup /root/personal-seed/bin'
scp setup.sh Caddyfile "$host:/root/personal-setup/"
scp "$out/bin/ynabexpenseform" "$host:/root/personal-seed/bin/"
ssh "$host" 'bash /root/personal-setup/setup.sh'
```

For the blog, use `./build.sh "$out" blog` and rsync `"$out/blog/"` to `/root/personal-seed/blog/`. Setup publishes it through an atomic symlink switch. The old app and blog deploy commands may still target Rhodes. Use the commands above for this server.

## New server

Place the script and Caddyfile together in `/root/personal-setup/`. Stage fresh builds and private inputs under `/root/personal-seed/`, mode 0700:

- `bin/APP` and `blog/` come from `build.sh`.
- `private/auth/ynabexpenseform` contains the existing Caddy Basic Auth user and hash.
- `private/libroai.keyring` decrypts LibroAI's embedded configuration.
- `data/APP/` holds each initial data snapshot. Setup imports it once. For a final cutover, stop the old writers and copy their final state while the receiving apps are stopped.
- Optional `tls/` holds the Caddy certificate store from the old host. Transfer it over SSH.

Run `bash /root/personal-setup/setup.sh` as root. It installs the packages, locale, firewall, Caddy, and service units. Rerunning it preserves private settings and live app data.

Enroll the server in Tailscale as `skiros`. In the admin console, select the machine and disable key expiry. Verify that a separate machine can SSH to its tailnet address with a key. Then create `/etc/personal-ssh-tailnet-only` and remove the public UFW rule with `ufw delete allow 22/tcp`. Keep the provider console available for recovery.

Skiros is an optional Tailscale exit node. If this is a fresh device, rerun `setup.sh` after enrollment to advertise the route, then approve **Use as exit node** under the device’s **Routing Settings**.

## DNS cutover

Since November 28, 2026, NearlyFreeSpeech serves these A records on Skiros:

| Name | Address | TTL |
| --- | --- | --- |
| `tarantsov.com` | `204.11.1.205` | 600 seconds |
| `www.tarantsov.com` | `204.11.1.205` | 600 seconds |
| `assistant-budget.tarantsov.com` | `204.11.1.205` | Zone default, 3600 seconds |

Check the blog and app routes with `curl --resolve NAME:443:NEW_IP https://NAME/`. Check the local backends separately for sites protected by Caddy authentication. New domains without a cached certificate get one after DNS points here.

After Andrey confirms, update the Rhodes address records in NearlyFreeSpeech and preserve their TTLs. Move only names that belong on this server. Keep the old server available through the existing TTL. For stateful apps, use one writer during propagation. Verify DNS and real HTTPS from outside after switching.
