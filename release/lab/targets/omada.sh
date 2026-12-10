# TP-Link Omada Network Application (TP-Link's own Debian package; TP-Link publishes no checksum, so the first download is
# pinned) installed on the lab host, a Debian 12 VM: no container image. Its dependencies: Debian's OpenJDK 17 and jsvc, and
# MongoDB 8.0 from MongoDB's own signed repository (the package accepts 3.0 to 8.0).
# The controller's first-run setup is done over its own API with a per-run admin, who then creates an Open API client with a
# viewer role (client credentials), the way a connector reads Omada.
# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh: it sets aqui and reads RAM_MB, DISK_MB, up and smoke
RAM_MB=0          # no VM of its own: the lab host with 3 GB (Java and MongoDB)
DISK_MB=3000      # the lab host's overlay with MongoDB, OpenJDK and the controller
LAB_HOST=debian12-amd64
LAB_HOST_PORT=8043

instalar() { # the vendor package and its pinned dependencies on the lab host
  local deb
  deb=$("$aqui/fetch.sh" omada) || return 1
  LAB_HOST=$LAB_HOST LAB_HOST_PORT=$LAB_HOST_PORT labhost_up 3072 gnupg ca-certificates openjdk-17-jre-headless jsvc || return 1
  apt_repo mongodb https://pgp.mongodb.com/server-8.0.asc 4B0752C1BCA238C0B4EE14DC41DE058A4E7DCA05 \
    'https://repo.mongodb.org/apt/debian bookworm/mongodb-org/8.0 main' || return 1
  scp -q -i "$R/key" -P "$P_SSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$deb" root@127.0.0.1:/root/omada.deb || return 1
  H "env $proxy_env DEBIAN_FRONTEND=noninteractive sh -c 'apt-get update -q && apt-get install -y -q mongodb-org-server /root/omada.deb'" \
    >"$R/install.log" 2>&1 || { falla "installing the controller (see $R/install.log)"; return 1; }
}

om() { # om <method> <path> [json]: the controller's own API as the per-run admin (session cookie and CSRF token)
  curl -sk --max-time 60 -b "$R/om.jar" -c "$R/om.jar" -X "$1" -H 'Content-Type: application/json' \
    ${OM_TOKEN:+-H "Csrf-Token: $OM_TOKEN"} "https://127.0.0.1:$P_API$2" ${3:+-d "$3"}
}
token() { # token <client secret>: an Open API access token (client credentials)
  curl -sk --max-time 30 -X POST -H 'Content-Type: application/json' "https://127.0.0.1:$P_API/openapi/authorize/token?grant_type=client_credentials" \
    -d "{\"omadacId\":\"$OMADA_ID\",\"client_id\":\"$OMADA_CLIENT_ID\",\"client_secret\":\"$1\"}"
}
openapi() { curl -sk --max-time 30 -H "Authorization: AccessToken=$1" -X "$2" -H 'Content-Type: application/json' "https://127.0.0.1:$P_API/openapi/v1/$OMADA_ID$3" ${4:+-d "$4"}; }

up() {
  local p="Lab-$LAB_ADMIN_PASS" info
  instalar || return 1
  esperar 600 bash -c "curl -sk --max-time 5 https://127.0.0.1:$P_API/api/info | jq -e '.result.configured == false'" || { falla "the controller did not come up"; return 1; }
  OMADA_ID=$(curl -sk --max-time 10 "https://127.0.0.1:$P_API/api/info" | jq -r .result.omadacId)
  # first run, as its own setup wizard does it: the admin account first, then the local setup (UTC, no devices)
  om POST /api/v2/anon/local/register "{\"username\":\"lab-admin\",\"password\":\"$p\",\"email\":\"lab-admin@example.invalid\"}" | jq -e '.errorCode == 0' >/dev/null &&
  om POST /api/v2/anon/cmd/wizardConfigForLocal '{"orgName":"lab-omada","region":"United States","timeZone":"UTC","language":0,"expImprove":false,"networkConfig":{"enable":true,"name":"network","devices":[]}}' |
    jq -e '.errorCode == 0' >/dev/null || { falla "the first-run setup"; return 1; }
  OM_TOKEN=$(om POST "/$OMADA_ID/api/v2/login" "{\"username\":\"lab-admin\",\"password\":\"$p\"}" | jq -er .result.token) || { falla "the admin cannot log in"; return 1; }
  # an Open API client in client-credentials mode (1) with the built-in Viewer role, on all sites
  om POST "/$OMADA_ID/api/v2/open-api/applications" '{"name":"lab-reader","mode":1,"permission":{"roleId":"viewer_id","sitePrivilege":0}}' | jq -e '.errorCode == 0' >/dev/null ||
    { falla "creating the Open API client"; return 1; }
  info=$(om GET "/$OMADA_ID/api/v2/open-api/applications" | jq -r '.result[] | select(.name == "lab-reader") | "\(.clientId) \(.clientSecret)"')
  [ -n "$info" ] || { falla "the Open API client has no credentials"; return 1; }
  printf 'OMADA_ID=%s\nOMADA_CLIENT_ID=%s\nOMADA_CLIENT_SECRET=%s\n' "$OMADA_ID" "${info% *}" "${info#* }" >>"$R/run.env"
  # shellcheck disable=SC1091
  . "$R/run.env"
  pasa "up: the controller answers on 127.0.0.1:$P_API"
}

smoke() {
  local at sitio
  at=$(token "$OMADA_CLIENT_SECRET" | jq -er .result.accessToken) && pasa "the Open API client (Viewer role) gets a token" || falla "token" || return 1
  sitio=$(openapi "$at" GET '/sites?page=1&pageSize=10' | jq -er '.result.data[] | select(.name == "lab-omada") | .siteId') &&
    pasa "sites: the lab site is listed" || falla "sites" || return 1
  openapi "$at" GET "/sites/$sitio/clients?page=1&pageSize=10" | jq -e '.errorCode == 0' >/dev/null &&
    pasa "clients: the client list answers (empty: nothing adopted)" || falla "clients" || return 1
  openapi "$at" POST /sites '{"name":"lab-x","region":"United States","timeZone":"UTC","scenario":"Office","type":0}' | jq -e '.errorCode == -1007' >/dev/null &&
    pasa "read only: creating a site is refused (-1007, no permission)" || falla "the Viewer client could write" || return 1
  token wrong | jq -e '.errorCode == -44106' >/dev/null && pasa "a wrong client secret is refused" || falla "a wrong secret was not refused" || return 1
  echo "  · $TARGET: note: the Viewer role can still change its own statistics display (privilege «statics»); no devices to adopt in the lab"
}
