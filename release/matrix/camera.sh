# shellcheck shell=bash disable=SC2154  # S, T, arch, here, v, proxy_env and the helpers come from cell.sh, which sources this
# The camera cell (audit 0.4, R9): video end to end through the edge. A fake RTSP camera on the simulated LAN (go2rtc taken out of the
# installed image, in its own network namespace at 10.66.0.20, fed by ffmpeg's testsrc in H.264), enrolled the way the web app does it
# (test, enroll, password), and watched the way the web app does it: the short-lived permission, then go2rtc's WebSocket signalling
# through the edge with WebRTC (webrtc-probe, the edge's certificate pinned). One step; it takes «On your network»'s place.
# Runs after the first run (cell.sh's cookie jar holds the admin's session) and before the reboot.
cam_ip=10.66.0.20 cam_port=8554 cam_mac=00:00:5e:00:53:0c
cam_user=camara cam_pass=$(head -c 18 /dev/urandom | base64 | tr -d '/+=')

# the probe, static, for the VM's architecture
# shellcheck source=../env.sh
(cd "$here/../tools/webrtc-probe" && source ../../env.sh && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$T/webrtc-probe" .) >"$T/sonda-build.log" 2>&1 ||
  fail "could not build webrtc-probe: $(tail -3 "$T/sonda-build.log" | tr '\n' ' ')"
"${S[@]}" 'mkdir -p /root/camara' && scp -q -i "$T/llave" -P "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$T/webrtc-probe" root@127.0.0.1:/root/camara/ ||
  fail "webrtc-probe was not copied to the VM"

# ffmpeg from the distro's own packages (Fedora: ffmpeg-free, with Cisco's openh264 for H.264), through the proxy
# a mirror that fails once (verification 0.5c: Cisco's openh264 for Fedora) is retried: up to 3 attempts, the metadata refreshed in between
ffmpeg_ok=0
for attempt in 1 2 3; do
  "${S[@]}" "env $proxy_env sh -c 'if command -v apt-get >/dev/null; then apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends ffmpeg
  elif command -v dnf >/dev/null; then dnf install -y -q --allowerasing --enablerepo=fedora-cisco-openh264 ffmpeg-free openh264 || { dnf clean metadata >/dev/null; exit 1; }
  else echo no apt-get or dnf; exit 1; fi'" >>"$T/ffmpeg.log" 2>&1 && { ffmpeg_ok=1; break; }
  echo "(attempt $attempt of 3 failed)" >>"$T/ffmpeg.log"; [ "$attempt" = 3 ] || sleep 30
done
[ "$ffmpeg_ok" = 1 ] || fail "ffmpeg did not install in 3 attempts: $(grep -v '^(attempt' "$T/ffmpeg.log" | tail -3 | tr '\n' ' ')"

# no authentication on the fake camera: go2rtc's RTSP server only offers Basic, and Tonatiuh never sends a password in clear text,
# not even to test (rtsp.ErrBasicOnly). Tonatiuh still gets a user and password (the device's secret): a camera that does not ask
# for them never sees them. Real cameras with Digest are pi-real's.
# the camera: go2rtc out of the installed image (never started there), as an RTSP server with a password, in its own namespace
# (simulated-lan.sh's device(), so its log goes with the others into the diagnostics); ffmpeg publishes into it
"${S[@]}" "set -e; . /opt/tonatiuh/tonatiuh.env; e=\$TONATIUH_ENGINE
  id=\$(\$e create tonatiuh-product/go2rtc:\${TONATIUH_VERSION:-$v}); \$e cp \"\$id:/go2rtc\" /root/camara/go2rtc; \$e rm \"\$id\" >/dev/null
  printf '%s\n' 'app: {modules: [api, rtsp]}' 'api: {listen: \"\"}' 'rtsp: {listen: \":$cam_port\"}' 'streams: {test: null}' 'log: {level: info}' >/root/camara/go2rtc.yaml
  . /usr/local/sbin/simulated-lan.sh; device camara $cam_ip 0c
  # started here, not through device(): its «pgrep -f» would find this very command line and never start it
  (setsid nsenter --net=/run/netns/camara /root/camara/go2rtc -config /root/camara/go2rtc.yaml </dev/null >/var/log/simulado-camara.log 2>&1 &)" >"$T/camara.log" 2>&1 ||
  fail "the fake camera did not start: $(tail -3 "$T/camara.log" | tr '\n' ' ')"
wait_for 60 "${S[@]}" "nsenter --net=/run/netns/camara ss -ltn | grep -q ':$cam_port '" || fail "the fake camera does not listen on $cam_ip:$cam_port"
enc=$("${S[@]}" 'ffmpeg -hide_banner -encoders 2>/dev/null | grep -qw libx264 && echo libx264 || echo libopenh264')
x264=; [ "$enc" = libx264 ] && x264="-preset ultrafast -tune zerolatency -profile:v baseline"
# in a loop with a socket timeout: a publish that hangs in its handshake (seen once: connected, nothing flowing) exits and reconnects
"${S[@]}" "setsid sh -c 'while :; do ffmpeg -hide_banner -loglevel warning -re -f lavfi -i testsrc=size=640x360:rate=15 -c:v $enc $x264 -pix_fmt yuv420p -g 15 -b:v 800k \
  -f rtsp -rtsp_transport tcp -timeout 5000000 rtsp://$cam_ip:$cam_port/test; sleep 2; done' </dev/null >/var/log/simulado-ffmpeg.log 2>&1 &"
# the stream is there only when a reader gets its video: that, not a running ffmpeg, is the camera being up
# the SDP, not a decode: Fedora's ffmpeg-free decodes H.264 only through openh264, which fails on this stream
stream_up() { "${S[@]}" "timeout 5 bash -c 'exec 3<>/dev/tcp/$cam_ip/$cam_port; printf \"DESCRIBE rtsp://$cam_ip:$cam_port/test RTSP/1.0\\r\\nCSeq: 1\\r\\nAccept: application/sdp\\r\\n\\r\\n\" >&3; cat <&3' 2>/dev/null | grep -qa 'rtpmap:[0-9]* H264/'"; }
wait_for 90 stream_up || fail "the fake camera's stream never carried H.264: $("${S[@]}" 'tail -3 /var/log/simulado-ffmpeg.log' | tr '\n' ' ')"

# as the web app does: test (until the core knows the home network), enroll with a fixed IP, then the password
camera_test() { [ "$(api /cameras/test -d "{\"ip\":\"$cam_ip\",\"type\":\"rtsp\",\"port\":$cam_port,\"path\":\"/test\",\"user\":\"$cam_user\",\"password\":\"$cam_pass\"}" | tee "$T/camara-prueba.json" | jq -r .ok)" = true ]; }
wait_for 300 camera_test || fail "the camera test did not pass: $(head -c 300 "$T/camara-prueba.json")"
api /devices -d "{\"name\":\"Cámara de prueba\",\"type\":\"camera\",\"interfaces\":[{\"mac\":\"$cam_mac\",\"ipMode\":\"fixed\",\"expectedIp\":\"$cam_ip\"}],\"streams\":[{\"type\":\"rtsp\",\"channel\":null,\"secret\":\"missing\",\"port\":$cam_port,\"path\":\"/test\"}]}" >"$T/camara.json"
device=$(jq -r .id "$T/camara.json"); [[ $device =~ ^[0-9a-f-]{36}$ ]] || fail "enrolling the camera gave: $(head -c 300 "$T/camara.json")"
[ "$(api "/devices/$device/secret" -X PUT -o /dev/null -w '%{http_code}' -d "{\"user\":\"$cam_user\",\"password\":\"$cam_pass\"}")" = 204 ] || fail "saving the camera's password failed"
camera_up() { api /cameras >"$T/camaras.json" && [ "$(jq -r --arg d "$device" '.[] | select(.device == $d) | .state' "$T/camaras.json")" = ok ]; }
wait_for 300 camera_up || fail "the camera never showed «ok» in /cameras: $(head -c 300 "$T/camaras.json")"
cam=$(jq -r --arg d "$device" '.[] | select(.device == $d) | .id' "$T/camaras.json")

# the permission the web app asks for each try, the session cookie it carries, and the edge's certificate from its own store
path=$(api "/cameras/$cam/stream" | jq -r .webrtc)
[[ $path =~ ^/video/ws\?[A-Za-z0-9_.=\&%-]+$ ]] || fail "the video permission gave: $path"
cookie=$(awk '$6 == "__Host-tonatiuh" { print $7 }' "$T/galleta")
[[ $cookie =~ ^[A-Za-z0-9._~+/=-]+$ ]] || fail "no session cookie in the jar"
read -r lan name port < <("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; echo "$IP_LAN ${NAME:-tonatiuh.local} ${HTTPS_PORT:-443}"')
[[ $lan =~ ^[0-9.]+$ ]] && [[ $name =~ ^[a-z0-9.-]+$ ]] && [[ $port =~ ^[0-9]+$ ]] || fail "tonatiuh.env has no IP_LAN"
# the edge's leaf certificate for that name, as Caddy stored it (/data in the edge is /opt/tonatiuh/edge)
fp=$("${S[@]}" "cat /opt/tonatiuh/edge/certificates/local/$name/$name.crt" | openssl x509 -outform der 2>/dev/null | sha256sum | cut -c1-64)
[[ $fp =~ ^[0-9a-f]{64}$ ]] && [ "$fp" != e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 ] || fail "could not read the edge's certificate for $name"
"${S[@]}" "/root/camara/webrtc-probe -url 'wss://$name:$port$path' -connect '$lan:$port' -fingerprint $fp -cookie '__Host-tonatiuh=$cookie' -timeout 30s -count 5s" >"$T/sonda.json" 2>&1 ||
  fail "no video through the edge: $(head -c 300 "$T/sonda.json")"
ok "camera through the edge" "rtsp://$cam_ip:$cam_port/test (ffmpeg testsrc, $enc) enrolled as $device; probe: $(head -1 "$T/sonda.json")"
