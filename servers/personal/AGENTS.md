# Skiros

Read [README.md](README.md) before changing the server or its deploys.

- Keep each Go app in its own executable and systemd service. Caddy serves the blog and proxies the apps.
- Build from source and deploy each app independently. Keep Debian setup in the rerunnable [setup.sh](setup.sh).
- This repo is public. Keep credentials, TLS keys, private configs, app data, and build outputs outside it.
- When moving servers, keep the old server serving until cutover. Get Andrey’s confirmation before changing DNS. Preserve each record’s TTL.
- Use `skiros` for the Debian hostname and the Tailscale machine name. Keep SSH on Tailscale. Disable node key expiry in Tailscale and verify a new tailnet SSH session before closing public SSH.
