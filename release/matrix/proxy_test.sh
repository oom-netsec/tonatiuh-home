#!/bin/bash
# El proxy de las VMs: deja pasar a internet público y niega loopback, redes privadas y link-local (por IP y por nombre).
set -u
aqui=$(cd "$(dirname "$0")" && pwd); p=$((20000 + RANDOM % 20000))
python3 -I "$aqui/proxy.py" "$p" 2>/dev/null & pid=$!; trap 'kill $pid' EXIT; sleep 1
fallos=0; bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
codigo() { curl -s --noproxy "" -o /dev/null -w '%{http_code}' --max-time 20 -x "http://127.0.0.1:$p" "$@"; }
[ "$(codigo -I https://cloud.debian.org/)" != 000 ] && bien "HTTPS público pasa (CONNECT)" || mal "HTTPS público no pasa"
[ "$(codigo -I http://cloud.debian.org/)" != 403 ] && bien "HTTP público pasa" || mal "HTTP público no pasa"
for d in "http://127.0.0.1:$p/" "http://localhost/" "http://10.""0.0.1/" "http://192.168"".1.1/" "http://172.16"".0.1/" "http://172.31"".255.1/" "http://100.64"".0.1/" "http://169.254"".169.254/"; do
  [ "$(codigo "$d")" = 403 ] && bien "niega $d" || mal "dejó pasar $d"
done
# curl no manda ::1 por un proxy: el pedido va a mano
r=$(python3 -c "import socket,sys; s=socket.create_connection(('127.0.0.1',$p)); s.sendall(b'GET http://[::1]/ HTTP/1.1\r\n\r\n'); print(s.recv(40).decode())")
grep -q ' 403 ' <<<"$r" && bien "niega http://[::1]/" || mal "dejó pasar [::1]: $r"
[ "$(codigo -I "https://10.""0.0.1/" 2>/dev/null)" = 000 ] && bien "niega CONNECT a una privada" || mal "CONNECT a una privada"
echo; [ "$fallos" -eq 0 ] && echo "proxy: todo verde" || echo "proxy: $fallos rojos"; [ "$fallos" -eq 0 ]
