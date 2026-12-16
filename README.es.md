<p align="center">
  <img src="brand/tonatiuh-horizontal-gold.svg" alt="Tonatiuh" width="420">
</p>

<p align="center">
  <b>Panel de red para tu casa: ve qué hay en tu red y cómo va tu internet, sin configurar nada.</b>
</p>

<p align="center">
  <a href="#instalar">Instalar</a> ·
  <a href="docs/es/usuario.md">Manual de uso</a> ·
  <a href="docs/es/instalacion.md">Manual de instalación</a> ·
  <a href="docs/es/devices/README.md">Aparatos</a> ·
  <a href="README.md"><b>English</b></a>
</p>

<p align="center">
  <img src="docs/es/img/home.png" alt="La portada de Tonatiuh: la casa, lo que pide atención y el internet ahora mismo" width="820">
</p>

Tonatiuh es una página que abres en el navegador de tu computadora, tableta o teléfono. Corre en **tu** equipo (una PC vieja, un servidor o una Raspberry Pi), sin nubes ni cuentas de nadie. Nada de tu red sale de tu casa; solo la prueba de velocidad y la de internet salen, y la de velocidad la decides tú en el primer arranque.

## Qué hace

- **«En tu red», sin configurar nada.** Desde el primer minuto ves cada aparato conectado a tu casa: su dirección, su fabricante, si está en línea ahora y cuándo se vio por última vez. Lo nuevo entra a tu inventario solo cuando tú lo apruebas.
- **La salud de tu internet y de tu router.** Latencia, pérdida y velocidad; si el router se cae, te avisa. Un informe de cuánto tiempo estuviste sin internet y **de quién fue la culpa** (del proveedor o de tu casa), listo para imprimir y reclamar.
- **Tus cámaras ONVIF y RTSP** en una sola pantalla, con el video apagado hasta que lo pides para cuidar tu red.
- **«Agregar aparato», con *Probar conexión*.** Para técnicos: switches y Wi-Fi Cisco, TP-Link, impresoras 3D Bambu, impresoras por IPP y computadoras con su agente MQTT. Escribes sus datos, pruebas que lee bien y lo guardas; se pone a trabajar al instante, sin reiniciar nada. Cada marca y familia que conoce, y hasta dónde se probó cada una, está en [Aparatos que Tonatiuh lee](docs/es/devices/README.md).
- **«Pared» con el plano de tu casa.** Sube tu propio plano y acomoda tus aparatos encima, piso por piso, para una pantalla fija en la pared.
- **Mirar nunca cambia nada.** Lo que sí cambia algo en un aparato (bloquear a alguien del Wi-Fi, apagar un puerto) pide un **PIN** y queda en la **bitácora**: quién, cuándo y qué pasó.

<p align="center">
  <img src="docs/es/capturas/on-your-network.png" alt="La pantalla «En tu red»" width="820">
</p>

## Capturas

Todas las capturas usan datos de ejemplo inventados: direcciones IP y MAC de documentación (192.0.2.0/24) y una casa inventada. La interfaz se ve en inglés; también está en español.

| | |
|---|---|
| <img src="docs/es/img/devices.png" alt="La lista de equipos" width="400"> | <img src="docs/es/img/device.png" alt="La página de un equipo, con su lugar en el plano" width="400"> |
| **Equipos**: todo tu inventario, su estado, su dirección y dónde se conecta. | **Un equipo**: sus interfaces, cómo se vigila y su lugar en el plano. |
| <img src="docs/es/img/health.png" alt="La página de Salud: hallazgos, internet y el servidor" width="400"> | <img src="docs/es/img/wall.png" alt="La Pared: una pantalla fija con la casa y lo que pide atención" width="400"> |
| **Salud**: lo que conviene revisar, el internet y la máquina donde corre Tonatiuh. | **Pared**: una pantalla para la pared, con tu plano y lo que pide atención. |
| <img src="docs/es/img/first-start.png" alt="El asistente de primer arranque" width="400"> | <img src="docs/es/img/phone.png" alt="La portada en un teléfono" width="200"> |
| **Primer arranque**: el código de un uso, el idioma, tu cuenta y el PIN. | **En el teléfono**: el mismo panel, hecho para una pantalla chica. |

## Dónde corre

En cualquiera de estos Linux, en contenedores con **Docker o Podman** (si no tienes ninguno, el instalador ofrece ponerlo):

| Linux | PC (amd64) | ARM (arm64) | Motor |
|---|:-:|:-:|---|
| Debian 12 y 13 | ✅ | ✅ | Docker |
| Ubuntu 24.04 y 26.04 LTS | ✅ | ✅ | Docker |
| Fedora 44 y 45 | ✅ | ✅ | Podman |
| AlmaLinux 9 y 10, Rocky Linux 10 | ✅ | ✅ | Podman |
| Arch Linux | ✅ | — | Docker |
| openSUSE Tumbleweed | ✅ | ✅ | Podman |
| Alpine (estable, con OpenRC) | ✅ | ✅ | Docker |
| Raspberry Pi OS 64 bits, en Raspberry Pi 4 y 5 | — | ✅ | Docker |

Para una casa bastan **1 GB de memoria libre y 2 GB de disco**; todo junto usa como máximo 750 MB de memoria.

## Instalar

**Con un comando:** baja `get.sh` de la página de [Releases](../../releases/latest), léelo y córrelo:

```bash
less get.sh
```

```bash
sh get.sh
```

Baja el `SHA256SUMS` de la última versión y comprueba su firma con la llave pública de las versiones que lleva escrita dentro, cuya huella es `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`; luego el paquete, su suma y su firma. Se detiene en lo primero que no cuadre. Después corre el instalador o, si Tonatiuh ya está instalado, lo actualiza. Pregunta antes de usar `sudo`, y necesita `curl` (o el `wget` de GNU: el de BusyBox, como en Alpine, no puede quedarse en https, así que ahí instala antes curl: `apk add curl`), `ssh-keygen`, `sha256sum` y `tar`. `sh get.sh --version 0.5.0` toma esa versión, pero nunca una anterior a lo que hay aquí: sobre una instalación de ningún modo (`tonatiuh update` solo va hacia adelante); sobre los datos que dejó una desinstalación, o en cualquier máquina por debajo de la versión con la que vino get.sh, solo con `--allow-downgrade`. En una instalación nueva cualquier otra opción pasa al instalador, salvo `--key` y `--require-signature`, que get.sh rechaza: siempre comprueba con su propia llave. De esas opciones una actualización solo toma `--yes` y `--root`, e ignora las demás.

Lo mismo sin leerlo antes, en una línea:

```bash
curl -fsSL https://github.com/<owner>/<repository>/releases/latest/download/get.sh | sh
```

**A mano** (también para un equipo sin internet): descarga `tonatiuh-0.5.0.tar.gz` y su suma, `tonatiuh-0.5.0.tar.gz.sha256`, de la página de [Releases](../../releases/latest). Comprueba que el paquete llegó completo y sin cambios (debe decir `OK`):

```bash
sha256sum -c tonatiuh-0.5.0.tar.gz.sha256
```

La suma prueba que el paquete está completo; la **firma** prueba que es nuestro. Descarga también `tonatiuh-0.5.0.tar.gz.sig` y compruébala con la llave pública de las versiones, [`release/signing/tonatiuh-release.pub`](release/signing/tonatiuh-release.pub) en este repositorio y en la página de Releases (`ssh-keygen -lf tonatiuh-release.pub` debe mostrar `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`; la comprobación debe decir `Good "tonatiuh-release" signature`):

```bash
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 tonatiuh-release.pub)" >firmantes
```

```bash
ssh-keygen -Y verify -f firmantes -I tonatiuh-release -n tonatiuh-release -s tonatiuh-0.5.0.tar.gz.sig <tonatiuh-0.5.0.tar.gz
```

Con el `.sig` junto al paquete, `install.sh` la comprueba solo contra la llave de las versiones que lleva fijada dentro (la misma que `release/signing/tonatiuh-release.pub`) y muestra la huella de esa llave; nunca confía en un `.pub` que esté junto al paquete; `--key <ruta>` es solo para un fork que firma sus versiones con su propia llave: install.sh comprueba con esa llave y avisa que no es la llave de las versiones de Tonatiuh; nunca es una forma de pasar una firma que no cuadra. Con `--require-signature` se detiene si no se puede comprobar la firma.

Descomprímelo y corre el instalador como root:

```bash
tar xzf tonatiuh-0.5.0.tar.gz
```

```bash
sudo ./0.5.0/install.sh
```

Primero detecta tu sistema y te muestra **el plan, paso por paso**; luego pregunta si sigue («Continue?»; en español, «¿Sigo?»). Si contestas que no, no toca nada. Para ver solo el plan:

```bash
sudo ./0.5.0/install.sh --plan
```

Todo lo suyo vive en `/opt/tonatiuh`, y anota cada cosa que pone para poder quitarla. Si el 80 o el 443 ya están ocupados, te lo dice antes y te propone otros (`--https-port 8443 --http-port 8080`). El instalador habla inglés, o español si tu `LANG` (o `LC_ALL`) empieza con `es` (por ejemplo `sudo LANG=es_MX.UTF-8 ./0.5.0/install.sh`). Todas las opciones están en el [manual de instalación](docs/es/instalacion.md).

**¿Ya tienes la 0.3 o la 0.4?** No reinstales: `get.sh` la actualiza (o, a mano, `tonatiuh update` con el paquete nuevo), y vuelve sola a la versión que tenías si algo falla. Desde la 0.3 además pasa tus datos a los nombres en inglés: mira [Actualizar desde la 0.3](docs/es/instalacion.md#actualizar-desde-la-03).

### Raspberry Pi: la imagen lista

¿Tienes una Raspberry Pi 4 o 5? Baja `tonatiuh-0.5.0-raspberrypi-arm64.img.xz` de [Releases](../../releases/latest), grábala con **Raspberry Pi Imager** (*Usar personalizada*; pon ahí tu usuario, tu Wi-Fi si la Pi no va por cable y, si quieres, SSH) y prende la Pi. Se instala sola, sin terminal y **sin internet**: la imagen trae el motor de contenedores con las imágenes de Tonatiuh ya cargadas. La Pi solo necesita una dirección en tu red, de tu router (o, sin router, de cualquier servidor DHCP). **Beta:** se prueban el motor y las imágenes de Tonatiuh dentro de la imagen, su primer arranque sin internet en una VM arm64 (con router y sin router) y su comprobación (`check.sh`) sobre la imagen real; la cadena de arranque propia de la Pi (su firmware, su kernel, el crecer la tarjeta) no se ha probado en una tarjeta para la 0.5. En unos minutos abres `https://tonatiuh.local`; el código de un uso queda en la tarjeta, en `tonatiuh-first-run.txt` (o, por SSH, `cat /boot/firmware/tonatiuh-first-run.txt`). Paso por paso: [grabar la imagen](docs/es/instalacion.md#raspberry-pi-grabar-la-imagen).

### El primer arranque

Al terminar, el instalador te da dos cosas: **la dirección** (`https://tonatiuh.local` o `https://<IP de tu equipo>`) y un **código de un uso** de 8 letras y números.

1. Abre la dirección en el navegador. La primera vez avisará que la conexión «no es privada»: es normal, el certificado lo hizo tu propio servidor. El asistente te da una **huella** para comprobar que es tu Tonatiuh ([cómo](docs/es/usuario.md#2-el-aviso-del-navegador-y-la-huella)).
2. Escribe el código de un uso. Elige idioma, crea tu cuenta de administrador y tu PIN. Listo.

¿Perdiste el código? En el servidor, `sudo tonatiuh status` lo vuelve a mostrar. Sirve una sola vez y vence a las 24 horas: nadie más en tu Wi-Fi puede quedarse con el panel sin él.

### El día a día

| Para… | Escribe |
|---|---|
| Ver si todo está bien (y el código de un uso) | `sudo tonatiuh status` |
| Ver qué pasó con un servicio | `sudo tonatiuh logs <servicio>` |
| Levantar todo otra vez | `sudo tonatiuh recover` |
| Guardar un respaldo completo | `sudo tonatiuh backup` |
| Actualizar a una versión nueva | `sudo tonatiuh update <carpeta del paquete nuevo>` (comprueba la firma del paquete; la CLI de la 0.4.0 no: desde la 0.4.0, usa `get.sh`) |
| Crear otro administrador si perdiste el acceso | `sudo tonatiuh create-admin <usuario>` |

### Desinstalar

```bash
sudo tonatiuh uninstall
```

Muestra lo que va a deshacer y pide confirmación. Quita exactamente lo que la instalación anotó y nada que ya tuvieras; si el motor lo puso Tonatiuh y no tiene nada tuyo, también se va, y la red queda como estaba, sin reiniciar. Tus datos se quedan en `/opt/tonatiuh`; para borrarlos también:

```bash
sudo tonatiuh uninstall --delete-data
```

## Documentación

| Español | English | Qué trae |
|---|---|---|
| [Manual de uso](docs/es/usuario.md) | [User guide](docs/user.md) | Cada pantalla, con capturas. |
| [Aparatos que Tonatiuh lee](docs/es/devices/README.md) | [Supported devices](docs/devices/README.md) | Cada marca y familia que conoce «Agregar aparato», qué lee y hasta dónde se probó, con una guía para cada una. |
| [Tutoriales](docs/es/tutorials/README.md) | [Tutorials](docs/tutorials/README.md) | Recorridos cortos, de «Agregar aparato» a ver datos. |
| [Manual de instalación](docs/es/instalacion.md) | [Installation guide](docs/installation.md) | Opciones, respaldos, actualizar, desinstalar y qué hacer si algo falla. |
| [Conectores](docs/es/conectores.md) | [Connectors](docs/connectors.md) | Qué aparatos lee y cómo agregar uno nuevo. |
| [Agentes](docs/es/agentes.md) | [Agents](docs/agents.md) | Para que tus computadoras le cuenten a Tonatiuh cómo están. |

## Estado

**0.5, beta pública.** Cada versión se prueba instalando, usando, reiniciando y desinstalando en todas las combinaciones de la tabla de arriba antes de publicarse. Lo nuevo de cada versión está en [`release/release-notes.json`](release/release-notes.json).

**Hoja de ruta:**

- **0.3:** imagen de SD para Raspberry Pi, en beta: la grabas, la conectas y listo.
- **0.4:** todo en inglés (el código, la API, el contrato, la orden `tonatiuh` y estos manuales), con la traducción al español; un catálogo de aparatos detrás de «Agregar aparato»; conectores de solo lectura para más routers, cortafuegos y controladoras Wi-Fi (OpenWrt, MikroTik, OPNsense, UniFi, Omada, FRITZ!Box y otros routers con TR-064, Netgear Nighthawk y Orbi, y switches por SNMP).
- **0.5 (esta):** instalar con un comando con `get.sh`, que comprueba la firma antes de instalar o actualizar; una imagen para Raspberry Pi, todavía en beta, que trae el motor de contenedores y arranca sin internet; los manuales como sitio web.
- **1.0:** la primera versión estable.

## Seguridad

Si encuentras una vulnerabilidad, **no la publiques en un issue abierto**: repórtala en privado con *Report a vulnerability* en la pestaña **Security** de este repositorio (GitHub Security Advisories). Si no puedes usarla, abre un issue con la etiqueta `security` que solo diga que hay algo que reportar, sin los detalles, y te contactamos. La política completa está en [SECURITY.es.md](SECURITY.es.md).

## Contribuir

Los issues y pull requests son bienvenidos: lee primero [CONTRIBUTING.es.md](CONTRIBUTING.es.md). Todos los que participan siguen el [Código de conducta](CODE_OF_CONDUCT.es.md).

## Licencia

[Apache-2.0](LICENSE).
