#!/usr/bin/env bash
set -euo pipefail

if [[ -e compose.yaml || -L compose.yaml || -e .env || -L .env || -e update-s2d.sh || -L update-s2d.sh ]]; then
  echo 'Use a fresh installation folder. compose.yaml, .env, or update-s2d.sh already exists.' >&2
  exit 1
fi

printf '%s' 'S2D server hostname (for example s2d.example.com): '
IFS= read -r server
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
