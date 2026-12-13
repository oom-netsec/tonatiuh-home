#!/bin/sh
# First run of the SD image (runs once, as root, from tonatiuh-first-run.service): installs Tonatiuh from the package
# that comes in the image. Since 0.5 the image also carries the engine, with the package's images already loaded in it (design 0.5 §1),
# so it needs no internet: only an IPv4 address on an interface (from a router, or any DHCP; with no default route the installer takes
# the interface's own address). An image without the engine (0.4's) downloads it from the Raspberry Pi OS repos: that needs internet
# this one time, and without a network the note asks for it and it retries. It leaves on the
# boot partition what is needed to get in: the address, the one-time code and the certificate fingerprint. If something fails, it writes it
# there and exits with an error: the unit retries and, since the installer resumes from its manifest, a cut halfway carries on where it stopped.
# When done it disables itself and deletes the package copy (its images are already in the engine).
# For tests: TONATIUH_SYSROOT (or the old TONATIUH_SISTEMA) puts a folder in front of /boot, /opt and /etc.
set -u
SYSROOT=${TONATIUH_SYSROOT:-${TONATIUH_SISTEMA:-}}
PKG=$SYSROOT/opt/tonatiuh-package
A=$SYSROOT/boot/firmware/tonatiuh-first-run.txt
write_note() { # the file is replaced whole at once (never left half-written on the card) and only if its text changed: spares the FAT
  printf '%s\n' "$@" | cmp -s - "$A" 2>/dev/null && return 0
  printf '%s\n' "$@" >"$A.new" && mv "$A.new" "$A"
}
# --notice (or the old --nota; tonatiuh-notice.timer, every little while): when the wizard is finished, the core deletes the code; the
# note changes to «already used», without the code, and the timer is turned off. While it is still pending, nothing changes.
if [ "${1:-}" = --notice ] || [ "${1:-}" = --nota ]; then
  [ -f "$A" ] && grep -q 'One-time code' "$A" || exit 0
  [ ! -e "$SYSROOT/opt/tonatiuh/data/first-run.txt" ] || exit 0
  updated=$(sed 's|^One-time code / Código de un uso:.*|One-time code / Código de un uso:   already used / ya se usó|; /works once/d' "$A")
  write_note "$updated"
  systemctl disable --now tonatiuh-notice.timer >/dev/null 2>&1 || true
  exit 0
fi
v=$(ls "$PKG" 2>/dev/null | head -1)
[ -n "$v" ] && [ -r "$PKG/$v/install.sh" ] || { write_note "Tonatiuh: the package was not found in /opt/tonatiuh-package." \
  "Tonatiuh: no se encontró el paquete en /opt/tonatiuh-package."; exit 1; }
no_network() {
  write_note "Tonatiuh $v: connect the Pi to the internet (Wi-Fi or cable) to install the engine, just once; it retries by itself." \
    "Tonatiuh $v: conecta la Pi a internet (Wi-Fi o cable) para instalar el motor, una sola vez; se reintenta sola." "" "$@"
  exit 1
}
engine=--install-engine; [ ! -x "$SYSROOT/usr/bin/docker" ] || engine=   # the engine already in the image: nothing to download
[ -z "$engine" ] || [ -n "$(ip -4 route show default 2>/dev/null; ip -6 route show default 2>/dev/null)" ] ||
  no_network "(sin ruta por defecto / no default route)"   # IPv4 or IPv6
# the engine in the image but not answering (audit 0.5 S15): say so; asking for internet would be wrong, and nothing is downloaded
[ -n "$engine" ] || "$SYSROOT/usr/bin/docker" version >/dev/null 2>&1 || {
  write_note "Tonatiuh $v: the container engine in the image does not answer; it retries by itself. On the Pi: sudo systemctl status docker" \
    "Tonatiuh $v: el motor de contenedores de la imagen no contesta; se vuelve a intentar sola."; exit 1; }
# if a cut came after the installation finished (the containers already listen), it is not repeated: only the note is missing
if grep -q '"type": "done", "value": "complete"' "$SYSROOT/opt/tonatiuh/install.json" 2>/dev/null; then output=
else
write_note "Tonatiuh $v: installing… (a few minutes; this note changes when done)" "Tonatiuh $v: instalando… (unos minutos; esta nota cambia al terminar)"
inst=0; output=$(TONATIUH_SYSROOT="$SYSROOT" sh "$PKG/$v/install.sh" --yes $engine --firewall no 2>&1) || inst=$?
printf '%s\n' "$output"   # into the journal too: what the installer did is read there (audit 0.5 S6), not only its tail in the note
if [ "$inst" != 0 ]; then
  # it could not download the engine: a mirror down or the Pi without a way out to the internet
  printf '%s\n' "$output" | grep -qE 'espejo de tu distro falló|mirror failed|Temporary failure resolving|Could not resolve|Network is unreachable' &&
    no_network "$(printf '%s\n' "$output" | tail -3)"
  write_note "Tonatiuh $v: the installation failed; it retries by itself. On the Pi: sudo journalctl -u tonatiuh-first-run" \
    "Tonatiuh $v: la instalación falló; se vuelve a intentar sola." "" "$(printf '%s\n' "$output" | tail -5)"
  exit 1
fi
fi
# the Pi's IP, from its route (the installer's output is not there if it was skipped)
ip=$(ip -4 route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)
# no default route (a bare switch, a LAN with no gateway): the address the installer chose, and the note says why
router=
if [ -z "$ip" ]; then
  ip=$(sed -n 's/^IP_LAN=//p' "$SYSROOT/opt/tonatiuh/tonatiuh.env" 2>/dev/null | head -1)
  router="No router (default route) found: this is the Pi's own address on its network. / Sin router (ruta por defecto): es la dirección de la Pi en su red."
fi
# the core generates the code as soon as it starts: wait up to 5 minutes
i=0; while [ ! -s "$SYSROOT/opt/tonatiuh/data/first-run.txt" ] && [ $i -lt 60 ]; do sleep 5; i=$((i + 1)); done
code=$(cat "$SYSROOT/opt/tonatiuh/data/first-run.txt" 2>/dev/null)
# the fingerprint, from the edge as soon as it answers (up to 2 minutes)
fingerprint='' i=0
while [ -z "$fingerprint" ] && [ $i -lt 24 ]; do
  fingerprint=$(curl -sk --max-time 20 --resolve tonatiuh.local:443:127.0.0.1 https://tonatiuh.local/api/v1/first-run 2>/dev/null |
    sed -n 's/.*"caFingerprint":"\([0-9a-f]*\)".*/\1/p')
  [ -n "$fingerprint" ] || sleep 5; i=$((i + 1))
done
set -- "Tonatiuh $v" "" \
  "Open / Abre:            https://tonatiuh.local   (or / o https://${ip:-<the Pi IP / la IP de la Pi>})" \
  "One-time code / Código de un uso:   ${code:-(sudo tonatiuh status)}" \
  "Certificate fingerprint / Huella del certificado (SHA-256):" "  ${fingerprint:-(shown by the wizard / la muestra el asistente)}" "" \
  "The code works once and expires in 24 hours. / El código sirve una sola vez y vence en 24 horas."
[ -z "$router" ] || set -- "$@" "" "$router"
# offline the Pi's clock was never set (fake-hwclock: the image's build time or the last shutdown; audit 0.5 S7): the certificate's
# validity starts from it, so say how it is fixed. Online, the first sync may simply not have come yet: said as of now (verification 0.5 VS7)
[ "$(timedatectl show -p NTPSynchronized --value 2>/dev/null)" = yes ] || set -- "$@" "" \
  "The Pi's clock has not been set by a time server yet, when this note was written. The web certificate still works with a clock up to 132 days behind; if the browser says it has expired, connect the Pi to the internet once and the time is set." \
  "El reloj de la Pi no se ha puesto con un servidor de hora todavía, al escribir esta nota. El certificado de la web sigue sirviendo con un reloj hasta 132 días atrasado; si el navegador dice que venció, conecta la Pi a internet una vez y se pone la hora."
write_note "$@"
systemctl disable tonatiuh-first-run.service >/dev/null 2>&1 || true
systemctl enable --now tonatiuh-notice.timer >/dev/null 2>&1 || true   # so the note says «already used» when the wizard is finished
rm -rf "$PKG"
