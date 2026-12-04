#!/bin/bash
# El vigilante de mosquitto con un mosquitto de mentira: acusa lo que ya leyó al arrancar, recarga (SIGHUP) cuando el núcleo
# cambia agentes.json o el certificado, acusa cada «cambiado» en aplicado.json y se va si mosquitto muere.
set -u
V=$(cd "$(dirname "$0")/.." && pwd)/imagenes/mosquitto/vigilante.sh
tmp=$(mktemp -d); trap 'kill $pid 2>/dev/null; rm -rf "$tmp"' EXIT
fallos=0; bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
mkdir -p "$tmp/agentes" "$tmp/mqtt"
cat >"$tmp/mosquitto" <<'M'
#!/bin/sh
trap 'echo hup >>"$LOG"' HUP
echo arranca >>"$LOG"
while [ ! -f "$MATAR" ]; do sleep 0.2; done
M
chmod +x "$tmp/mosquitto"
export LOG=$tmp/log MATAR=$tmp/matar AGENTES=$tmp/agentes MQTT=$tmp/mqtt MOSQUITTO=$tmp/mosquitto CADA=0.3
espera() { for _ in $(seq 50); do eval "$1" && return 0; sleep 0.1; done; return 1; }
echo '{"cambiado":"2026-12-04T10:00:00Z","agentes":[]}' >"$tmp/agentes/agentes.json"; echo cert1 >"$tmp/mqtt/servidor.crt"
sh "$V" & pid=$!
espera 'grep -q 2026-12-04T10:00:00Z "$tmp/agentes/aplicado.json" 2>/dev/null' && bien "acusa lo que leyó al arrancar" || mal "sin acuse inicial"
espera '[ "$(grep -c . "$LOG")" -ge 1 ]'; [ "$(grep -c hup "$LOG")" = 0 ] && bien "al arrancar no recarga" || mal "recargó de más"
echo '{"cambiado":"2026-12-04T11:00:00Z","agentes":[{"usuario":"a","hash":"h"}]}' >"$tmp/agentes/.n"; mv "$tmp/agentes/.n" "$tmp/agentes/agentes.json"
espera 'grep -q 2026-12-04T11:00:00Z "$tmp/agentes/aplicado.json"' && espera 'grep -q hup "$LOG"' && bien "agentes nuevos: recarga y acusa" || mal "no recargó o no acusó: $(cat "$LOG" "$tmp/agentes/aplicado.json")"
grep -q '"aplicado":' "$tmp/agentes/aplicado.json" && bien "el acuse dice cuándo" || mal "acuse: $(cat "$tmp/agentes/aplicado.json")"
n=$(grep -c hup "$LOG"); echo cert2 >"$tmp/mqtt/servidor.crt"
espera '[ "$(grep -c hup "$LOG")" -gt '"$n"' ]' && bien "certificado renovado: recarga" || mal "no recargó con el certificado"
touch "$MATAR"
espera '! kill -0 $pid 2>/dev/null' && bien "si mosquitto muere, el vigilante también (y el motor lo reinicia)" || mal "el vigilante sigue vivo"
echo; [ "$fallos" -eq 0 ] && echo "vigilante: todo verde" || echo "vigilante: $fallos rojos"; [ "$fallos" -eq 0 ]
