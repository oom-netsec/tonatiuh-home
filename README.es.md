<p align="center">
  <img src="marca/tonatiuh-horizontal-oro.svg" alt="Tonatiuh" width="420">
</p>

<p align="center">
  <b>Panel de red para tu casa: ve qué hay en tu red y cómo va tu internet, sin configurar nada.</b>
</p>

<p align="center">
  <a href="#instalar">Instalar</a> ·
  <a href="docs/es/usuario.md">Manual de uso</a> ·
  <a href="docs/es/instalacion.md">Manual de instalación</a> ·
  <a href="README.md"><b>English</b></a>
</p>

<p align="center">
  <img src="docs/img/home.png" alt="La portada de Tonatiuh: la casa, lo que pide atención y el internet ahora mismo" width="820">
</p>

Tonatiuh es una página que abres en el navegador de tu computadora, tableta o teléfono. Corre en **tu** equipo (una PC vieja, un servidor o una Raspberry Pi), sin nubes ni cuentas de nadie. Nada de tu red sale de tu casa; solo la prueba de velocidad y la de internet salen, y la de velocidad la decides tú en el primer arranque.

## Qué hace

- **«En tu red», sin configurar nada.** Desde el primer minuto ves cada aparato conectado a tu casa: su dirección, su fabricante, si está en línea ahora y cuándo se vio por última vez. Lo nuevo entra a tu inventario solo cuando tú lo apruebas.
- **La salud de tu internet y de tu router.** Latencia, pérdida y velocidad; si el router se cae, te avisa. Un informe de cuánto tiempo estuviste sin internet y **de quién fue la culpa** (del proveedor o de tu casa), listo para imprimir y reclamar.
- **Tus cámaras ONVIF y RTSP** en una sola pantalla, con el video apagado hasta que lo pides para cuidar tu red.
- **«Agregar aparato», con *Probar conexión*.** Para técnicos: switches y Wi-Fi Cisco, TP-Link, impresoras 3D Bambu, impresoras por IPP y computadoras con su agente MQTT. Escribes sus datos, pruebas que lee bien y lo guardas; se pone a trabajar al instante, sin reiniciar nada.
- **«Pared» con el plano de tu casa.** Sube tu propio plano y acomoda tus aparatos encima, piso por piso, para una pantalla fija en la pared.
- **Mirar nunca cambia nada.** Lo que sí cambia algo en un aparato (bloquear a alguien del Wi-Fi, apagar un puerto) pide un **PIN** y queda en la **bitácora**: quién, cuándo y qué pasó.

<p align="center">
  <img src="docs/es/capturas/en-tu-red.png" alt="La pantalla «En tu red»" width="820">
</p>

## Capturas

Todas las capturas usan datos de ejemplo inventados: direcciones IP y MAC de documentación (192.0.2.0/24) y una casa inventada. La interfaz se ve en inglés; también está en español.

| | |
|---|---|
| <img src="docs/img/devices.png" alt="La lista de equipos" width="400"> | <img src="docs/img/device.png" alt="La página de un equipo, con su lugar en el plano" width="400"> |
| **Equipos**: todo tu inventario, su estado, su dirección y dónde se conecta. | **Un equipo**: sus interfaces, cómo se vigila y su lugar en el plano. |
| <img src="docs/img/health.png" alt="La página de Salud: hallazgos, internet y el servidor" width="400"> | <img src="docs/img/wall.png" alt="La Pared: una pantalla fija con la casa y lo que pide atención" width="400"> |
| **Salud**: lo que conviene revisar, el internet y la máquina donde corre Tonatiuh. | **Pared**: una pantalla para la pared, con tu plano y lo que pide atención. |
| <img src="docs/img/first-start.png" alt="El asistente de primer arranque" width="400"> | <img src="docs/img/phone.png" alt="La portada en un teléfono" width="200"> |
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

Descarga `tonatiuh-0.3.1.tar.gz` y su suma, `tonatiuh-0.3.1.tar.gz.sha256`, de la página de [Releases](../../releases/latest). Comprueba que el paquete llegó completo y sin cambios (debe decir `OK`):

```bash
sha256sum -c tonatiuh-0.3.1.tar.gz.sha256
```

La suma prueba que el paquete está completo; la **firma** prueba que es nuestro. Descarga también `tonatiuh-0.3.1.tar.gz.sig` y compruébala con la llave pública de las versiones, [`release/signing/tonatiuh-release.pub`](release/signing/tonatiuh-release.pub) en este repositorio y en la página de Releases (debe decir `Good "tonatiuh-release" signature`):

```bash
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 tonatiuh-release.pub)" >firmantes
```

```bash
ssh-keygen -Y verify -f firmantes -I tonatiuh-release -n tonatiuh-release -s tonatiuh-0.3.1.tar.gz.sig <tonatiuh-0.3.1.tar.gz
```

Con el `.sig` y `tonatiuh-release.pub` (también en la página de Releases) junto al paquete, `instalar.sh` la comprueba solo; `--llave <ruta>` le da la llave desde otro lado, y con `--exigir-firma` se detiene si no se puede comprobar la firma.

Descomprímelo y corre el instalador como root:

```bash
tar xzf tonatiuh-0.3.1.tar.gz
```

```bash
sudo ./0.3.1/instalar.sh
```

Primero detecta tu sistema y te muestra **el plan, paso por paso**; luego pregunta «¿Sigo?». Si contestas que no, no toca nada. Para ver solo el plan:

```bash
sudo ./0.3.1/instalar.sh --plan
```

Todo lo suyo vive en `/opt/tonatiuh`, y anota cada cosa que pone para poder quitarla. Si el 80 o el 443 ya están ocupados, te lo dice antes y te propone otros (`--puerto-https 8443 --puerto-http 8080`). Todas las opciones están en el [manual de instalación](docs/es/instalacion.md).

### Raspberry Pi: la imagen lista

¿Tienes una Raspberry Pi 4 o 5? Baja `tonatiuh-0.3.1-raspberrypi-arm64.img.xz` de [Releases](../../releases/latest), grábala con **Raspberry Pi Imager** (*Usar personalizada*; pon ahí tu usuario, tu Wi-Fi y, si quieres, SSH) y prende la Pi. Se instala sola, sin terminal; necesita internet una vez, para bajar el motor. **Beta:** probada por partes (el contenido de la imagen y el primer arranque en una Pi real), todavía no grabada en una tarjeta de punta a punta. En unos minutos abres `https://tonatiuh.local`; el código de un uso queda en la tarjeta, en `tonatiuh-primer-arranque.txt` (o, por SSH, `cat /boot/firmware/tonatiuh-primer-arranque.txt`). Paso por paso: [grabar la imagen](docs/es/instalacion.md#raspberry-pi-grabar-la-imagen).

### El primer arranque

Al terminar, el instalador te da dos cosas: **la dirección** (`https://tonatiuh.local` o `https://<IP de tu equipo>`) y un **código de un uso** de 8 letras y números.

1. Abre la dirección en el navegador. La primera vez avisará que la conexión «no es privada»: es normal, el certificado lo hizo tu propio servidor. El asistente te da una **huella** para comprobar que es tu Tonatiuh ([cómo](docs/es/usuario.md#2-el-aviso-del-navegador-y-la-huella)).
2. Escribe el código de un uso. Elige idioma, crea tu cuenta de administrador y tu PIN. Listo.

¿Perdiste el código? En el servidor, `sudo tonatiuh estado` lo vuelve a mostrar. Sirve una sola vez y vence a las 24 horas: nadie más en tu Wi-Fi puede quedarse con el panel sin él.

### El día a día

| Para… | Escribe |
|---|---|
| Ver si todo está bien (y el código de un uso) | `sudo tonatiuh estado` |
| Ver qué pasó con un servicio | `sudo tonatiuh registro <servicio>` |
| Levantar todo otra vez | `sudo tonatiuh recuperar` |
| Guardar un respaldo completo | `sudo tonatiuh respaldar` |
| Actualizar a una versión nueva | `sudo tonatiuh actualizar <carpeta del paquete nuevo>` |
| Crear otro administrador si perdiste el acceso | `sudo tonatiuh crear-admin <usuario>` |

### Desinstalar

```bash
sudo tonatiuh desinstalar
```

Muestra lo que va a deshacer y pide confirmación. Quita exactamente lo que la instalación anotó y nada que ya tuvieras; si el motor lo puso Tonatiuh y no tiene nada tuyo, también se va, y la red queda como estaba, sin reiniciar. Tus datos se quedan en `/opt/tonatiuh`; para borrarlos también:

```bash
sudo tonatiuh desinstalar --borrar-datos
```

## Documentación

| Español | English | Qué trae |
|---|---|---|
| [Manual de uso](docs/es/usuario.md) | [User guide](docs/user.md) | Cada pantalla, con capturas. |
| [Manual de instalación](docs/es/instalacion.md) | [Installation guide](docs/installation.md) | Opciones, respaldos, actualizar, desinstalar y qué hacer si algo falla. |
| [Conectores](docs/es/conectores.md) | [Connectors](docs/connectors.md) | Qué aparatos lee y cómo agregar uno nuevo. |
| [Agentes](docs/es/agentes.md) | [Agents](docs/agents.md) | Para que tus computadoras le cuenten a Tonatiuh cómo están. |

## Estado

**0.3, beta pública; probado en 23 sistemas y en una Raspberry Pi real.** Cada versión se prueba instalando, usando, reiniciando y desinstalando en todas las combinaciones de la tabla de arriba antes de publicarse. Lo nuevo de cada versión está en [`release/release-notes.json`](release/release-notes.json).

**Hoja de ruta:**

- **0.3 (esta):** imagen de SD para Raspberry Pi, en beta: la grabas, la conectas y listo.
- **0.4:** el código mismo en inglés (identificadores, API y contrato), para que sea más fácil contribuir.
- **1.0:** la primera versión estable.

## Seguridad

Si encuentras una vulnerabilidad, **no la publiques en un issue abierto**: repórtala en privado con *Report a vulnerability* en la pestaña **Security** de este repositorio (GitHub Security Advisories). Si no puedes usarla, abre un issue con la etiqueta `security` que solo diga que hay algo que reportar, sin los detalles, y te contactamos. La política completa está en [SECURITY.es.md](SECURITY.es.md).

## Contribuir

Los issues y pull requests son bienvenidos: lee primero [CONTRIBUTING.es.md](CONTRIBUTING.es.md). Todos los que participan siguen el [Código de conducta](CODE_OF_CONDUCT.es.md).

## Licencia

[Apache-2.0](LICENSE).
