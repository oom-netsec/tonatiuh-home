#!/bin/bash
# matriz.sh con una celda de mentira: verde solo con los 7 pasos registrados, cada uno con su evidencia, y una duración mínima.
set -u
aqui=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fallos=0; bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
mkdir -p "$tmp/0.1.0" "$tmp/corrida"; printf 'version=0.1.0\ncommit=abc1234567\n' >"$tmp/0.1.0/version.txt"; tar -C "$tmp" -czf "$tmp/paquete.tar.gz" 0.1.0
# la celda de mentira: sale 0 y escribe en pasos.tsv los pasos que diga $PASOS (con evidencia salvo $SIN)
cat >"$tmp/celda.sh" <<'C'
#!/bin/bash
d=$CORRIDA/$1; mkdir -p "$d"; : >"$d/pasos.tsv"
for n in $(seq 1 "$PASOS"); do printf '%s\tpaso %s\t%s\n' "$n" "$n" "$([ "$n" = "${SIN:-0}" ] || echo "evidencia $n")" >>"$d/pasos.tsv"; done
exit 0
C
chmod +x "$tmp/celda.sh"
corre() { CELDA=$tmp/celda.sh CORRIDA=$tmp/corrida RESULTADO=$tmp/r.md "$@" "$aqui/matriz.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1; }
fila() { grep '^| debian12-amd64 ' "$tmp/r.md"; }
rm -f "$tmp/r.md"; PASOS=7 MINIMO=0 corre env && fila | grep -q '| verde |' && bien "7 pasos con evidencia: verde" || mal "7 pasos: $(fila)"
rm -f "$tmp/r.md"; PASOS=6 MINIMO=0 corre env; fila | grep -q '| rojo | .*6 de 7 pasos' && bien "6 pasos y sale 0: rojo" || mal "6 pasos: $(fila)"
rm -f "$tmp/r.md"; PASOS=7 SIN=4 MINIMO=0 corre env; fila | grep -q '| rojo | .*paso 4 sin evidencia' && bien "un paso sin evidencia: rojo" || mal "sin evidencia: $(fila)"
rm -f "$tmp/r.md"; PASOS=7 MINIMO=60 corre env; fila | grep -q '| rojo | .*demasiado rápido' && bien "7 pasos en menos del mínimo: rojo" || mal "rápido: $(fila)"
# reintentos (REINTENTAR): una celda que falla por algo de afuera se repite hasta 3 veces, y se anota
cat >"$tmp/celda2.sh" <<'C'
#!/bin/bash
n=$(( $(cat "$CORRIDA/intentos" 2>/dev/null || echo 0) + 1 )); echo $n >"$CORRIDA/intentos"
d=$CORRIDA/$1; mkdir -p "$d"; : >"$d/pasos.tsv"
[ $n -ge 2 ] || { echo "  ✗ $1: Error code: 500"; exit 1; }
for i in 1 2 3 4 5 6 7; do printf '%s\tpaso\tevidencia %s\n' "$i" "$i" >>"$d/pasos.tsv"; done
C
chmod +x "$tmp/celda2.sh"; rm -f "$tmp/r.md" "$tmp/corrida/intentos"
CELDA=$tmp/celda2.sh CORRIDA=$tmp/corrida RESULTADO=$tmp/r.md MINIMO=0 REINTENTAR=debian12-amd64 "$aqui/matriz.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1
fila | grep -q '| verde |.*intento 2 de 3' && bien "falla y luego pasa: verde, anotando el intento" || mal "reintento: $(fila)"
rm -f "$tmp/r.md" "$tmp/corrida/intentos"
CELDA=$tmp/celda2.sh CORRIDA=$tmp/corrida RESULTADO=$tmp/r.md MINIMO=0 "$aqui/matriz.sh" debian12-amd64 "$tmp/paquete.tar.gz" >/dev/null 2>&1
fila | grep -q '| rojo |' && bien "sin REINTENTAR, no se reintenta" || mal "reintentó sin pedirlo: $(fila)"
echo; [ "$fallos" -eq 0 ] && echo "matriz: todo verde" || echo "matriz: $fallos rojos"; [ "$fallos" -eq 0 ]
