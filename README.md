# S2D

S2D (Simple Software Development) is an easy-to-use project management web app and CLI. Plan issues and milestones, and let developers and agents work from the browser, CLI, or REST API.

> [!NOTE]
> This Project is in active development and may include breaking changes. We will try to provide explicit guidance about any identified breaking changes.

## Run S2D

Run the setup commands for your platform.

**Linux**

```bash
curl -fsSL https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/setup-s2d.sh -o setup-s2d.sh &&
  bash setup-s2d.sh
```

**Windows PowerShell**

```powershell
Invoke-WebRequest -UseBasicParsing https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/setup-s2d.ps1 -OutFile setup-s2d.ps1 -ErrorAction Stop
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\setup-s2d.ps1
```

Enter your server hostname, such as `s2d.example.com`. The setup downloads the latest release's `compose.yaml` and saves `S2D_PUBLIC_URL` to `.env`. When it reports ready, run `docker compose up -d`.

Set up your HTTPS reverse proxy to forward to `127.0.0.1:8080`, then open your HTTPS origin to create the first administrator. Setup asks for a one-time token: run `docker compose logs s2d` and copy the `setup_token` value. See the [NGINX example and hosting guide](docs/hosting.md), including the trusted proxy setting for per-client sign-in limits.

To update, run `./update-s2d.sh` in the same folder. **Administration → Updates** shows when a new server release is available.

## CLI

The installers download the newest CLI release from [GitHub Releases](https://github.com/Winter-Harris-Engineering/S2D/releases).

**Linux**

```bash
curl -fsSL https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/install.sh -o install.sh &&
  sh ./install.sh
```

**Windows PowerShell**

```powershell
Invoke-WebRequest -UseBasicParsing https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/install.ps1 -OutFile install.ps1 -ErrorAction Stop
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install.ps1
```

If the installer updates `PATH`, open a new terminal or refresh your current one to use the S2D CLI.

```sh
s2d server s2d.example.com
s2d login
s2d whoami
```

Run `s2d update` to install a newer CLI release. See the [CLI Usage Guide](docs/cli-usage.md) and [release verification instructions](docs/cli-distribution.md#verify-releases).

## Development

Build and run the source checkout locally with Docker Compose. Replace `s2d.example.com` with your HTTPS hostname.

```sh
git clone https://github.com/Winter-Harris-Engineering/S2D.git
cd S2D
printf 'S2D_PUBLIC_URL=https://s2d.example.com\n' > .env
docker compose up -d --build
```

See the [development workflow](docs/development-workflow.md) for the local build and test commands.

For any personal client development, see the [REST API Documentation](docs/api.md)

## Project

- [Documentation](docs/README.md)
- [Contribution policy](CONTRIBUTING.md)
- [Safe operation](SAFETY.md) and [private vulnerability reporting](SECURITY.md)
- [MIT License](LICENSE)
