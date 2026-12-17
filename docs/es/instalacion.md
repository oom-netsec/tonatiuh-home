# Instalar Tonatiuh

*English: [../installation.md](../installation.md).*

Tonatiuh se instala con un comando en cualquier Linux de la lista de abajo, en una PC, un servidor o una Raspberry Pi. Corre en contenedores (Docker o Podman) y todo lo suyo vive en una sola carpeta, `/opt/tonatiuh`. Antes de tocar el equipo dice qué va a hacer y pide que confirmes, y todo lo que pone se puede deshacer.

El instalador y la orden `tonatiuh` hablan inglés; hablan español si tu `LANG` (o `LC_ALL`) empieza con `es`. Las órdenes y opciones (`install.sh`, `tonatiuh status`, `--yes`…) son las mismas en los dos idiomas. Desde la 0.4 están en inglés; los nombres en español de la 0.3 (`instalar.sh`, `tonatiuh estado`, `--si`…) siguen funcionando hasta la 1.0.

## Dónde funciona

| Distribución | amd64 | arm64 | Motor |
|---|---|---|---|
| Debian 12 y 13 | sí | sí | Docker |
| Ubuntu 24.04 y 26.04 LTS | sí | sí | Docker |
| Fedora 44 y 45 | sí | sí | Podman |
| AlmaLinux 9 y 10, Rocky Linux 10 | sí | sí | Podman |
| Arch Linux | sí | — | Docker |
| openSUSE Tumbleweed | sí | sí | Podman |
| Alpine (estable vigente, con OpenRC) | sí | sí | Docker |
| Raspberry Pi OS 64 bits (Bookworm y Trixie), Pi 4 y Pi 5 | — | sí | Docker |

Hace falta Docker 24 o más nuevo, o Podman 4.9 o más nuevo, con compose v2. Si no hay motor, el instalador ofrece instalarlo con el gestor de paquetes de tu distribución. En Debian 12 (y Raspberry Pi OS Bookworm), AlmaLinux y Rocky lo que trae la distribución no alcanza, así que ofrece agregar el repositorio oficial de Docker (download.docker.com). En los dos casos lo dice en el plan y lo anota para poder quitarlo.

En Arch, instalar el motor actualiza el sistema entero (`pacman -Syu`: Arch no admite otra cosa). Si eso trae un kernel nuevo, el motor no puede arrancar hasta reiniciar: el instalador se detiene ahí, te dice la orden exacta y la repites después de reiniciar; sigue desde donde se quedó. Si prefieres no seguir, `sudo sh tonatiuh uninstall` desde el paquete deshace lo hecho.

Para una casa, 1 GB de memoria libre y 2 GB de disco bastan. Los contenedores juntos usan como máximo 750 MB.

## Instalar

### Con un comando: get.sh

Baja `get.sh` de la página de [Releases](../../../releases/latest), léelo y córrelo:

```bash
less get.sh
```

```bash
sh get.sh
```

En orden, y deteniéndose en lo primero que no cuadre:

1. baja `SHA256SUMS` y `SHA256SUMS.sig` de una sola versión (la última, o la que diga `--version X.Y.Z`) y comprueba esa firma con la llave pública de las versiones que lleva escrita dentro (la misma que `release/signing/tonatiuh-release.pub`), cuya huella es `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`;
2. baja el `tonatiuh-<versión>.tar.gz` de esa versión y su `.sig`, y comprueba la suma del paquete contra `SHA256SUMS` y su firma;
3. lo descomprime en una carpeta temporal y corre su `install.sh --require-signature` con esa misma llave o, si Tonatiuh ya está instalado (la 0.3 y la 0.4 incluidas), el `tonatiuh update` del propio paquete: nunca instala encima de una instalación. La misma versión se deja como está, y nunca baja a una versión anterior: sobre una instalación de ningún modo (`tonatiuh update` solo va hacia adelante), y sobre los datos que dejó una desinstalación solo con `--allow-downgrade`. En cualquier máquina, también en una nueva, no instala nada anterior a la versión con la que vino, salvo con `--allow-downgrade`. Una instalación que se cortó a la mitad se continúa.

Solo necesita root para el paso 3: como root simplemente corre; si no, muestra la orden con `sudo` y pregunta antes (con `--yes` no pregunta). Necesita `curl` (o el `wget` de GNU: el de BusyBox, como en Alpine, no puede quedarse en https, así que ahí instala antes curl: `apk add curl`), `ssh-keygen`, `sha256sum` y `tar`. No manda nada a ningún lado: solo baja de las Releases del proyecto, y borra lo que bajó al terminar. En una instalación nueva `--root DIR` y las [opciones](#opciones) de abajo pasan al instalador, salvo `--key` y `--require-signature`, que get.sh rechaza: siempre comprueba con su propia llave. De esas opciones una actualización solo toma `--yes` y `--root`, e ignora las demás. `sh get.sh --version 0.5.0` toma esa versión, pero nunca una anterior a lo que hay aquí: sobre una instalación de ningún modo (`tonatiuh update` solo va hacia adelante); sobre los datos que dejó una desinstalación, o en cualquier máquina por debajo de la versión con la que vino get.sh, solo con `--allow-downgrade`. `get.sh` también está en el `SHA256SUMS` firmado de la versión y tiene su propio `get.sh.sig`: para comprobarlo antes de correrlo, usa las dos líneas de `ssh-keygen` de [A mano](#a-mano) con `get.sh` en lugar del paquete.

Lo mismo sin leerlo antes, en una línea:

```bash
curl -fsSL https://github.com/oom-netsec/tonatiuh-home/releases/latest/download/get.sh | sh
```

### A mano

Para un equipo sin internet, o para comprobar cada paso tú. Descarga el paquete `tonatiuh-<versión>.tar.gz` y su suma, `tonatiuh-<versión>.tar.gz.sha256`, de la página de [Releases](../../../releases/latest). Comprueba que el paquete llegó completo y sin cambios (debe decir `OK`):

```bash
sha256sum -c tonatiuh-0.5.0.tar.gz.sha256
```

La suma prueba que el paquete está completo; la **firma** prueba que es nuestro. Descarga también `tonatiuh-0.5.0.tar.gz.sig` y compruébala con la llave pública de las versiones, [`release/signing/tonatiuh-release.pub`](../../release/signing/tonatiuh-release.pub) en este repositorio y en la página de Releases (`ssh-keygen -lf tonatiuh-release.pub` debe mostrar `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`; la comprobación debe decir `Good "tonatiuh-release" signature`):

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

Primero detecta tu distribución, la arquitectura, el motor, el sistema de arranque (systemd, OpenRC u otro), el cortafuegos y si hay avahi. Después muestra el plan, paso por paso, y pregunta «¿Sigo?». Si contestas que no, no toca nada.

Para ver solo el plan, sin tocar nada:

```bash
sudo ./0.5.0/install.sh --plan
```

Al terminar te da dos cosas:

- la dirección: `https://<IP de este equipo>` o `https://tonatiuh.local`;
- el **código de un uso** para el primer arranque. También lo repite `sudo tonatiuh status`.

### Opciones

| Opción | Qué hace |
|---|---|
| `--plan` | Solo muestra el plan. |
| `--require-signature` | Se detiene si no se puede comprobar la firma de la versión (`tonatiuh-<versión>.tar.gz.sig` junto al paquete, comprobada con la llave fijada o con `--key`). |
| `--key <ruta>` | Solo para un fork con su propia llave: comprueba con esa llave pública y avisa que no es la de Tonatiuh. Nunca para saltarse un error de firma. |
| `--allow-downgrade` | Sobre los datos que dejó una desinstalación, instala aunque la versión sea anterior a la de esos datos. Sin ella se detiene: los datos de una versión más nueva quizá no los lea una anterior. |
| `--yes` | Contesta que sí a todo, salvo al cortafuegos, que nunca se impone, y a instalar un motor, que necesita `--install-engine`. |
| `--install-engine` | Si no hay motor, lo instala sin preguntar. |
| `--firewall yes\|no` | Abre (o no) los puertos de Tonatiuh en el cortafuegos que detecte. |
| `--limit yes\|no` | En un equipo con IP pública, deja (o no) que solo las redes privadas lleguen a 5514/udp, 8555 y 8883. |
| `--avahi yes\|no` | Anuncia (o no) `tonatiuh.local` con avahi, si lo hay. |
| `--https-port N`, `--http-port N` | Usa otros puertos si el 443 o el 80 ya están ocupados. |
| `--mqtt-port N`, `--agents-mqtt-port N`, `--syslog-port N`, `--webrtc-port N` | Lo mismo para 1883, 8883, 5514/udp y 8555 (tcp y udp). |
| `--root DIR` | Instala en otra carpeta en vez de `/opt/tonatiuh`: una ruta absoluta propia (letras sin acento, números y `/ . _ -`), de root y que solo root pueda escribir; nunca `/` ni una carpeta del sistema. |

### Si un puerto está ocupado

Antes de tocar nada, el instalador revisa todos los puertos que usa Tonatiuh: 443 y 80, 1883 y 8883 (MQTT), 5514/udp (syslog) y 8555 (video). Si alguno está ocupado (es común tener otro Mosquitto en 1883), lo dice, propone uno libre y no instala. Por ejemplo:

```bash
sudo ./0.5.0/install.sh --https-port 8443 --http-port 8080
```

La dirección queda como `https://<IP>:8443`.

### Cortafuegos

Si el equipo tiene un cortafuegos activo (firewalld, ufw, una cadena de nftables que descarta la entrada, o iptables, en ese orden), el instalador **ofrece** abrir los puertos de Tonatiuh y te muestra cuáles: 443 y 80, y 5353/udp cuando Tonatiuh anuncia `tonatiuh.local` por su cuenta. Solo lo hace si dices que sí, y anota cada regla para quitarla al desinstalar. Un puerto que ya estaba abierto se queda abierto. Aunque no abras nada, el panel web solo atiende a direcciones de redes privadas (tu LAN y tu VPN).

El MQTT en claro (1883) solo se publica en el propio equipo. **En un equipo con IP pública** (un servidor en internet, no una LAN de casa), syslog (5514/udp), el video (8555) y el MQTT de los agentes (8883) quedarían abiertos a internet: Docker y Podman los publican por fuera de ufw y firewalld. El instalador nota la IP pública y ofrece `--limit yes`, que deja llegar a esos puertos solo a las redes privadas, por IPv4 e IPv6, con Docker o con Podman (reglas en la tabla `raw` de iptables e ip6tables, antes que las del motor, que se vuelven a poner en cada arranque).

### tonatiuh.local

Si tu equipo tiene avahi, el instalador registra ahí el nombre `tonatiuh.local`. Si no lo tiene, lo anuncia el propio Tonatiuh.

## Raspberry Pi: grabar la imagen

En una Raspberry Pi 4 o 5 no hace falta terminal: hay una imagen lista, basada en Raspberry Pi OS Lite de 64 bits (Trixie), que ya trae Tonatiuh y el motor de contenedores, con las imágenes de Tonatiuh cargadas. En el primer arranque se instala sola, **sin internet**. La Pi solo necesita una dirección en tu red (por el Wi-Fi o el cable que configures en Raspberry Pi Imager), de tu router o de cualquier servidor DHCP. Sin router (una red con DHCP pero sin puerta de enlace), usa la dirección propia de la Pi en esa red, y la nota de la tarjeta la da y lo dice. Una red sin ningún DHCP no alcanza: la instalación se detiene y la nota dice por qué.

> **Beta:** la cadena de arranque propia de la Raspberry Pi (su firmware, su kernel, el crecer la tarjeta) no se ha probado en una tarjeta para la 0.5. Lo que sí se prueba: el motor y las imágenes de Tonatiuh dentro de ella, `check.sh` sobre la imagen real, y esto: la imagen de cada versión arranca en una VM arm64 sin salida a internet, una vez en una red con router y otra en una sin router, y termina su primer arranque al primer intento: la nota trae el código de un uso, la página de inicio responde y no se bajó nada. Esa VM corre el sistema propio de la imagen con un kernel arm64 de Debian: la cadena de arranque propia de la Pi (su firmware, su kernel, el crecer la tarjeta) no entra en esa prueba. Si algo falla, el [método normal](#instalar) funciona igual en la Pi.

**El reloj:** sin internet la Pi no tiene servidor de hora, así que su reloj puede ir atrasado (empieza en la hora en que se armó la imagen o en la de su último apagado). Los certificados de Tonatiuh están hechos para eso: un navegador con la hora correcta los sigue aceptando con el reloj de la Pi hasta 132 días atrasado. Cuando el reloj no se puso, la nota de la tarjeta lo dice: si alguna vez el navegador dice que el certificado venció, conecta la Pi a internet una vez y se pone la hora.

1. **Baja la imagen y su suma** de la página de Releases: `tonatiuh-0.5.0-raspberrypi-arm64.img.xz` y `tonatiuh-0.5.0-raspberrypi-arm64.img.xz.sha256`. Comprueba que llegó completa (debe decir `OK`):

   ```bash
   sha256sum -c tonatiuh-0.5.0-raspberrypi-arm64.img.xz.sha256
   ```

   En Windows: `certutil -hashfile tonatiuh-0.5.0-raspberrypi-arm64.img.xz SHA256`, y compara el resultado con el del archivo `.sha256`.

2. **Grábala con Raspberry Pi Imager** (de raspberrypi.com/software):
   - *Dispositivo*: tu Raspberry Pi 4 o 5.
   - *Sistema operativo*: baja hasta **Usar personalizada** (*Use custom*) y elige el `.img.xz`. No hace falta descomprimirlo.
   - *Almacenamiento*: tu tarjeta. Todo lo que tenga se borra.
   - Cuando pregunte si quieres **personalizar el sistema**, di que sí y pon:
     - un **usuario y contraseña** (la imagen no trae ninguno);
     - tu **Wi-Fi** (nombre, contraseña y país), si la Pi no va por cable: el primer arranque necesita una red, no internet;
     - **SSH** encendido, si quieres entrar por terminal (opcional).

3. **Pon la tarjeta en la Pi y préndela.** El primer arranque tarda unos minutos: agranda la tarjeta, instala Tonatiuh con el motor y las imágenes que ya trae la tarjeta, y lo arranca.

4. **Abre `https://tonatiuh.local`** desde cualquier computadora o teléfono de tu red. Si no abre, usa la IP de la Pi (la ves en tu módem).

5. **El código de un uso y la huella** quedan en la tarjeta, en el archivo `tonatiuh-first-run.txt` de la partición de arranque (la que tu computadora ve como `bootfs`). Para leerlo:
   - con SSH: `cat /boot/firmware/tonatiuh-first-run.txt`; cuando la instalación termina, también `sudo tonatiuh status` (antes esa orden todavía no existe: el avance está en `systemctl status tonatiuh-first-run`);
   - sin terminal: apaga la Pi (desconéctala cuando el LED verde deje de parpadear), pon la tarjeta en tu computadora y abre ese archivo.

   Con el código, el asistente sigue igual que en la sección siguiente. Cuando lo terminas, la nota dice «ya se usó» y ya no trae el código. Si la instalación falló, ese mismo archivo dice por qué; la Pi lo vuelve a intentar sola cada 30 segundos.

## Primer arranque

Abre la dirección en el navegador. La primera vez avisa que el certificado no es de confianza: Tonatiuh crea su propia autoridad (CA) local en cada instalación. Puedes seguir o [instalar la CA](#instalar-la-ca), que se descarga de `http://<IP>/ca.crt`. Su huella aparece al final del asistente para que compruebes que es la tuya.

El asistente pide:

1. el código de un uso (vence a las 24 horas; tras 5 intentos fallidos se bloquea 15 minutos);
2. el idioma (español o inglés);
3. la cuenta de administrador (la contraseña, de 12 caracteres o más);
4. el PIN de 6 a 8 dígitos, que se pide para cualquier escritura (bloquear un equipo, mover un puerto);
5. si medir la velocidad de internet: sale a speed.cloudflare.com y viene encendida;
6. el nombre de tu proveedor de internet y de tu casa (opcionales).

Al terminar, el asistente deja de existir. Lo primero que ves es «En tu red»: lo que Tonatiuh encontró en tu red (IP, MAC, fabricante, cuándo lo vio por última vez). Desde ahí apruebas los equipos uno por uno o con «Aprobar todos». Para agregar tu router, tus switches, tus puntos de acceso y lo demás con «Agregar aparato», mira [Aparatos que Tonatiuh lee](devices/README.md) (cada marca y familia, hasta dónde se probó cada una y una guía para cada una) y los [tutoriales](tutorials/README.md).

### Instalar la CA

Es opcional: solo quita el aviso del navegador, y Tonatiuh funciona igual sin ella. Instálala solo en tus propios aparatos.

1. **Descárgala** de `http://<IP>/ca.crt` o `http://tonatiuh.local/ca.crt` (si instalaste con `--http-port`, agrega `:<ese puerto>`). Se guarda como `tonatiuh-ca.crt`. Esa página no va cifrada, así que revisa el archivo antes de confiar en él.
2. **Revisa su huella.** Debe ser la huella SHA-256 que mostró el asistente al final (los mismos dígitos; no importan los dos puntos ni las mayúsculas). Si es distinta, detente y no la instales.
   - Linux y macOS: `openssl x509 -in tonatiuh-ca.crt -noout -fingerprint -sha256`
   - Windows: `certutil -dump tonatiuh-ca.crt`, el renglón `Cert Hash(sha256)`.
3. **Instálala** en cada aparato. Los nombres de los menús cambian un poco entre versiones (aquí van en inglés):
   - **Windows:** doble clic en `tonatiuh-ca.crt` → *Install Certificate* → *Current User* → *Place all certificates in the following store* → *Browse* → *Trusted Root Certification Authorities* → *Finish*, y di que sí al aviso. Edge y Chrome la usan.
   - **macOS:** doble clic en `tonatiuh-ca.crt`; entra al llavero *login* de Acceso a Llaveros (Keychain Access). Abre ahí el certificado (su nombre empieza con «Tonatiuh»), despliega *Trust* y pon *When using this certificate* en *Always Trust*; ciérralo y escribe tu contraseña. Safari y Chrome la usan.
   - **Linux:** en Debian, Ubuntu y Raspberry Pi OS, `sudo cp tonatiuh-ca.crt /usr/local/share/ca-certificates/` y luego `sudo update-ca-certificates`; en Fedora, AlmaLinux y Rocky, `sudo cp tonatiuh-ca.crt /etc/pki/ca-trust/source/anchors/` y luego `sudo update-ca-trust`.
   - **Firefox** (en cualquier sistema) puede llevar su propia lista: si sigue avisando, *Settings* → *Privacy & Security* → *Certificates* → *View Certificates* → *Authorities* → *Import*, elige `tonatiuh-ca.crt` y marca *Trust this CA to identify websites*.
   - **Android:** *Settings* → *Security* → *Encryption & credentials* → *Install a certificate* → *CA certificate*, y elige el archivo descargado (en algunos teléfonos está dentro de *More security settings*).
   - **iPhone y iPad:** abre `http://<IP>/instalar` en **Safari**; esa página te lleva paso por paso. En resumen: descarga el certificado y permítelo; Ajustes → *Perfil descargado* → Instalar (antes revisa la huella SHA-256 en «Más detalles»); luego Ajustes → General → Información → *Ajustes de confianza de los certificados* y activa «Tonatiuh».

Después de reinstalar, Tonatiuh tiene una CA nueva: quita la vieja e instala la nueva de la misma manera.

## La orden `tonatiuh`

| Orden | Qué hace |
|---|---|
| `sudo tonatiuh status` | Versión, estado de cada servicio y, si sigue pendiente, el código de un uso. |
| `sudo tonatiuh logs [servicio]` | Los últimos renglones del registro. |
| `sudo tonatiuh recover` | Levanta todo otra vez y espera a que esté sano. Si editaste `IP_LAN`, `TZ` o `LAN_NETWORK` en `/opt/tonatiuh/tonatiuh.env`, antes los lleva a la configuración. |
| `sudo tonatiuh backup` | Copia todo lo necesario para restaurar (datos, credenciales, PIN, certificados, ajustes y configuración) en `/opt/tonatiuh/backups`, solo legible por root. Pausa todos los servicios unos segundos (y los vuelve a levantar aunque aprietes Ctrl-C). Con destinatarios age (abajo), sale cifrado. |
| `sudo tonatiuh archive` | Pide al núcleo su copia cifrada ahora, sin esperar al día 1 o al 15: en un minuto o dos queda en `/opt/tonatiuh/archives/<AAAAMMDD-HHMMSS>.tar.gz.age`. Necesita destinatarios age en `config/core.json` (`archives.recipients`); sin ellos no hay copias, nunca en claro. |
| `sudo tonatiuh update <carpeta del paquete nuevo>` | Carga las imágenes nuevas, cambia el compose y la CLI, y reinicia. Los datos se quedan. Antes comprueba la carpeta contra su `SHA256SUMS` y, si la firma de la versión (`tonatiuh-<versión>.tar.gz.sig`) está junto a la carpeta, esa firma con la llave fijada; `--require-signature` se detiene sin ella. La CLI de la 0.4.0 no lo comprueba: desde la 0.4.0, usa `get.sh`, o comprueba antes la firma a mano (arriba). Si la nueva no arranca, vuelve a la que tenías; nunca baja a una versión anterior. También reescribe la unidad de arranque y la configuración de `config/`; un archivo que editaste se queda, con el nuevo al lado como `<nombre>.json.new`. Desde la 0.3, mira [Actualizar desde la 0.3](#actualizar-desde-la-03). |
| `sudo tonatiuh create-admin <usuario>` | Crea otro administrador si perdiste el acceso (pide la contraseña). |
| `sudo tonatiuh uninstall [--delete-data]` | Deshace la instalación (abajo). |

Las **copias cifradas** (días 1 y 15, seis meses) las hace el propio Tonatiuh en `/opt/tonatiuh/archives`, solo si le das una o más llaves públicas de [age](https://age-encryption.org) en `archives.recipients` de `/opt/tonatiuh/config/core.json`. Sin llaves no copia nada: nunca guarda una copia sin cifrar. Los días se cambian con `archives.days` (por ejemplo `[1, 8, 15, 22]`), y una copia se pide en cualquier momento dejando un archivo `request` junto a las copias (`sudo tonatiuh archive` hace lo mismo):

```bash
sudo touch /opt/tonatiuh/archives/request
```

En menos de un minuto aparece la copia (con la hora en su nombre) y el archivo `request` se borra. Las copias de más de seis meses se podan, solo cuando la hora del equipo es de fiar.

Qué lleva cada uno:
- `tonatiuh backup` lleva todo, también el almacén del recolector: las contraseñas de las cámaras y los secretos de los aparatos agregados, cifrados, junto con su llave (`connector-secrets.key`). Por eso restaura completo.
- Las copias cifradas de los días 1 y 15 las hace el núcleo, que no puede leer el almacén: llevan las bases, los ajustes, los bloques de los aparatos (`connectors.json`, sin secretos), los respaldos de configuración del switch (`backups/`) y los fondos de los pisos (`backgrounds/`). Esas dos carpetas van en `data` al restaurar. Si restauras desde una de ellas, vuelve a escribir las contraseñas de los aparatos y de las cámaras.

Los secretos de los aparatos se guardan cifrados, con su llave en otro archivo del mismo almacén. Eso protege una copia del almacén que no lleve la llave; no protege de quien puede leer todo el disco. Cuida el respaldo como cuidarías esas contraseñas.

## Actualizar desde la 0.3

Desde la 0.4 las carpetas y archivos de `/opt/tonatiuh`, la configuración y las bases de datos tienen nombres en inglés, así que actualizar
desde la 0.3.x hace más que de costumbre, y con cuidado. `get.sh` lo hace solo; a mano, corre la CLI del paquete nuevo:

```bash
sudo sh ./0.5.0/tonatiuh update ./0.5.0
```

(La orden de la 0.3, `sudo tonatiuh actualizar ./0.5.0`, hace lo mismo: le pasa la tarea a la nueva.) En orden:

1. comprueba que hay disco para una copia completa de `/opt/tonatiuh` (si no lo hay, no toca nada);
2. carga las imágenes de la versión nueva, detiene la 0.3 y copia `/opt/tonatiuh` entera, al lado, como `/opt/tonatiuh.<versión 0.3>-backup-<fecha>`;
3. migra los datos, los ajustes, los secretos y las dos bases (la migración del propio núcleo, desde la imagen nueva, sin
   red) y renombra sus propios archivos (`install.json`, `tonatiuh.env`…);
4. arranca la versión nueva y espera a que todos los servicios estén sanos.

Si algo falla en los pasos 3 o 4, vuelve a la 0.3 **con sus datos**: aparta el árbol migrado a medias (y te dice dónde), pone
la copia en su lugar y arranca la 0.3 otra vez. Tus datos nunca quedan a medias.

Al terminar te dice dónde quedó la copia. Guárdala hasta que la versión nueva te convenza y luego bórrala con la orden que te da. Un
respaldo hecho con `tonatiuh respaldar` en la 0.3 es un árbol de la 0.3: restáuralo sobre la 0.3 (abajo) y luego actualiza.
Si desinstalaste la 0.3 y conservaste sus datos, una versión más nueva no instala encima de esos datos (el instalador se detiene y lo dice): instala otra vez la 0.3.1 sobre ellos, con el `instalar.sh` de su propio paquete de la Release v0.3.1, y luego actualiza.

## Restaurar un respaldo

Todavía no hay una orden para restaurar; se hace a mano, con la misma versión instalada:

```bash
sudo systemctl stop tonatiuh
```

Si el respaldo está cifrado (`.tar.gz.age`), descífralo primero con tu llave privada de age, en tu equipo:

```bash
age -d -i tu-llave.txt tonatiuh-AAAAMMDD-HHMMSS.tar.gz.age > tonatiuh-AAAAMMDD-HHMMSS.tar.gz
```

Después, en el equipo de Tonatiuh, reemplaza las carpetas con las del respaldo y vuelve a arrancar:

```bash
sudo tar -xzf tonatiuh-AAAAMMDD-HHMMSS.tar.gz -C /opt/tonatiuh
```

```bash
sudo tonatiuh recover
```

El respaldo conserva dueños y permisos de cada carpeta. Si restauras en otro equipo, primero instala ahí la misma versión.

## Desinstalar

```bash
sudo tonatiuh uninstall
```

Muestra lo que va a deshacer y pide confirmación. Deshace exactamente lo que la instalación anotó en `/opt/tonatiuh/install.json`, al revés: contenedores, imágenes, la unidad de arranque, las reglas del cortafuegos, el anuncio de avahi, la configuración y, si los instaló Tonatiuh, el motor y las dependencias que trajo (solo las que ya nada más usa). El motor solo se va si no tiene nada más: si encuentra contenedores, imágenes o volúmenes que no son de Tonatiuh, o si el motor no contesta, lo deja y te dice por qué. No toca nada que ya estuviera antes. Si la instalación se cortó a la mitad, deshace solo lo que alcanzó a hacer.

Los datos se quedan en `/opt/tonatiuh` y una instalación nueva los vuelve a usar. Para borrarlos también:

```bash
sudo tonatiuh uninstall --delete-data
```

Esta vez pide que escribas «borrar datos» (o «delete data») para confirmarlo.

Si Tonatiuh instaló el motor y este se va, también se van su grupo `docker` (si no existía antes), su interfaz `docker0` y las reglas que puso Docker (sus cadenas, los saltos a ellas, su MASQUERADE y sus reglas de `docker0` en FORWARD, solo con la forma exacta que él usa), y la política de FORWARD vuelve a la de antes de instalar si sigue en DROP: no hace falta reiniciar. La cadena `DOCKER-USER` se va solo si tiene lo que puso Docker; con cualquier regla tuya se queda entera, igual que cualquier regla tuya aunque se parezca o nombre `docker0`.

## Dónde vive todo

Todo está en `/opt/tonatiuh`. Fuera de ahí solo quedan la orden `/usr/local/bin/tonatiuh`, la unidad de arranque (`/etc/systemd/system/tonatiuh.service` o `/etc/init.d/tonatiuh`) y, si dijiste que sí, el anuncio de avahi y las reglas del cortafuegos. Todo eso está anotado en el manifiesto.

| Carpeta | Qué guarda |
|---|---|
| `data`, `anchor` | Las bases de datos y el ancla de la bitácora. |
| `settings`, `store` | Lo contestado en el primer arranque y los bloques de los aparatos; los secretos cifrados del recolector. |
| `config`, `compose`, `tonatiuh.env` | La configuración que escribió el instalador. |
| `secrets` | Las llaves entre servicios y las credenciales de los aparatos, cada servicio en su carpeta. |
| `agents`, `mqtt` | Los usuarios MQTT de los agentes; la CA y el certificado de su broker. |
| `edge`, `executor`, `pin` | Los certificados de la entrada web y su CA local, el diario del ejecutor y el PIN. |
| `archives`, `backups` | Las copias cifradas y los respaldos de `tonatiuh backup`. |

En Fedora, AlmaLinux y Rocky (SELinux activo), las carpetas se montan con la etiqueta que SELinux necesita; no hay que desactivarlo.

## Límites conocidos

- **La autoridad de certificados propia de la entrada web dura 3600 días.** La entrada de cada instalación crea su CA local en su primer arranque; la raíz de esa CA dura 3600 días (unos 9,9 años), y el Caddy que trae Tonatiuh no la renueva. Caddy se niega a arrancar cuando a esa raíz no le quedan más que los 800 días de su intermedio, así que la entrada deja de arrancar unos 7,7 años después del primer arranque. Volver a crear la CA (una raíz nueva, y aceptar de nuevo su huella en el navegador) está previsto como una orden de `tonatiuh` antes de esa fecha; todavía no hay un paso soportado para hacerlo.

## Si algo falla

- `sudo tonatiuh status` dice qué servicio no está sano.
- `sudo tonatiuh logs <servicio>` dice por qué.
- `sudo tonatiuh recover` vuelve a levantar todo.
- Si el instalador dice que **el espejo de tu distro falló**, es el servidor de paquetes de tu distribución (a veces está a medio actualizar): ya lo intentó 3 veces. Espera unos minutos y repite la misma orden; si falló antes de tocar nada lo dice, y si no, sigue desde donde se quedó.
- Si cambiaste de red y el equipo tiene otra IP, vuelve a correr el instalador del mismo paquete: reescribe la configuración y conserva los datos.
- En Podman, arranca y detén Tonatiuh con `tonatiuh` o su servicio (`sudo systemctl restart tonatiuh`), no con `podman compose … down` y `up` a mano. El motivo: Podman deja un archivo por red en `/run/sysctl.d` después de `down`, y en el siguiente `up` el «sin reenvío» de una red interna puede caer en la red por la que se llega al panel. Si el panel dejó de contestar después de un `down`/`up` a mano y `tonatiuh status` dice que todo está sano, reinicia el equipo, o corre `sudo podman compose --env-file /opt/tonatiuh/tonatiuh.env -f /opt/tonatiuh/compose/compose.yml down` y luego `sudo tonatiuh recover`, que limpia esos archivos antes de arrancar.
