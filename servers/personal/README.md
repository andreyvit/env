# Personal server

One Go process serves the tarantsov.com blog from disk and the YNAB expense form,
with hostname routing and automatic HTTPS. No Caddy, Node, or separate expense
process is needed. The executable is built with CGO disabled.

## Build and run

Run these commands in `servers/personal`:

```
make site       # build public/ in the blog checkout (for local serving)
make test
make build      # bin/personal-linux-amd64; GOARCH=arm64 also supported
make run        # development: 127.0.0.1:8080
```

StaticSites maps hostnames to filesystem paths. Production serves tarantsov.com
from `/srv/tarantsov-www/current`, matching the blog's existing Makefile and
`_deploy/deploy.sh` deployment layout. That script switches the `current` symlink
to a new version; the server sees the new files without a rebuild or restart.
Local environments use `../../../Developer/pub/tarantsov/public`.

`www.tarantsov.com` redirects permanently (308) to `https://tarantsov.com`,
preserving the path and query. Both hostnames are included in the ACME allowlist.

The blog is not a Go dependency and its output is not copied here. Build and
deploy it separately. The expense-form library still uses the local go.mod
replacement at `../../../Developer/andreyvit/ynabexpenseform` at build time.

Local requests must carry the intended hostname, for example:

```
curl -H 'Host: tarantsov.com' http://127.0.0.1:8080/
```

The expense hostname is recorded in config.json. It requires HTTP Basic auth
using the existing assistant username and password. Development HTTP is bound
to loopback. The expense application is linked directly through its http.Handler.

## Configuration and secrets

Embedded config.json accepts comments and trailing commas. Configuration applies
`all`, the environment group, the environment, then the optional override file.
The default environment is development; choose another with `-env production`,
`-env staging`, or `-env testing`. Unknown environments fail at startup.
All configuration other than environment selection lives in JSON.

The YNAB token and Basic-auth bcrypt hash are Secretbox encrypted. `.keyring`
contains a generated `default` key in `name=hex` format, is ignored by Git, and
has mode 0600. Preserve this file: it is required to decrypt the embedded values.
It is not embedded in the binary. Encrypt another value using:

```
./bin/personal-linux-amd64 -encrypt-secret default < secret.txt
```

Run the binary matching your local OS, or `go run . -encrypt-secret default`.
The command strips surrounding whitespace. The output is `keyname:base64`,
containing a random 24-byte nonce followed by authenticated ciphertext.

Production expects `/srv/personal/keyring`, writable `/srv/personal/acme`, and
`/srv/personal/production.json` (required, may contain `{}`). Staging has a separate
cache and required `staging.json`, and uses Let's Encrypt's staging CA.
Paths can be changed by JSON overrides. The binary also needs the configured static site directories at runtime, along
with the keyring and ACME cache. No source checkout is needed on the server.

HTTPS uses a hostname allowlist and a persistent ACME cache. Port 80 answers
ACME challenges and redirects allowed hosts to HTTPS; port 443 serves the apps.
DNS must point at the new machine and both ports must be reachable before real
certificates can be issued. Certificates have not been issued during local tests.

To add another static site, map its hostname to its directory in StaticSites.
Use Redirects for aliases pointing to a canonical site hostname. Directory
listings and dotfiles are not served.

## Migration status

`serverconf.sh` is the imported historical Rhodes setup script, retained as a
reference; it still configures Caddy and Plex. It is not used by the new Makefile.
Do not run it to provision the replacement. This implementation has not changed
Rhodes, DNS, or any deployed services. A new minimal provisioning/service setup
can replace that legacy script once the new machine is selected.

The blog’s existing deployment script still writes Caddy configuration and reloads
Caddy on Rhodes; its deployment commands have not been changed or run. Those
Caddy steps must be removed when switching deployment to the replacement server.
