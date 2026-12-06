# Estado de Release (0.1)

| Tema | Estado | Por qué |
|---|---|---|
| `tonatiuh restaurar` | no se hará en 0.1 | Restaurar bien exige versión igual o migración, dueños y permisos por servicio y, con copias cifradas, la llave privada, que nunca vive en el equipo. En 0.1 se documenta a mano (`docs/instalacion.md`, «Restaurar un respaldo») con lo que `tonatiuh respaldar` ya deja completo. |
| Podman necesita `/etc/resolv.conf` | hecho (documentado) | Su DNS interno (aardvark-dns) no arranca sin él. Todo equipo normal lo tiene; en la matriz, la VM aislada escribe uno mínimo. |
| Arch: `pacman -Syu` al instalar el motor | hecho | Arch no admite instalar sin actualizar; el plan lo avisa antes y no se deshace. |
| Matriz completa con un solo paquete | hecho | 23 de 23 VMs y pi-real Trixie en verde con el paquete de 6e7cb7c (hoy 637fcd5, mismo árbol) (`release/matriz/resultado-0.1.md`). |
| Grupo `docker` y limpieza de red sin reiniciar al desinstalar | no se hará en 0.1, va a 0.2 | Es inocuo: el grupo queda vacío y sin el demonio no da acceso a nada; `docker0`, las reglas del cortafuegos y `/run/docker` se van al reiniciar. Cambiar desinstalar obligaría a otra corrida completa. En 0.1 se documenta: reiniciar después de desinstalar (`docs/instalacion.md`, «Desinstalar»). |
| Raspberry Pi OS Bookworm en hardware real | no se hará en 0.1, va a 0.3 | Su base es Debian 12, cuya celda arm64 salió verde, y el hardware de la Pi ya se probó con Trixie. Se prueba en 0.3, con la imagen de SD. |
| shellcheck en CI | hecho | A nivel warning: las notas de estilo (SC2015 en el patrón `prueba && bien || mal`, SC2016 en comillas simples a propósito) no son defectos. Las 5 SC2086 se revisaron a mano: ninguna se rompe con espacios ni vacía (un código de salida numérico y una lista fija que se parte a propósito). De paso: `comun.sh` se carga con source y no tiene que ser ejecutable, y la prueba del medidor de peso ya no falla en rutas con espacios. |
