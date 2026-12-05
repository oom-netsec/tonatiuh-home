# Estado de Release (0.1)

| Tema | Estado | Por qué |
|---|---|---|
| `tonatiuh restaurar` | no se hará en 0.1 | Restaurar bien exige versión igual o migración, dueños y permisos por servicio y, con copias cifradas, la llave privada, que nunca vive en el equipo. En 0.1 se documenta a mano (`docs/instalacion.md`, «Restaurar un respaldo») con lo que `tonatiuh respaldar` ya deja completo. |
| Podman necesita `/etc/resolv.conf` | hecho (documentado) | Su DNS interno (aardvark-dns) no arranca sin él. Todo equipo normal lo tiene; en la matriz, la VM aislada escribe uno mínimo. |
| Arch: `pacman -Syu` al instalar el motor | hecho | Arch no admite instalar sin actualizar; el plan lo avisa antes y no se deshace. |
| Matriz completa con un solo paquete | pendiente | Se corre de nuevo, completa, con el paquete que salga de los arreglos de la auditoría de cierre. |
