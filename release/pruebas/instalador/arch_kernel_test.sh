#!/bin/bash
# Arch: el «pacman -Syu» del instalador puede traer un kernel nuevo, y entonces los módulos del que corre ya no están y el motor
# no arranca hasta reiniciar. El instalador se detiene limpio antes de instalar el motor, dice la orden exacta para repetir tras
# reiniciar (sale con 3) y, repetida, termina sin anotar nada dos veces. Si alguien se arrepiente a la mitad, desinstalar deja todo como estaba.
source "$(dirname "$0")/comun.sh"
echo "Arch con kernel nuevo"
orden=(--si --instalar-motor --cortafuegos no)
arch_con_kernel_nuevo() {
  preparar arch; mkdir -p "$SIS/usr/lib/modules/x86_64"; : >"$ESTADO/pacman-paq"
  # el primer -Syu cambia el kernel: se van los módulos del que corre (uname -r da x86_64 en las pruebas); el segundo no trae nada
  falso pacman 'case "$1" in
    -Syu) [ -d "$TONATIUH_SISTEMA/usr/lib/modules/x86_64-nuevo" ] || rm -rf "$TONATIUH_SISTEMA/usr/lib/modules/x86_64"; mkdir -p "$TONATIUH_SISTEMA/usr/lib/modules/x86_64-nuevo";;
    -S) echo "$3" >>"$ESTADO/pacman-paq"; [ "$3" = docker ] && echo 29.10.1 >"$ESTADO/docker";;
    -Qq) cat "$ESTADO/pacman-paq";; esac; exit 0'
  falso sleep 'exit 0'
}
arch_con_kernel_nuevo; antes=$(foto | grep -v usr/lib/modules)
tonatiuh instalar "${orden[@]}" >"$tmp/s" 2>&1; e=$?
[ $e = 3 ] && bien "se detiene con 3" || mal "salió con $e: $(sed -n "\$p" "$tmp/s")"
grep -qF "Arch actualizó el kernel" "$tmp/s" && grep -qF "sudo sh $PAQ/instalar.sh ${orden[*]}" "$tmp/s" && bien "dice reiniciar y la orden exacta" || mal "mensaje: $(grep tonatiuh: "$tmp/s")"
! grep -q '^pacman -S ' "$LOG" && ! grep -q '^docker load' "$LOG" && bien "antes de instalar el motor" || mal "siguió: $(grep -E '^(pacman -S |docker load)' "$LOG" | head -2)"
grep -qF "si se actualiza el kernel" <(tonatiuh instalar --plan 2>&1) && bien "el plan lo avisa" || mal "el plan no lo avisa"
# reiniciar: el kernel nuevo corre y sus módulos están
mkdir -p "$SIS/usr/lib/modules/x86_64"
if tonatiuh instalar "${orden[@]}" >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s"; then bien "repetida tras reiniciar, termina"; else mal "repetida: $(sed -n "\$p" "$tmp/s")"; fi
[ -z "$(awk "n[\$0]++ == 1" "$RAIZ/instalacion.json")" ] && bien "nada anotado dos veces" || mal "repetidos: $(awk "n[\$0]++ == 1" "$RAIZ/instalacion.json" | head -3)"
# arrepentirse a la mitad: desinstalar deja el sistema como estaba (salvo lo que actualizó -Syu, que no se deshace)
arch_con_kernel_nuevo; antes=$(foto | grep -v usr/lib/modules)
tonatiuh instalar "${orden[@]}" >/dev/null 2>&1
echo "borrar datos" >"$TONATIUH_TTY"
tonatiuh desinstalar --si --borrar-datos >"$tmp/d" 2>&1 && bien "desinstalar a la mitad funciona" || mal "desinstalar: $(sed -n "\$p" "$tmp/d")"
[ "$(foto | grep -v usr/lib/modules)" = "$antes" ] && bien "queda como estaba" || mal "quedó: $(diff <(echo "$antes") <(foto | grep -v usr/lib/modules) | head -5)"
fin "Arch con kernel nuevo"
