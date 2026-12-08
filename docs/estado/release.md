# Estado de Release

## 0.1

| Tema | Estado | Por qué |
|---|---|---|
| `tonatiuh restaurar` | no se hará en 0.1 | Restaurar bien exige versión igual o migración, dueños y permisos por servicio y, con copias cifradas, la llave privada, que nunca vive en el equipo. En 0.1 se documenta a mano (`docs/es/instalacion.md`, «Restaurar un respaldo»; `docs/installation.md`, “Restoring a backup”) con lo que `tonatiuh respaldar` ya deja completo. |
| Podman necesita `/etc/resolv.conf` | hecho (documentado) | Su DNS interno (aardvark-dns) no arranca sin él. Todo equipo normal lo tiene; en la matriz, la VM aislada escribe uno mínimo. |
| Arch: `pacman -Syu` al instalar el motor | hecho | Arch no admite instalar sin actualizar; el plan lo avisa antes y no se deshace. |
| Matriz completa con un solo paquete | hecho | 23 de 23 VMs y pi-real Trixie en verde con el paquete de 6e7cb7c (hoy 637fcd5, mismo árbol) (`release/matriz/resultado-0.1.md`). |
| shellcheck en CI | hecho | A nivel warning: las notas de estilo (SC2015 en el patrón `prueba && bien || mal`, SC2016 en comillas simples a propósito) no son defectos. Las 5 SC2086 se revisaron a mano: ninguna se rompe con espacios ni vacía (un código de salida numérico y una lista fija que se parte a propósito). De paso: `comun.sh` se carga con source y no tiene que ser ejecutable, y la prueba del medidor de peso ya no falla en rutas con espacios. |

## 0.2

| Tema | Estado | Por qué |
|---|---|---|
| Grupo `docker` y limpieza de red sin reiniciar al desinstalar | hecho en 0.2 | Solo si el motor lo instaló Tonatiuh y se va: el grupo `docker` (si no existía; queda anotado), `docker0` y lo que pone dockerd con su forma exacta: sus cadenas (DOCKER, DOCKER-ISOLATION-STAGE-*, DOCKER-FORWARD…), los saltos a ellas, su MASQUERADE y sus 3 ACCEPT de `docker0` en FORWARD, o la tabla nft `docker-bridges`. `DOCKER-USER` solo si está vacía o con un único `-j RETURN`. La política de FORWARD se anota antes del motor y se devuelve solo si hoy está en DROP y antes no. Lo parecido o del usuario se queda. Por número de regla, sin `eval` (auditoría 0.2 #3 y #6, y lo que dejó Docker 26 en la Pi). |
| `pi-real-lectura` (equipos de la casa, solo lectura) | hecho | Sin credenciales y sin PIN: cuenta por `tonatiuh crear-admin`, ejecutor inerte comprobado antes de leer y antes de desinstalar; «En tu red», cámaras ONVIF, upnp, ipp, internet, sondas (1 objetivo, la puerta de enlace: nota `fuente.sondas.puerta` y métrica `net.puerta.latencia`) y host. Los bloques los pone `lectura-descubre.py` desde la Pi, por su API: las direcciones de la casa nunca salen de ella. Solo conteos en `release/matriz/resultado-0.2.md`; registros borrados y la Pi limpia. |
| La carpeta de ajustes del núcleo | hecho | `nucleo.json` no decía `ajustes`, así que el núcleo los guardaba en `/datos` y el recolector los buscaba en `/ajustes`; ahora apuntan a la misma carpeta y la política lo comprueba. De 0.1 a 0.2, el núcleo copia el `ajustes.json` viejo. |
| Compose e instalador para `ajustes/conectores.json` y el almacén de secretos | hecho | La carpeta `ajustes` (2750: escribe el núcleo, lee el recolector) y el almacén del recolector (700; secretos y llave en 0600, los crea el código) ya estaban; `tonatiuh respaldar` los lleva, y su prueba lo exige. |
| `release/novedades.json` | hecho desde 0.2 | En 0.1 no se hizo. Desde 0.2, cada versión trae su entrada en es y en, y la CI lo exige. |
| Matriz completa con un solo paquete | hecho con el sello | `release/ensayar.sh` sobre el commit de cierre: CI, paquete y las 23 VMs; el sello queda en `release/salida/ensayado-<commit>`. |
| `tonatiuh restaurar` | no se hará en 0.2 | El mismo porqué que en 0.1; `tonatiuh respaldar` ya lleva todo lo de 0.2 (conectores y secretos guardados con su llave) y el manual dice cómo restaurar a mano. |
| Raspberry Pi OS Bookworm en hardware real | no se hará en 0.2, va a 0.3 | Su base es Debian 12, cuya celda arm64 salió verde; el hardware de la Pi ya se probó con Trixie (`pi-real` y `pi-real-lectura`) y 0.2 no cambió nada físico. Se prueba en 0.3 con la imagen de SD. |

## 0.3

| Tema | Estado | Por qué |
|---|---|---|
| Imagen de SD para Raspberry Pi (beta) | hecho | `release/imagen-sd/armar.sh` parte de la imagen oficial de Raspberry Pi OS Lite Trixie arm64 (SHA-256 fijado, solo de downloads.raspberrypi.com) y agrega el paquete y la unidad de primer arranque, sin chroot ni qemu: el motor lo instala el primer arranque (internet una vez). `revisar.sh` la monta y comprueba contenido, llaves, lista negra y `limpio.sh`. «Beta, probada por partes»: el contenido, con `revisar.sh`, y el primer arranque, en una Pi real (`pi-imagen`, preparada sin grabar la tarjeta). |
| Grabar la imagen en una tarjeta y probarla de punta a punta | no se hará en 0.3 | El dueño decidió no hacer cambios físicos en esta versión. La imagen se publica como beta y la prueba con la tarjeta grabada queda para cuando se pueda cambiar la tarjeta de la Pi de prueba. |
| Motor preinstalado en la imagen | no se hará en 0.3 | Necesita un chroot arm64 (qemu-user-static) en la máquina que arma la imagen; por decisión del dueño, la 0.3 sale sin qemu y el primer arranque instala el motor. |
| SBOM sin datos de la máquina que construye | hecho | syft con `--source-name` y `--source-version`; `construir.sh` falla si `limpio.sh` encuentra el $HOME, el usuario, el nombre de la máquina o rutas de construcción, también dentro de los tar. El paquete v0.2.0 publicado los trae en sus SBOM: la 0.3 lo reemplaza como «latest». |
| Catálogo de zonas de tzdata en las SBOM | hecho (excepción acotada) | El guardián sobre una SBOM excluye solo los `fileName` en `usr/share/zoneinfo/`: es el catálogo de zonas de Debian, no un dato de la casa. Lo demás de la SBOM se revisa con la lista negra (`sbom_test.sh`). |
| `ensayar.sh` guarda el paquete probado | hecho | Copia junto al sello el paquete y el `.sha256` que probó: el clon se borra al salir, y lo que se publica es lo probado. |
| La nota del primer arranque cuando el código ya se usó | hecho | `tonatiuh-nota.timer` revisa cada 2 min: cuando el núcleo borra el código (asistente terminado), la nota dice «ya se usó», sin el código, y el temporizador se apaga. `tonatiuh estado` no repite un código usado o vencido (24 h). La nota solo se reescribe si su texto cambia (cuida la FAT de arranque). |
| Red solo IPv6 en el primer arranque | hecho | Una ruta por defecto IPv6 también cuenta como red. |
| Esperar la hora (`time-sync.target`) en el primer arranque | no se hará en 0.3 | La Pi no tiene reloj propio; si apt rechaza las listas por una hora equivocada, la instalación falla y la unidad reintenta cada 30 s hasta que la hora llega por la red. Esperar la hora de forma explícita no cambia el resultado. |
| Un corte al final del primer arranque | hecho | El instalador anota en el manifiesto que la instalación quedó completa; si la Pi se corta después, el primer arranque no repite la instalación (que daría «443 ocupado» para siempre): solo escribe la nota. |

