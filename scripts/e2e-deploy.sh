#!/usr/bin/env bash
# Rehearse a host update from an earlier release to this candidate with real
# data, using the published Compose file and update script as an operator does.
set -euo pipefail

# Compose shell variables outrank .env; isolate the disposable installation.
unset S2D_PUBLIC_URL S2D_HOST_PORT S2D_AUTH_ATTEMPTS_PER_MINUTE S2D_TRUSTED_PROXIES S2D_SETUP_TOKEN COMPOSE_PROJECT_NAME

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TEMP_DIR="$(mktemp -d /tmp/s2d-deploy-e2e.XXXXXX)"
RUN_ID="${TEMP_DIR##*.}"
PROJECT="s2de2e${RUN_ID,,}"
REPOSITORY="localhost/$PROJECT"
INSTALL="$TEMP_DIR/install"
SETUP_HEADERS="$TEMP_DIR/setup-headers.txt"
AUTH_COOKIE=""
HOST_PORT=""

installed_compose() {
  (cd "$INSTALL" && docker compose "$@")
}

cleanup() {
  local result=$?
  trap - EXIT
  if [[ -f "$INSTALL/compose.yaml" ]]; then
    if [[ "$result" -ne 0 ]]; then
      installed_compose logs s2d 2>/dev/null | tail -80 >&2 || true
    fi
    installed_compose down -v >/dev/null 2>&1 || true
  fi
  docker image ls --format '{{.Repository}}:{{.Tag}}' "$REPOSITORY" | xargs -r docker image rm >/dev/null 2>&1 || true
  if [[ "$TEMP_DIR" == /tmp/s2d-deploy-e2e.* ]]; then rm -rf -- "$TEMP_DIR"; fi
  exit "$result"
}
trap cleanup EXIT

reserve_port() {
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}

api_post() {
  local path="$1" body="$2"
  curl --fail --silent --show-error \
    -H "Cookie: $AUTH_COOKIE" \
    -H "Origin: http://127.0.0.1:$HOST_PORT" \
    -H 'Content-Type: application/json' \
    --data "$body" "http://127.0.0.1:$HOST_PORT/api/v1$path"
}

api_get() {
  curl --fail --silent --show-error -H "Cookie: $AUTH_COOKIE" "http://127.0.0.1:$HOST_PORT/api/v1$1"
}

cd "$ROOT"
command -v docker >/dev/null
command -v jq >/dev/null
docker info >/dev/null
HOST_PORT="$(reserve_port)"
RELEASE_VERSION="$(python3 scripts/check-release-version.py server)"

mkdir -p "$TEMP_DIR/old-source"
if git rev-parse --verify "${S2D_DEPLOY_E2E_BASE_REF:-HEAD}^{commit}" >/dev/null 2>&1; then
  git archive "${S2D_DEPLOY_E2E_BASE_REF:-HEAD}" | tar -x -C "$TEMP_DIR/old-source"
elif [[ -z "${S2D_DEPLOY_E2E_BASE_REF:-}" ]]; then
  # A newly imported checkout may not have its first commit yet.
  tar --exclude=web/node_modules --exclude=web/dist --exclude=web/coverage --exclude=web/test-results \
    -cf - Dockerfile .dockerignore LICENSE go.mod go.sum cmd internal web scripts | tar -x -C "$TEMP_DIR/old-source"
else
  echo "Unknown deployment E2E base ref: $S2D_DEPLOY_E2E_BASE_REF" >&2
  exit 1
fi
BASE_VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$TEMP_DIR/old-source/web/package.json")"
# Without an earlier release, build the same source as a synthetic older one.
if [[ "$BASE_VERSION" == "$RELEASE_VERSION" ]]; then
  BASE_VERSION=0.0.0
fi
docker build --build-arg "S2D_BUILD_VERSION=$BASE_VERSION" -t "$REPOSITORY:$BASE_VERSION" "$TEMP_DIR/old-source"
if [[ -n "${S2D_DEPLOY_E2E_CANDIDATE_IMAGE:-}" ]]; then
  docker tag "$S2D_DEPLOY_E2E_CANDIDATE_IMAGE" "$REPOSITORY:$RELEASE_VERSION"
else
  docker build -t "$REPOSITORY:$RELEASE_VERSION" .
fi
CANDIDATE="$REPOSITORY:$RELEASE_VERSION"

go run scripts/testdata/migration_fixture.go v5 "$TEMP_DIR/v5.db"
mkdir -p "$TEMP_DIR/v5-migrated"
docker run --rm --network none --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=$TEMP_DIR/v5.db,dst=/snapshot.db,readonly" \
  --mount "type=bind,src=$TEMP_DIR/v5-migrated,dst=/data" \
  -e S2D_PUBLIC_URL=https://s2d-e2e.test -e S2D_DATABASE_PATH=/data/s2d.db \
  "$CANDIDATE" restore /snapshot.db
[[ "$(go run scripts/testdata/migration_fixture.go inspect "$TEMP_DIR/v5-migrated/s2d.db")" == 'schema=13 users=1 projects=1 issues=1' ]]
mkdir -p "$TEMP_DIR/v13-reopened"
docker run --rm --network none --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=$TEMP_DIR/v5-migrated/s2d.db,dst=/snapshot.db,readonly" \
  --mount "type=bind,src=$TEMP_DIR/v13-reopened,dst=/data" \
  -e S2D_PUBLIC_URL=https://s2d-e2e.test -e S2D_DATABASE_PATH=/data/s2d.db \
  "$CANDIDATE" restore /snapshot.db
[[ "$(go run scripts/testdata/migration_fixture.go inspect "$TEMP_DIR/v13-reopened/s2d.db")" == 'schema=13 users=1 projects=1 issues=1' ]]

go run scripts/testdata/migration_fixture.go future "$TEMP_DIR/future.db"
mkdir -p "$TEMP_DIR/future-rejected"
if docker run --rm --network none --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=$TEMP_DIR/future.db,dst=/snapshot.db,readonly" \
  --mount "type=bind,src=$TEMP_DIR/future-rejected,dst=/data" \
  -e S2D_PUBLIC_URL=https://s2d-e2e.test -e S2D_DATABASE_PATH=/data/s2d.db \
  "$CANDIDATE" restore /snapshot.db; then
  echo 'future-schema copy was unexpectedly accepted' >&2
  exit 1
fi
[[ ! -e "$TEMP_DIR/future-rejected/s2d.db" ]]

# Install the earlier release the way the published setup leaves a folder.
python3 scripts/package-server-release.py "$BASE_VERSION" "$REPOSITORY" "$TEMP_DIR/old-assets"
python3 scripts/package-server-release.py "$RELEASE_VERSION" "$REPOSITORY" "$TEMP_DIR/new-assets"
mkdir "$INSTALL"
cp "$TEMP_DIR/old-assets/compose.yaml" "$TEMP_DIR/old-assets/update-s2d.sh" "$INSTALL/"
chmod 755 "$INSTALL/update-s2d.sh"
printf 'S2D_PUBLIC_URL=https://s2d-e2e.test\nS2D_HOST_PORT=%s\nCOMPOSE_PROJECT_NAME=%s\n' "$HOST_PORT" "$PROJECT" > "$INSTALL/.env"
installed_compose up -d --wait --wait-timeout 180

SETUP_TOKEN="$(installed_compose logs --no-log-prefix s2d | jq -Rrn '[inputs | fromjson? | .setup_token // empty] | first // empty')"
[[ -n "$SETUP_TOKEN" ]] || { echo 'the earlier release did not log a setup token' >&2; exit 1; }
curl --fail --silent --show-error -D "$SETUP_HEADERS" -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data "$(jq -cn --arg token "$SETUP_TOKEN" '{displayName: "E2E Admin", email: "deploy-e2e@example.test", password: "correct horse battery staple", setupToken: $token}')" \
  "http://127.0.0.1:$HOST_PORT/api/v1/setup" >/dev/null
AUTH_COOKIE="$(sed -n -E 's/^[Ss]et-[Cc]ookie: ([^;]*).*/\1/p' "$SETUP_HEADERS" | head -n 1)"
[[ "$AUTH_COOKIE" == s2d_session=* ]]
ORG_ID="$(api_post /admin/organizations '{"name":"E2E organization"}' | jq -r '.organization.id')"
PROJECT_ID="$(api_post /projects "{\"name\":\"E2E project\",\"organizationId\":\"$ORG_ID\"}" | jq -r '.project.id')"
api_post "/projects/$PROJECT_ID/work-items" '{"title":"Retained through image updates","description":"A real persisted issue."}' >/dev/null
[[ -n "$PROJECT_ID" && "$PROJECT_ID" != null ]]
RETIRED_USER_ID="$(api_post /admin/users '{"displayName":"Retired author","email":"retired@example.test","password":"correct horse battery staple","role":"user"}' | jq -er '.user.id')"
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" -H "Origin: http://127.0.0.1:$HOST_PORT" "http://127.0.0.1:$HOST_PORT/api/v1/admin/organizations/$ORG_ID/members/$RETIRED_USER_ID" >/dev/null
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' --data '{"role":"editor"}' "http://127.0.0.1:$HOST_PORT/api/v1/projects/$PROJECT_ID/members/$RETIRED_USER_ID" >/dev/null
curl --fail --silent --show-error -c "$TEMP_DIR/retired-cookies" -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' --data '{"email":"retired@example.test","password":"correct horse battery staple"}' "http://127.0.0.1:$HOST_PORT/api/v1/auth/login" >/dev/null
RETAINED_ITEM_ID="$(curl --fail --silent --show-error -b "$TEMP_DIR/retired-cookies" -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' --data '{"title":"Retained author history"}' "http://127.0.0.1:$HOST_PORT/api/v1/projects/$PROJECT_ID/work-items" | jq -er '.item.id')"
curl --fail --silent --show-error -b "$TEMP_DIR/retired-cookies" -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' --data '{"body":"Retained through schema migration and account deletion"}' "http://127.0.0.1:$HOST_PORT/api/v1/projects/$PROJECT_ID/work-items/$RETAINED_ITEM_ID/comments" >/dev/null
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" \
  -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data '{"cloud":"public","enabled":true,"tenantId":"11111111-1111-4111-8111-111111111111","clientId":"22222222-2222-4222-8222-222222222222","clientSecret":"disposable-earlier-secret"}' \
  "http://127.0.0.1:$HOST_PORT/api/v1/admin/sso" | jq -e '.secretAvailable' >/dev/null

# Update with the host script, as the Updates page instructs. Run it through
# bash so the rehearsal also works where /tmp is mounted noexec; the hosting
# rehearsal checks that setup installs it as an executable.
(cd "$INSTALL" && bash ./update-s2d.sh --compose-file "$TEMP_DIR/new-assets/compose.yaml") | tee "$TEMP_DIR/update.log"
grep -F "S2D $RELEASE_VERSION is running." "$TEMP_DIR/update.log" >/dev/null
cmp "$TEMP_DIR/new-assets/compose.yaml" "$INSTALL/compose.yaml"
cmp "$TEMP_DIR/old-assets/compose.yaml" "$INSTALL/compose.yaml.previous"
installed_compose exec -T s2d sh -c "ls /data/s2d-before-$RELEASE_VERSION-*.db" >/dev/null
curl --fail --silent --show-error "http://127.0.0.1:$HOST_PORT/api/v1/health" | jq -e --arg version "$RELEASE_VERSION" '.version == $version' >/dev/null
api_get "/projects?limit=20" | jq -e --arg id "$PROJECT_ID" '.projects | any(.id == $id)' >/dev/null
api_get "/projects/$PROJECT_ID/work-items?limit=20" | jq -e '.items | any(.title == "Retained through image updates")' >/dev/null
api_get /admin/sso | jq -e '.secretAvailable and .configuration.enabled and .configuration.cloud == "public"' >/dev/null
# Schema 13 starts every retained issue at version 1, and a conditional
# partial update keeps the fields it omits.
api_get "/projects/$PROJECT_ID/work-items?limit=20" | jq -e '.items | length == 2 and all(.version == 1)' >/dev/null
RETAINED_ID="$(api_get "/projects/$PROJECT_ID/work-items?limit=20" | jq -er '.items[] | select(.title == "Retained through image updates") | .id')"
curl --fail --silent --show-error -X PATCH -H "Cookie: $AUTH_COOKIE" -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data '{"status":"done","ifVersion":1}' "http://127.0.0.1:$HOST_PORT/api/v1/projects/$PROJECT_ID/work-items/$RETAINED_ID" |
  jq -e '.item.version == 2 and .item.status == "done" and .item.description == "A real persisted issue."' >/dev/null

# The same release is a no-op, and an older one needs explicit confirmation.
(cd "$INSTALL" && bash ./update-s2d.sh --compose-file "$TEMP_DIR/new-assets/compose.yaml") | grep -F "S2D $RELEASE_VERSION is already running." >/dev/null
if (cd "$INSTALL" && bash ./update-s2d.sh --compose-file "$TEMP_DIR/old-assets/compose.yaml"); then
  echo 'update script installed an older release without confirmation' >&2
  exit 1
fi
cmp "$TEMP_DIR/new-assets/compose.yaml" "$INSTALL/compose.yaml"

# Delete an earlier-schema author after the update; issue history and other sessions survive.
curl --fail --silent --show-error -X DELETE -H "Cookie: $AUTH_COOKIE" -H "Origin: http://127.0.0.1:$HOST_PORT" "http://127.0.0.1:$HOST_PORT/api/v1/admin/users/$RETIRED_USER_ID" >/dev/null
[[ "$(curl --silent -o /dev/null -w '%{http_code}' -b "$TEMP_DIR/retired-cookies" "http://127.0.0.1:$HOST_PORT/api/v1/me")" == 401 ]]
api_get "/projects/$PROJECT_ID/work-items/$RETAINED_ITEM_ID/comments" | jq -e '.comments | length == 1 and .[0].author.displayName == "Deleted user" and .[0].body == "Retained through schema migration and account deletion"' >/dev/null
api_get "/projects/$PROJECT_ID/work-items/$RETAINED_ITEM_ID/activity" | jq -e '.activity | length == 1 and .[0].actor.displayName == "Deleted user"' >/dev/null

# Configure secrets and update settings on the new schema, then prove the
# persistent encryption key and settings survive another container replacement.
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" \
  -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data '{"cloud":"usgovernment","enabled":true,"tenantId":"11111111-1111-4111-8111-111111111111","clientId":"22222222-2222-4222-8222-222222222222","clientSecret":"disposable-deployment-fixture"}' \
  "http://127.0.0.1:$HOST_PORT/api/v1/admin/sso" | jq -e '.secretAvailable and .configuration.enabled' >/dev/null
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" \
  -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data '{"mode":"public","enabled":true,"clientId":"Iv1.fixture","clientSecret":"disposable-github-fixture"}' \
  "http://127.0.0.1:$HOST_PORT/api/v1/admin/github-sso" | jq -e '.secretAvailable and .configuration.enabled' >/dev/null
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" \
  -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data '{"repository":"https://ghes.example.com/team/s2d","automaticChecks":false}' \
  "http://127.0.0.1:$HOST_PORT/api/v1/admin/updates/settings" >/dev/null
curl --fail --silent --show-error -X PUT -H "Cookie: $AUTH_COOKIE" \
  -H "Origin: http://127.0.0.1:$HOST_PORT" -H 'Content-Type: application/json' \
  --data '{"token":"disposable-release-token"}' \
  "http://127.0.0.1:$HOST_PORT/api/v1/admin/updates/token" | jq -e '.tokenConfigured' >/dev/null

installed_compose up -d --force-recreate --wait --wait-timeout 180
api_get /admin/sso | jq -e '.secretAvailable and .secretConfigured and .configuration.enabled and .configuration.cloud == "usgovernment"' >/dev/null
api_get /admin/github-sso | jq -e '.secretAvailable and .secretConfigured and .configuration.enabled and .configuration.mode == "public"' >/dev/null
api_get /admin/updates | jq -e '.repository == "https://ghes.example.com/team/s2d" and (.automaticChecks | not) and .tokenConfigured' >/dev/null
api_get "/projects/$PROJECT_ID/work-items?limit=20" | jq -e '.items | any(.title == "Retained through image updates")' >/dev/null
[[ "$(api_post "/projects/$PROJECT_ID/work-items" '{"title":"First post-migration issue"}' | jq -r '.item.number')" == 3 ]]
curl --fail --silent --show-error -X DELETE -H "Cookie: $AUTH_COOKIE" -H "Origin: http://127.0.0.1:$HOST_PORT" "http://127.0.0.1:$HOST_PORT/api/v1/projects/$PROJECT_ID/work-items/by-number/3" >/dev/null
[[ "$(api_post "/projects/$PROJECT_ID/work-items" '{"title":"Number after deletion"}' | jq -r '.item.number')" == 4 ]]
echo "s2d deployment E2E passed: S2D $BASE_VERSION to $RELEASE_VERSION with update-s2d.sh, schema 13 with issue versions, future-schema refusal, backup and previous Compose file, same-version and downgrade guards, retained data and deleted-user history, deletion without number reuse, and secret, key, and update settings persistence"
