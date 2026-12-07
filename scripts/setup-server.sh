#!/usr/bin/env bash
# Set up an S2D installation in the current folder. Run it piped from the
# release, as the README shows, or as a saved file. Pass the hostname as an
# argument to skip the prompt: ... | bash -s -- s2d.example.com
set -euo pipefail

# A piped script arrives on standard input, so the prompt reads the terminal.
SCRIPT_PIPED=false
[[ ${#BASH_SOURCE[@]} -gt 0 ]] || SCRIPT_PIPED=true

# Everything runs from main, so a download that stops early runs nothing.
main() {
  if [[ $# -gt 1 ]]; then
    echo 'Usage: setup-s2d.sh [HOSTNAME]' >&2
    exit 2
  fi
  if [[ -e compose.yaml || -L compose.yaml || -e .env || -L .env || -e update-s2d.sh || -L update-s2d.sh ]]; then
    echo 'Use a fresh installation folder. compose.yaml, .env, or update-s2d.sh already exists.' >&2
    exit 1
  fi

  if [[ $# -eq 1 ]]; then
    server="$1"
  else
    if [[ "$SCRIPT_PIPED" == true ]] && ! : 2>/dev/null </dev/tty; then
      echo 'No terminal is available to ask for the hostname. Pass it instead: ... | bash -s -- s2d.example.com' >&2
      exit 1
    fi
    printf '%s' 'S2D server hostname (for example s2d.example.com): '
    if [[ "$SCRIPT_PIPED" == true ]]; then
      IFS= read -r server </dev/tty || true
    else
      IFS= read -r server
    fi
  fi
  server="${server%/}"
  server="${server#https://}"
  label='[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?'
  if [[ ! "$server" =~ ^($label\.)*$label(:[0-9]{1,5})?$ ]]; then
    echo 'Enter a hostname or HTTPS origin, such as https://s2d.example.com.' >&2
    exit 1
  fi
  if [[ "$server" == *:* ]]; then
    port="${server##*:}"
    if (( 10#$port < 1 || 10#$port > 65535 )); then
      echo 'Enter an HTTPS port between 1 and 65535.' >&2
      exit 1
    fi
  fi

  export S2D_PUBLIC_URL="https://$server"
  scratch="$(mktemp -d .s2d-setup.XXXXXX)"
  trap 'rm -f -- "$scratch/compose.yaml" "$scratch/.env" "$scratch/update-s2d.sh"; rmdir -- "$scratch"' EXIT
  url="${S2D_COMPOSE_URL:-https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/compose.yaml}"
  curl --fail --silent --show-error --location --output "$scratch/compose.yaml" "$url"
  # The update script is published beside the Compose file in the same release.
  curl --fail --silent --show-error --location --output "$scratch/update-s2d.sh" "${url%/*}/update-s2d.sh"
  if [[ ! -s "$scratch/compose.yaml" || ! -s "$scratch/update-s2d.sh" ]]; then
    echo 'A downloaded release file is empty.' >&2
    exit 1
  fi
  chmod 755 "$scratch/update-s2d.sh"
  printf 'S2D_PUBLIC_URL=%s\n' "$S2D_PUBLIC_URL" > "$scratch/.env"

  # Hard links publish the completed files without replacing existing ones.
  ln -T -- "$scratch/compose.yaml" compose.yaml
  if ! ln -T -- "$scratch/.env" .env; then
    rm -f -- compose.yaml
    exit 1
  fi
  if ! ln -T -- "$scratch/update-s2d.sh" update-s2d.sh; then
    rm -f -- compose.yaml .env
    exit 1
  fi
  echo 'Ready. Run docker compose up -d.'
}

main "$@"
