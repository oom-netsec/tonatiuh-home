#!/bin/bash
# El cortafuegos se OFRECE: sin un sí no se toca; con un sí, las reglas de los dos puertos, anotadas; desinstalar las quita.
source "$(dirname "$0")/common.sh"
echo "cortafuegos"
for c in firewalld ufw nftables iptables; do
  preparar debian-13; con_docker; echo "$c" >"$ESTADO/cortafuegos"
  tonatiuh instalar --plan 2>&1 | grep -q "cortafuegos: $c;" && bien "$c: se detecta" || mal "$c: no se detecta"
  printf 's\nn\n' >"$TONATIUH_TTY"   # sí a instalar, no al cortafuegos
  tonatiuh instalar >/dev/null 2>&1 || mal "$c: instalar falló"
  ! grep -qE '^(firewall-cmd -q|ufw allow|nft add|iptables -I)' "$LOG" && bien "$c: con «no», ninguna regla" || mal "$c: puso reglas sin permiso"
  preparar debian-13; con_docker; echo "$c" >"$ESTADO/cortafuegos"
  tonatiuh instalar --si >/dev/null 2>&1 || mal "$c: instalar --si falló"
  ! grep -qE '^(firewall-cmd -q|ufw allow|nft add|iptables -I)' "$LOG" && bien "$c: --si solo no basta: nunca se impone" || mal "$c: --si puso reglas"
  preparar debian-13; con_docker; echo "$c" >"$ESTADO/cortafuegos"
  tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1 || mal "$c: instalar --cortafuegos si falló"
  case $c in
    firewalld) quiere='^firewall-cmd -q --permanent --add-port=443/tcp' ;;
    ufw) quiere='^ufw allow 443/tcp' ;;
    nftables) quiere='^nft add rule inet filter input tcp dport 443 accept comment tonatiuh' ;;
    iptables) quiere='^iptables -I INPUT -p tcp --dport 443 -m comment --comment tonatiuh -j ACCEPT' ;;
  esac
  grep -qE "$quiere" "$LOG" && grep -qE "${quiere//443/80}" "$LOG" && bien "$c: con «sí», 443 y 80" || mal "$c: reglas: $(grep -E 'firewall|ufw|nft|iptables' "$LOG" | tail -3)"
  grep -qE "\"tipo\": \"cortafuegos\", \"valor\": \"$c:([a-z]+ [a-z]+ [a-z]+:)?443/tcp\"" "$RAIZ/instalacion.json" && bien "$c: anotadas" || mal "$c: sin anotar"
  printf 'add rule inet filter input tcp dport 443 accept comment "tonatiuh" # handle 7\nadd rule inet filter input tcp dport 80 accept comment "tonatiuh" # handle 8\n' >"$ESTADO/nft"
  : >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1 || mal "$c: desinstalar falló"
  case $c in
    firewalld) quiere='^firewall-cmd -q --permanent --remove-port=443/tcp' ;;
    ufw) quiere='^ufw delete allow 443/tcp' ;;
    nftables) quiere='^nft delete rule inet filter input handle 7' ;;
    iptables) quiere='^iptables -D INPUT -p tcp --dport 443 -m comment --comment tonatiuh -j ACCEPT' ;;
  esac
  grep -qE "$quiere" "$LOG" && bien "$c: desinstalar las quita" || mal "$c: no las quitó: $(grep -E 'firewall|ufw|nft|iptables' "$LOG")"
done
fin cortafuegos
