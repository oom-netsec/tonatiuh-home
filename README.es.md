<p align="center">
  <img src="brand/tonatiuh-horizontal-gold.svg" alt="Tonatiuh" width="420">
</p>

<p align="center">
  <b>Panel de red para tu casa: ve qué hay en tu red y cómo va tu internet, sin configurar nada.</b>
</p>

<p align="center">
  <a href="#instalar">Instalar</a> ·
  <a href="https://oom-netsec.github.io/tonatiuh-home/">Sitio de los manuales</a> ·
  <a href="docs/es/usuario.md">Manual de uso</a> ·
  <a href="docs/es/instalacion.md">Manual de instalación</a> ·
  <a href="docs/es/devices/README.md">Aparatos</a> ·
  <a href="README.md"><b>English</b></a>
</p>

<p align="center">
  <a href="../../releases/latest"><img src="docs/img/badges/release.svg" alt="Versión 0.5.0"></a>
  <a href="LICENSE"><img src="docs/img/badges/license.svg" alt="Licencia: Apache-2.0"></a>
  <a href="https://oom-netsec.github.io/tonatiuh-home/"><img src="docs/img/badges/docs.svg" alt="Manuales: sitio web"></a>
</p>

<p align="center">
  <img src="docs/es/img/home.png" alt="La portada de Tonatiuh: la casa, lo que pide atención y el internet ahora mismo" width="820">
</p>

Tonatiuh es una página que abres en el navegador de tu computadora, tableta o teléfono. Corre en **tu** equipo (una PC vieja, un servidor o una Raspberry Pi), sin nubes ni cuentas de nadie. Nada de tu red sale de tu casa; solo la prueba de velocidad y la de internet salen, y la de velocidad la decides tú en el primer arranque.

## Para quién es

Para quien tiene un homelab, para quien hospeda sus propios servicios y para quien es «el de sistemas» de la red de su casa: cualquiera que quiera ver toda la red de la casa en una pantalla, sin un NMS empresarial ni un servicio en la nube.

## Qué hace

- **«En tu red», sin configurar nada.** Desde el primer minuto ves cada aparato conectado a tu casa: su dirección, su fabricante, si está en línea ahora y cuándo se vio por última vez. Lo nuevo entra a tu inventario solo cuando tú lo apruebas.
- **La salud de tu internet y de tu router.** Latencia, pérdida y velocidad; si el router se cae, te avisa. Un informe de cuánto tiempo estuviste sin internet y **de quién fue la culpa** (del proveedor o de tu casa), listo para imprimir y reclamar.
- **Tu router, cortafuegos, controladora Wi-Fi y switches, solo lectura.** OpenWrt, MikroTik RouterOS, OPNsense, UniFi Network, Omada, FRITZ!Box y otros routers con TR-064, Netgear Nighthawk y Orbi, y switches por SNMP, cada uno con un usuario de solo lectura donde el aparato lo tiene. Cada entrada de [Aparatos que Tonatiuh lee](docs/es/devices/README.md) dice hasta dónde se probó.
- **Tus cámaras ONVIF y RTSP** en una sola pantalla, con el video apagado hasta que lo pides para cuidar tu red.
- **«Agregar aparato», con *Probar conexión*.** Para técnicos: switches y Wi-Fi Cisco, TP-Link, impresoras 3D Bambu, impresoras por IPP y computadoras con su agente MQTT. Escribes sus datos, pruebas que lee bien y lo guardas; se pone a trabajar al instante, sin reiniciar nada.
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

```bash
curl -fsSLO https://github.com/oom-netsec/tonatiuh-home/releases/latest/download/get.sh && less get.sh && sh get.sh
```

En Alpine, instala antes curl: `apk add curl` (el `wget` de BusyBox no puede quedarse en https).

`get.sh` comprueba el `SHA256SUMS` firmado de la versión con la llave de las versiones que lleva fijada dentro (huella `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`), luego la suma y la firma del paquete, y se detiene en lo primero que no cuadre. Después corre el instalador, que muestra su plan y pregunta antes de tocar nada.

Instalar a mano, sin internet, o comprobar cada firma tú: [A mano](docs/es/instalacion.md#a-mano). Todas las opciones: el [manual de instalación](docs/es/instalacion.md).

**¿Ya tienes la 0.3 o la 0.4?** No reinstales: `get.sh` la actualiza (o, a mano, `tonatiuh update` con el paquete nuevo), y vuelve sola a la versión que tenías si algo falla. Desde la 0.3 además pasa tus datos a los nombres en inglés: mira [Actualizar desde la 0.3](docs/es/instalacion.md#actualizar-desde-la-03).

### Raspberry Pi: la imagen lista

¿Tienes una Raspberry Pi 4 o 5? Graba `tonatiuh-0.5.0-raspberrypi-arm64.img.xz` de [Releases](../../releases/latest) con Raspberry Pi Imager (*Usar personalizada*, con tu usuario y tu Wi-Fi) y prende la Pi: se instala sola, sin internet, y deja el código de un uso en la tarjeta, en `tonatiuh-first-run.txt`. Luego abre `https://tonatiuh.local`.
**Beta:** su primer arranque se prueba en una VM arm64, pero la cadena de arranque propia de la Pi no se ha probado en una tarjeta para la 0.5. Paso por paso: [grabar la imagen](docs/es/instalacion.md#raspberry-pi-grabar-la-imagen).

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

Todo esto, como sitio web: [el sitio de los manuales](https://oom-netsec.github.io/tonatiuh-home/).

## Estado

**0.5, beta pública.** Antes de publicarse, cada versión se instala, se usa, se reinicia y se desinstala en máquinas virtuales en todas las combinaciones de la tabla de arriba salvo la fila de Raspberry Pi, cuya imagen se prueba como dice su nota de beta. Lo nuevo de cada una: las [notas de versión](release/release-notes.json) y la página de [Releases](../../releases).

**Siguiente:** la 1.0, la primera versión estable. La imagen para Raspberry Pi sigue en beta hasta que su propia cadena de arranque se pruebe en una tarjeta real.

## Seguridad

Si encuentras una vulnerabilidad, **no la publiques en un issue abierto**: repórtala en privado con *Report a vulnerability* en la pestaña **Security** de este repositorio (GitHub Security Advisories). Si no puedes usarla, abre un issue con la etiqueta `security` que solo diga que hay algo que reportar, sin los detalles, y te contactamos. La política completa está en [SECURITY.es.md](SECURITY.es.md).

## Contribuir

Los issues y pull requests son bienvenidos: lee primero [CONTRIBUTING.es.md](CONTRIBUTING.es.md). Todos los que participan siguen el [Código de conducta](CODE_OF_CONDUCT.es.md).

## Licencia

[Apache-2.0](LICENSE).
