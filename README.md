<p align="center">
  <img src="marca/tonatiuh-horizontal-oro.svg" alt="Tonatiuh" width="420">
</p>

<p align="center">
  <b>A network dashboard for your home: see what's on your network and how your internet is doing, with nothing to configure.</b>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="docs/user.md">User guide</a> ·
  <a href="README.es.md"><b>Español</b></a>
</p>

<p align="center">
  <img src="docs/img/home.png" alt="Tonatiuh's home page: the house, what needs attention and the internet right now" width="820">
</p>

Tonatiuh is a web page you open in the browser of your computer, tablet or phone. It runs on **your** machine (an old PC, a server or a Raspberry Pi), with no cloud and no third-party accounts. Nothing about your network leaves your home; only the speed test and the internet check go out, and you decide on the speed test at first start.

## What it does

- **"On your network", with nothing to configure.** From the first minute you see every device connected at home: its address, its manufacturer, whether it is online now and when it was last seen. New devices join your inventory only when you approve them.
- **The health of your internet and your router.** Latency, loss and speed; if the router goes down, it tells you. A report of how long you were offline and **whose fault it was** (your ISP's or your home's), ready to print and send to your ISP.
- **Your ONVIF and RTSP cameras** on one screen, with video off until you ask for it, to spare your network.
- **"Add device", with *Test connection*.** For technicians: Cisco switches and Wi-Fi, TP-Link, Bambu 3D printers, IPP printers and computers with their MQTT agent. Enter its details, test that it reads, and save it; it starts working right away, with no restart.
- **"Wall" with your own floor plan.** Upload your floor plan and place your devices on it, floor by floor, for a screen on the wall.
- **Looking never changes anything.** Anything that does change a device (blocking someone from the Wi-Fi, turning a port off) asks for a **PIN** and goes into the **log**: who, when and what happened.

<p align="center">
  <img src="docs/screenshots/en-tu-red.png" alt="The &quot;On your network&quot; screen" width="820">
</p>

## Screenshots

All screenshots use made-up demo data: documentation IP addresses (192.0.2.0/24), documentation MAC addresses and an invented house.

| | |
|---|---|
| <img src="docs/img/devices.png" alt="The device list" width="400"> | <img src="docs/img/device.png" alt="A device's page, with its place on the floor plan" width="400"> |
| **Devices**: everything in your inventory, its status, address and where it connects. | **A device**: its interfaces, how it is watched and its place on the plan. |
| <img src="docs/img/health.png" alt="The Health page: findings, internet and the server" width="400"> | <img src="docs/img/wall.png" alt="The Wall: a fixed screen with the house and what needs attention" width="400"> |
| **Health**: what needs a look, the internet and the machine Tonatiuh runs on. | **Wall**: a screen for the wall, with your floor plan and what needs attention. |
| <img src="docs/img/first-start.png" alt="The first-start wizard" width="400"> | <img src="docs/img/phone.png" alt="The home page on a phone" width="200"> |
| **First start**: a one-time code, the language, your account and the PIN. | **On a phone**: the same panel, made for a small screen. |

## Where it runs

On any of these Linux distributions, in containers with **Docker or Podman** (if you have neither, the installer offers to set one up):

| Linux | PC (amd64) | ARM (arm64) | Engine |
|---|:-:|:-:|---|
| Debian 12 and 13 | ✅ | ✅ | Docker |
| Ubuntu 24.04 and 26.04 LTS | ✅ | ✅ | Docker |
| Fedora 44 and 45 | ✅ | ✅ | Podman |
| AlmaLinux 9 and 10, Rocky Linux 10 | ✅ | ✅ | Podman |
| Arch Linux | ✅ | — | Docker |
| openSUSE Tumbleweed | ✅ | ✅ | Podman |
| Alpine (current stable, with OpenRC) | ✅ | ✅ | Docker |
| Raspberry Pi OS 64-bit, on Raspberry Pi 4 and 5 | — | ✅ | Docker |

For a home, **1 GB of free memory and 2 GB of disk** are enough; everything together uses at most 750 MB of memory.

## Install

Download `tonatiuh-0.3.1.tar.gz` and its checksum, `tonatiuh-0.3.1.tar.gz.sha256`, from the [Releases](../../releases/latest) page. Check that the package arrived complete and unchanged (it should say `OK`):

```bash
sha256sum -c tonatiuh-0.3.1.tar.gz.sha256
```

The checksum proves the package is complete; the **signature** proves it is ours. Download also `tonatiuh-0.3.1.tar.gz.sig` and check it with the release public key, [`release/signing/tonatiuh-release.pub`](release/signing/tonatiuh-release.pub) in this repository and on the Releases page (it should say `Good "tonatiuh-release" signature`):

```bash
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 tonatiuh-release.pub)" >firmantes
```

```bash
ssh-keygen -Y verify -f firmantes -I tonatiuh-release -n tonatiuh-release -s tonatiuh-0.3.1.tar.gz.sig <tonatiuh-0.3.1.tar.gz
```

With the `.sig` and `tonatiuh-release.pub` (also on the Releases page) next to the package, `instalar.sh` checks it by itself; `--llave <path>` gives it the key from elsewhere, and `--exigir-firma` makes it stop if the signature cannot be checked.

Unpack it and run the installer as root:

```bash
tar xzf tonatiuh-0.3.1.tar.gz
```

```bash
sudo ./0.3.1/instalar.sh
```

It first detects your system and shows you **the plan, step by step**; then it asks before going on («¿Sigo?»). If you say no, it touches nothing. To see only the plan:

```bash
sudo ./0.3.1/instalar.sh --plan
```

Everything it installs lives in `/opt/tonatiuh`, and it records each thing it adds so it can remove it. If ports 80 or 443 are taken, it tells you beforehand and suggests others (`--puerto-https 8443 --puerto-http 8080`). The installer speaks Spanish for now; all its options are in the [installation guide](docs/installation.md).

### Raspberry Pi: the ready-made image

Got a Raspberry Pi 4 or 5? Download `tonatiuh-0.3.1-raspberrypi-arm64.img.xz` from [Releases](../../releases/latest), write it with **Raspberry Pi Imager** (*Use custom*; set your user, your Wi-Fi and, if you want, SSH there) and power the Pi on. It installs itself, with no terminal; it needs the internet once, to download the container engine. **Beta:** tested in parts (the image's contents and the first start on a real Pi), not yet written to a card end to end. In a few minutes you open `https://tonatiuh.local`; the one-time code is left on the card, in `tonatiuh-primer-arranque.txt` (or, over SSH, `cat /boot/firmware/tonatiuh-primer-arranque.txt`). Step by step: [writing the image](docs/installation.md#raspberry-pi-writing-the-image).

### First start

When it finishes, the installer gives you two things: **the address** (`https://tonatiuh.local` or `https://<your machine's IP>`) and an 8-character **one-time code**.

1. Open the address in your browser. The first time it will warn that the connection "is not private": that's expected, your own server made the certificate. The wizard gives you a **fingerprint** to check it is your Tonatiuh ([how](docs/user.md#2-the-browser-warning-and-the-fingerprint)).
2. Enter the one-time code. Pick a language, create your admin account and your PIN. Done.

Lost the code? On the server, `sudo tonatiuh estado` shows it again. It works only once and expires after 24 hours: nobody else on your Wi-Fi can take over the dashboard without it.

### Day to day

| To… | Run |
|---|---|
| Check that everything is fine (and see the one-time code) | `sudo tonatiuh estado` |
| See what happened to a service | `sudo tonatiuh registro <service>` |
| Bring everything back up | `sudo tonatiuh recuperar` |
| Save a full backup | `sudo tonatiuh respaldar` |
| Update to a new version | `sudo tonatiuh actualizar <new package folder>` |
| Create another admin if you lost access | `sudo tonatiuh crear-admin <user>` |

### Uninstall

```bash
sudo tonatiuh desinstalar
```

It shows what it will undo and asks for confirmation. It removes exactly what the installation recorded and nothing you already had; if Tonatiuh installed the container engine and it holds nothing of yours, the engine goes too, and the network is left as it was, with no reboot. Your data stays in `/opt/tonatiuh`; to delete it as well:

```bash
sudo tonatiuh desinstalar --borrar-datos
```

## Documentation

| | |
|---|---|
| [User guide](docs/user.md) | Every screen, with screenshots. |
| [Connectors](docs/connectors.md) | Which devices it reads and how to add a new one. |
| [Agents](docs/agents.md) | So your computers can tell Tonatiuh how they are doing. |
| [Installation guide](docs/installation.md) | Options, backups, updates, uninstalling, troubleshooting and the Raspberry Pi image. |

## Status

**0.3, public beta; tested on 23 systems and on a real Raspberry Pi.** Every release is tested by installing, using, rebooting and uninstalling on every combination in the table above before it ships. What's new in each release is in [`release/release-notes.json`](release/release-notes.json).

**Roadmap:**

- **0.3 (this one):** an SD card image for Raspberry Pi, in beta: flash it, plug it in, done.
- **0.4:** the code itself in English (identifiers, API and contract), to make contributing easier.
- **1.0:** the first stable release.

## Security

If you find a vulnerability, **don't post it in a public issue**: report it privately with *Report a vulnerability* in this repository's **Security** tab (GitHub Security Advisories). If you can't use that, open an issue labeled `security` that only says there is something to report, without the details, and we'll get in touch. The full policy is in [SECURITY.md](SECURITY.md).

## Contributing

Issues and pull requests are welcome: read [CONTRIBUTING.md](CONTRIBUTING.md) first. Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

[Apache-2.0](LICENSE).
