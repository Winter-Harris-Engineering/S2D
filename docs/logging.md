# Console logs

Use `docker compose logs -f s2d` to follow the server. It emits timestamped JSON with a severity, component, and message. Server request records include the route template, HTTP status, duration, and a generated `request_id`. Match that ID with the response’s `X-Request-ID` header, the browser console, or CLI diagnostics.

With automatic update checks on, the server logs each daily check with the release repository, the newest server release version, and whether an update is available, or a warning that explains why the check failed. The host update script prints its progress to the terminal that runs it.

Browser API timing and request IDs are visible with **Verbose** enabled in DevTools. API connectivity and response failures and React rendering errors appear at warning or error level. The browser writes to its local console.

Set `S2D_CLI_DEBUG=1` in the CLI process environment to include JSON command and HTTP diagnostics on stderr, including when using `--json`. Stdout contains the command result. In scripts that parse stderr, enable diagnostics only when capturing it as JSON Lines or text.

The server uses Info and higher levels by default. Set `S2D_LOG_LEVEL=debug` in the process environment to include routine probes, assets, and update status polling. Console diagnostics exclude credentials, session tokens, request and response bodies, URL query strings, and provider error messages.

The one exception is the first-administrator setup token. While no administrator exists, the server logs a `setup_token` at warning level each time it starts, unless `S2D_SETUP_TOKEN` supplies it. A plain-text line, `S2D setup token: TOKEN`, follows that record so the token is easy to copy; it is the only server log line that is not JSON. The token stops working once setup completes. The server also logs one warning, with the peer address, when it ignores `X-Forwarded-For` from a proxy that is not listed in `S2D_TRUSTED_PROXIES`.
