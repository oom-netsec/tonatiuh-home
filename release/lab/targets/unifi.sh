# UniFi Network Application (Ubiquiti's own Debian package, pinned with Ubiquiti's checksum) installed on the lab host, a
# Debian 12 VM: no container image. Its dependencies come from signed apt repositories whose keys are pinned: MongoDB 8.0 from
# MongoDB's own repository (the package accepts 3.6 to 8.0) and Temurin 25 from Adoptium (the Java it names first).
# The controller's first-run setup is done over its own API with a per-run super admin, who then creates a local read-only admin.
# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh: it sets aqui and reads RAM_MB, DISK_MB, up and smoke
RAM_MB=0          # no VM of its own: the lab host with 3 GB (Java and MongoDB)
DISK_MB=3000      # the lab host's overlay with MongoDB, Temurin and the controller
LAB_HOST=debian12-amd64
LAB_HOST_PORT=8443

instalar() { # the vendor package and its pinned dependencies on the lab host
  local deb
  deb=$("$aqui/fetch.sh" unifi) || return 1
  LAB_HOST=$LAB_HOST LAB_HOST_PORT=$LAB_HOST_PORT labhost_up 3072 gnupg ca-certificates || return 1
  apt_repo mongodb https://pgp.mongodb.com/server-8.0.asc 4B0752C1BCA238C0B4EE14DC41DE058A4E7DCA05 \
    'https://repo.mongodb.org/apt/debian bookworm/mongodb-org/8.0 main' || return 1
  apt_repo adoptium https://packages.adoptium.net/artifactory/api/gpg/key/public 3B04D753C9050D9A5D343F39843C48A565F8F04B \
    'https://packages.adoptium.net/artifactory/deb bookworm main' || return 1
  scp -q -i "$R/key" -P "$P_SSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$deb" root@127.0.0.1:/root/unifi.deb || return 1
  H "env $proxy_env DEBIAN_FRONTEND=noninteractive sh -c 'apt-get update -q && apt-get install -y -q mongodb-org-server temurin-25-jre /root/unifi.deb'" \
    >"$R/install.log" 2>&1 || { falla "installing the controller (see $R/install.log)"; return 1; }
}

u() { # u <cookie jar> <method> <path> [json]: the controller's API with a session cookie and its CSRF token
  local csrf
  csrf=$(awk '$6 == "csrf_token" { print $7 }' "$1" 2>/dev/null)
  curl -sk --max-time 30 -b "$1" -c "$1" -X "$2" -H 'Content-Type: application/json' ${csrf:+-H "X-Csrf-Token: $csrf"} \
    "https://127.0.0.1:$P_API$3" ${4:+-d "$4"}
}
entrar() { rm -f "$1"; u "$1" POST /api/login "{\"username\":\"$2\",\"password\":\"$3\"}" | jq -e '.meta.rc == "ok"' >/dev/null; }

up() {
  local a=$R/admin.jar
  instalar || return 1
  esperar 600 bash -c "curl -sk --max-time 5 https://127.0.0.1:$P_API/status | jq -e .meta.up" || { falla "the controller did not come up"; return 1; }
  # first run, as its own setup wizard does it (/api/cmd/sitemgr, then the identity, then «installed»)
  u "$a" POST /api/cmd/sitemgr "{\"cmd\":\"add-default-admin\",\"name\":\"lab-admin\",\"email\":\"lab-admin@example.invalid\",\"x_password\":\"$LAB_ADMIN_PASS\"}" | jq -e '.meta.rc == "ok"' >/dev/null &&
  u "$a" POST /api/set/setting/super_identity '{"name":"lab-unifi"}' | jq -e '.meta.rc == "ok"' >/dev/null &&
  u "$a" POST /api/cmd/system '{"cmd":"set-installed"}' | jq -e '.meta.rc == "ok"' >/dev/null || { falla "the first-run setup"; return 1; }
  entrar "$a" lab-admin "$LAB_ADMIN_PASS" || { falla "the super admin cannot log in"; return 1; }
  u "$a" POST /api/s/default/cmd/sitemgr "{\"cmd\":\"create-admin\",\"name\":\"$LAB_RO_USER\",\"email\":\"$LAB_RO_USER@example.invalid\",\"x_password\":\"$LAB_RO_PASS\",\"role\":\"readonly\",\"requires_new_password\":false,\"permissions\":[]}" |
    jq -e '.meta.rc == "ok"' >/dev/null || { falla "creating the read-only admin"; return 1; }
  pasa "up: the controller answers on 127.0.0.1:$P_API"
}

smoke() {
  local j=$R/ro.jar
  entrar "$j" "$LAB_RO_USER" "$LAB_RO_PASS" && pasa "the local read-only admin logs in" || falla "login" || return 1
  u "$j" GET /api/self/sites | jq -e '.data[] | select(.name == "default") | .role == "readonly"' >/dev/null && pasa "api/self/sites: role readonly on the default site" || falla "api/self/sites" || return 1
  u "$j" GET /api/s/default/stat/sysinfo | jq -er '.data[0].version' >"$R/version" && pasa "stat/sysinfo: UniFi Network $(cat "$R/version")" || falla "stat/sysinfo" || return 1
  u "$j" GET /api/s/default/stat/health | jq -e '.meta.rc == "ok" and (.data | length) > 0' >/dev/null && pasa "stat/health: the site's subsystems" || falla "stat/health" || return 1
  u "$j" GET /api/s/default/stat/sta | jq -e '.meta.rc == "ok"' >/dev/null && pasa "stat/sta: the client list answers (empty: nothing adopted)" || falla "stat/sta" || return 1
  u "$j" POST /api/s/default/rest/networkconf '{"name":"lab-x","purpose":"corporate","ip_subnet":"192.0.2.1/24"}' | jq -e '.meta.rc == "error" and (.meta.msg | test("NoPermission"))' >/dev/null &&
    pasa "read only: creating a network is refused (NoPermission)" || falla "the read-only admin could write" || return 1
  entrar "$R/x.jar" "$LAB_RO_USER" wrong && { falla "a wrong password was accepted"; return 1; } || pasa "a wrong password is refused"
  echo "  · $TARGET: note: no devices to adopt in the lab; access points, switches and their clients need recordings or hardware"
}
