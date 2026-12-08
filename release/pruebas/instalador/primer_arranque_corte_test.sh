#!/bin/bash
# El primer arranque de la imagen de SD con el instalador REAL: si la Pi se corta después de que Tonatiuh ya quedó instalado (los
# contenedores escuchan en 443) y antes de deshabilitar la unidad, al volver no debe quedarse en bucle con «443 ocupado»: ve que la
# instalación está completa, se la salta y solo escribe la nota con el código y la huella.
source "$(dirname "$0")/comun.sh"
echo "primer arranque tras un corte al final"
preparar raspbian-13; con_docker
mkdir -p "$SIS/opt/tonatiuh-paquete" "$SIS/boot/firmware"; cp -r "$PAQ" "$SIS/opt/tonatiuh-paquete/0.1.0"
falso ip 'case "$*" in *"route show default"*) echo "default via 192.0.2.1 dev eth0";; *"route get"*) echo "192.0.2.1 dev eth0 src 192.0.2.10 uid 0";; *) exit 1;; esac'
falso curl 'echo "{\"huellaCA\":\"0123abcd\",\"pendiente\":true}"'; falso sleep 'exit 0'
primer() { TONATIUH_SISTEMA="$SIS" sh "$REPO/release/imagen-sd/primer-arranque.sh" >"$tmp/s" 2>&1; }
# el corte: el instalador ya terminó (los contenedores escuchan en 443) y el núcleo ya dejó el código; la unidad no se deshabilitó
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "la primera instalación falló"
printf '  0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' >>"$SIS/proc/net/tcp"
mkdir -p "$RAIZ/datos"; echo QWERTY23 >"$RAIZ/datos/primer-arranque.txt"; : >"$LOG"
primer && bien "al volver, termina" || mal "no terminó: $(cat "$SIS/boot/firmware/tonatiuh-primer-arranque.txt" 2>/dev/null | head -3)"
grep -q 'QWERTY23' "$SIS/boot/firmware/tonatiuh-primer-arranque.txt" 2>/dev/null && bien "la nota trae el código" || mal "sin el código en la nota"
grep -q 'systemctl disable tonatiuh-primer-arranque.service' "$LOG" && bien "y se deshabilita" || mal "no se deshabilitó"
! grep -q 'ya está ocupado' "$tmp/s" "$SIS/boot/firmware/tonatiuh-primer-arranque.txt" 2>/dev/null && bien "sin intentar instalar otra vez (443 ocupado)" || mal "intentó instalar otra vez"
cat "$SIS/boot/firmware/tonatiuh-primer-arranque.txt" 2>/dev/null | sed "s/^/      nota: /"
fin "primer arranque tras un corte al final"
