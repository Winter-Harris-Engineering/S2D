# Hosting

## Start the application

Run the [release setup command](../README.md#run-s2d) in a new, empty folder on a Docker host. It runs the setup script without saving it and asks for the server hostname. To pass the hostname instead, for example from automation, run `curl -fsSL https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/setup-s2d.sh | bash -s -- s2d.example.com` on Linux or `& ([scriptblock]::Create((irm https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/setup-s2d.ps1))) s2d.example.com` in Windows PowerShell. Setup downloads the latest release's Compose file, which pins the matching app image, and its update script. It saves the installation's HTTPS origin as `S2D_PUBLIC_URL` in `.env`; S2D also builds the issue and comment links in API responses and CLI output from it. Use Compose in that folder. The backend binds to host loopback on port 8080 by default. If you set `S2D_HOST_PORT`, use the same port in your reverse proxy.

For NGINX on the same host, adapt the hostname and certificate paths.

```nginx
server {
    listen 443 ssl;
    server_name s2d.example.com;

    ssl_certificate /etc/letsencrypt/live/s2d.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/s2d.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

Open the HTTPS origin and create the first administrator. Setup asks for a one-time setup token. Run `docker compose logs s2d` in the installation folder and copy the token from the `S2D setup token:` line. The server prints a new token each time it starts until an administrator exists, and the token stops working once setup is complete. Anyone who can read the server logs can complete setup, so restrict log access to host operators. A firewall, VPN, or proxy allowlist during setup adds a further safeguard. Check `/api/v1/health` for the running version and `/api/v1/ready` for database readiness.

### Rate limits behind a reverse proxy

S2D limits each client to `S2D_AUTH_ATTEMPTS_PER_MINUTE` sign-in and setup attempts (default 20). Behind a reverse proxy, every connection comes from the proxy, so all clients share one limit until you tell S2D which proxies to trust. Set `S2D_TRUSTED_PROXIES` in `.env` to the proxy's addresses or CIDR ranges, separated by commas, then run `docker compose up -d s2d`. S2D then reads the client address from `X-Forwarded-For`, which the NGINX example sets.

With NGINX on the Docker host, the app sees connections from the Compose network's gateway, which Docker assigns from its private address pools. `S2D_TRUSTED_PROXIES=172.16.0.0/12,192.168.0.0/16` covers Docker's default pools. The release Compose file publishes the app only on host loopback, so connections from those ranges come from the host or the S2D containers. If you have configured custom Docker address pools, use those ranges instead. When a proxy sends `X-Forwarded-For` from an address that is not trusted, the server logs a warning with that address once.

Trust only proxies that you control and that set `X-Forwarded-For` themselves. A trusted address can name any client.

## Updates

**Administration → Updates** shows when a newer server release is available. With **Check for updates automatically** on, the server checks its release repository once a day; turn it off to stop that request. Apart from sign-in providers you configure, it is the only request the server makes to another service. Select **Check for updates** to check now.

To update, run the update script in the installation folder on the Docker host:

```bash
./update-s2d.sh
```

On Windows, run `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\update-s2d.ps1`. The script asks the running server for the newest server release, which ignores CLI releases, and backs up the database to `/data/s2d-before-VERSION-TIME.db` in the `s2d-data` volume. It saves your current Compose file as `compose.yaml.previous`, applies the release's Compose file, and waits until S2D is healthy. It keeps your `.env`. Add `--version X.Y.Z` (`-Version X.Y.Z` on Windows) to install a specific release; installing an older release requires it. Without access to the release repository, download the release's `compose.yaml` and run `./update-s2d.sh --compose-file PATH`.

No S2D container has access to the Docker daemon. An update runs with the Docker permissions of the person who runs the script.

### Release repository

The default release repository is `https://github.com/Winter-Harris-Engineering/S2D`. To follow a fork, enter its address under **Release repository**. It can be on GitHub.com, GHE.com, or GitHub Enterprise Server, such as `https://ghes.example.com/team/s2d`. For a private repository, save an **Access token** that can read the repository's releases, such as a fine-grained token with read-only Contents permission. The server stores the token encrypted with the key beside its database. It sends the token only to that repository's host and removes it when you choose a repository on another host.

A fork's server releases must be tagged `vX.Y.Z` and publish `compose.yaml` and the update scripts, as this repository's release workflow does. Run in a fork on GitHub.com, that workflow publishes the fork's images to its own GHCR package, `ghcr.io/OWNER/REPOSITORY` in lowercase, and the fork's `compose.yaml` pins them. If the fork's images are private, run `docker login` for their registry on the host before updating. For GitHub Enterprise Server with a private certificate authority, make the CA certificate available in the container, for example by mounting it and setting `SSL_CERT_FILE`.

### Recover from a failed update

If S2D does not become ready after an update, return to the earlier release:

```bash
docker compose stop s2d
mv compose.yaml.previous compose.yaml
docker compose up -d
```

If the earlier release then reports that the database schema is newer than it supports, the update had already upgraded the database. Stop S2D again, restore the backup that the update script printed, and start it:

```bash
docker compose stop s2d
docker compose run --rm --no-deps --entrypoint sh s2d -c 'mkdir -p /data/failed-update && for file in s2d.db s2d.db-wal s2d.db-shm; do [ ! -e "/data/$file" ] || mv "/data/$file" /data/failed-update/; done && s2d-server restore /data/s2d-before-VERSION-TIME.db'
docker compose up -d
```

This keeps the failed database in `/data/failed-update` and leaves the encryption key `/data/s2d.db.sso-key` in place.

## Backups

Run `docker compose exec s2d s2d-server backup /data/s2d-snapshot.db` to create an online SQLite snapshot. Choose a new destination for each backup. Copy the snapshot and, if present, `/data/s2d.db.sso-key` to protected storage outside the Docker host. To rehearse recovery, run `s2d-server restore SNAPSHOT` with `S2D_DATABASE_PATH` set to a new destination in an isolated installation. Place the matching key beside the restored database before starting the server if it uses SSO or a release repository access token.
