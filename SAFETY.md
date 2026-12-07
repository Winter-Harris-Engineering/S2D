# Safety

S2D is a single-node, self-hosted application. Administrators can manage all organizations and projects. Organizations scope ordinary users' access within the installation. Run separate installations when groups require separate administrative trust boundaries.

## First setup and access

- Creating the first/breakglass administrator requires a one-time setup token that the server writes to its log while no administrator exists. Anyone who can read the server or container logs can complete setup, so limit log access to host operators. Restricting the public endpoint until setup is complete adds a further safeguard.
- Use HTTPS and secure cookies. Keep the app's backend port private behind a trusted reverse proxy. Set `S2D_TRUSTED_PROXIES` to that proxy so S2D can rate-limit authentication per client. Trust only proxies you control, because a trusted address can name any client in `X-Forwarded-For`. See [hosting](docs/hosting.md#rate-limits-behind-a-reverse-proxy).
- Keep a protected local administrator account for recovery. Use ordinary, project-scoped accounts for daily work and CLI automation.
- SSO verifies identity. S2D manages access locally. Use provider-side assignment where available and disable access at the provider as well as in S2D when offboarding. An identity still allowed by the provider may enroll again after its local account is deleted.

## Updates

No S2D container has access to the Docker daemon. Host operators apply updates with `update-s2d.sh`, which runs with their own Docker permissions. S2D administrators choose the release repository that the server checks and that the update script installs from. Treat them, that repository's publishers, and its image registry as part of the host's trust boundary, and review a fork's release before you apply it. See [hosting](docs/hosting.md#updates).

The server stores a release repository access token encrypted with the key beside its database and sends it only to that repository's host. Use a read-only token. The CLI checks release asset hashes, which depends on the publisher and distribution channel.

## Recovery and data

Keep backups of the SQLite database and its encryption key, which protects sign-in secrets and the release repository access token. This data can contain credentials, identities, and project information. Test restoring into an isolated installation before relying on a backup. Issue and user deletion are permanent in the application.

Report vulnerabilities [privately](SECURITY.md). The [MIT License](LICENSE) describes the warranty terms.
