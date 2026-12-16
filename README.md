<p align="center">
  <img src="brand/tonatiuh-horizontal-gold.svg" alt="Tonatiuh" width="420">
</p>

<p align="center">
  <b>A network dashboard for your home: see what's on your network and how your internet is doing, with nothing to configure.</b>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="docs/user.md">User guide</a> ·
  <a href="docs/devices/README.md">Supported devices</a> ·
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
- **"Add device", with *Test connection*.** For technicians: Cisco switches and Wi-Fi, TP-Link, Bambu 3D printers, IPP printers and computers with their MQTT agent. Enter its details, test that it reads, and save it; it starts working right away, with no restart. Every brand and family it knows, and how far each was tested, is in [Supported devices](docs/devices/README.md).
- **"Wall" with your own floor plan.** Upload your floor plan and place your devices on it, floor by floor, for a screen on the wall.
- **Looking never changes anything.** Anything that does change a device (blocking someone from the Wi-Fi, turning a port off) asks for a **PIN** and goes into the **log**: who, when and what happened.

<p align="center">
  <img src="docs/screenshots/on-your-network.png" alt="The &quot;On your network&quot; screen" width="820">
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

**In one command:** download `get.sh` from the [Releases](../../releases/latest) page, read it, and run it:

```bash
less get.sh
```

```bash
sh get.sh
```

It downloads the latest release's `SHA256SUMS` and checks its signature with the release public key written inside it, whose fingerprint is `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`; then the package, its sum and its signature. It stops at the first thing that does not match. Then it runs the installer, or, if Tonatiuh is already installed, updates it instead. It asks before using `sudo`, and it needs `curl` (or GNU `wget`: BusyBox's, as on Alpine, cannot keep to https, so there install curl first: `apk add curl`), `ssh-keygen`, `sha256sum` and `tar`. `sh get.sh --version 0.5.0` takes that version, but never an older one than what is here: over an installation not at all (`tonatiuh update` only goes forward); over the data an uninstall left behind, or on any machine below the release get.sh came with, only with `--allow-downgrade`. On a new install any other option goes to the installer, except `--key` and `--require-signature`, which get.sh refuses: it always checks with its own key. Of those options an update takes only `--yes` and `--root`, and ignores the rest.

The same without reading it first, as one line:

```bash
curl -fsSL https://github.com/<owner>/<repository>/releases/latest/download/get.sh | sh
```

**By hand** (also for a machine with no internet): download `tonatiuh-0.5.0.tar.gz` and its checksum, `tonatiuh-0.5.0.tar.gz.sha256`, from the [Releases](../../releases/latest) page. Check that the package arrived complete and unchanged (it should say `OK`):

```bash
sha256sum -c tonatiuh-0.5.0.tar.gz.sha256
```

The checksum proves the package is complete; the **signature** proves it is ours. Download also `tonatiuh-0.5.0.tar.gz.sig` and check it with the release public key, [`release/signing/tonatiuh-release.pub`](release/signing/tonatiuh-release.pub) in this repository and on the Releases page (`ssh-keygen -lf tonatiuh-release.pub` must show `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`; the check should say `Good "tonatiuh-release" signature`):

```bash
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 tonatiuh-release.pub)" >firmantes
```

```bash
ssh-keygen -Y verify -f firmantes -I tonatiuh-release -n tonatiuh-release -s tonatiuh-0.5.0.tar.gz.sig <tonatiuh-0.5.0.tar.gz
```

With the `.sig` next to the package, `install.sh` checks it by itself against the release key pinned inside it (the same as `release/signing/tonatiuh-release.pub`) and prints that key's fingerprint; a `.pub` lying next to the package is never trusted; `--key <path>` is only for a fork that signs its releases with its own key: install.sh then checks with that key and warns that it is not Tonatiuh's release key; it is never a way past a signature that does not check out. `--require-signature` makes it stop if the signature cannot be checked.

Unpack it and run the installer as root:

```bash
tar xzf tonatiuh-0.5.0.tar.gz
```

```bash
sudo ./0.5.0/install.sh
```

It first detects your system and shows you **the plan, step by step**; then it asks before going on ("Continue?"). If you say no, it touches nothing. To see only the plan:

```bash
sudo ./0.5.0/install.sh --plan
```

Everything it installs lives in `/opt/tonatiuh`, and it records each thing it adds so it can remove it. If ports 80 or 443 are taken, it tells you beforehand and suggests others (`--https-port 8443 --http-port 8080`). The installer speaks English, or Spanish if your `LANG` (or `LC_ALL`) starts with `es`; all its options are in the [installation guide](docs/installation.md).

**Already on 0.3 or 0.4?** Don't reinstall: `get.sh` updates it (or, by hand, `tonatiuh update` with the new package), and goes back to the version you had by itself if anything fails. From 0.3 it also moves your data to the English names: see [Updating from 0.3](docs/installation.md#updating-from-03).

### Raspberry Pi: the ready-made image

Got a Raspberry Pi 4 or 5? Download `tonatiuh-0.5.0-raspberrypi-arm64.img.xz` from [Releases](../../releases/latest), write it with **Raspberry Pi Imager** (*Use custom*; set your user, your Wi-Fi if the Pi is not on a cable and, if you want, SSH there) and power the Pi on. It installs itself, with no terminal and **no internet**: the image carries the container engine with Tonatiuh's images already in it. The Pi only needs an address on your network, from your router (or, with no router, any DHCP server). **Beta:** the engine and Tonatiuh's images inside the image, its first start with no internet in an arm64 VM (with a router and with none) and its check (`check.sh`) on the real image are tested; the Pi's own boot chain (its firmware, its kernel, the card growing) has not been tested on a card for 0.5. In a few minutes you open `https://tonatiuh.local`; the one-time code is left on the card, in `tonatiuh-first-run.txt` (or, over SSH, `cat /boot/firmware/tonatiuh-first-run.txt`). Step by step: [writing the image](docs/installation.md#raspberry-pi-writing-the-image).

### First start

When it finishes, the installer gives you two things: **the address** (`https://tonatiuh.local` or `https://<your machine's IP>`) and an 8-character **one-time code**.

1. Open the address in your browser. The first time it will warn that the connection "is not private": that's expected, your own server made the certificate. The wizard gives you a **fingerprint** to check it is your Tonatiuh ([how](docs/user.md#2-the-browser-warning-and-the-fingerprint)).
2. Enter the one-time code. Pick a language, create your admin account and your PIN. Done.

Lost the code? On the server, `sudo tonatiuh status` shows it again. It works only once and expires after 24 hours: nobody else on your Wi-Fi can take over the dashboard without it.

### Day to day

| To… | Run |
|---|---|
| Check that everything is fine (and see the one-time code) | `sudo tonatiuh status` |
| See what happened to a service | `sudo tonatiuh logs <service>` |
| Bring everything back up | `sudo tonatiuh recover` |
| Save a full backup | `sudo tonatiuh backup` |
| Update to a new version | `sudo tonatiuh update <new package folder>` (it checks the package's signature; the 0.4.0 CLI does not: from 0.4.0, use `get.sh`) |
| Create another admin if you lost access | `sudo tonatiuh create-admin <user>` |

### Uninstall

```bash
sudo tonatiuh uninstall
```

It shows what it will undo and asks for confirmation. It removes exactly what the installation recorded and nothing you already had; if Tonatiuh installed the container engine and it holds nothing of yours, the engine goes too, and the network is left as it was, with no reboot. Your data stays in `/opt/tonatiuh`; to delete it as well:

```bash
sudo tonatiuh uninstall --delete-data
```

## Documentation

| | |
|---|---|
| [User guide](docs/user.md) | Every screen, with screenshots. |
| [Supported devices](docs/devices/README.md) | Every brand and family «Add device» knows, what it reads and how far it was tested, with a guide for each. |
| [Tutorials](docs/tutorials/README.md) | Short walk-throughs, from «Add device» to seeing data. |
| [Connectors](docs/connectors.md) | Which devices it reads and how to add a new one. |
| [Agents](docs/agents.md) | So your computers can tell Tonatiuh how they are doing. |
| [Installation guide](docs/installation.md) | Options, backups, updates, uninstalling, troubleshooting and the Raspberry Pi image. |

## Status

**0.5, public beta.** Every release is tested by installing, using, rebooting and uninstalling on every combination in the table above before it ships. What's new in each release is in [`release/release-notes.json`](release/release-notes.json).

**Roadmap:**

- **0.3:** an SD card image for Raspberry Pi, in beta: flash it, plug it in, done.
- **0.4:** everything in English (code, API, contract, the `tonatiuh` command and these docs), with the Spanish translation kept; a catalog of supported devices behind «Add device»; read-only connectors for more routers, firewalls and Wi-Fi controllers (OpenWrt, MikroTik, OPNsense, UniFi, Omada, FRITZ!Box and other TR-064 routers, Netgear Nighthawk and Orbi, and switches over SNMP).
- **0.5 (this one):** installing in one command with `get.sh`, which checks the signature before installing or updating; a Raspberry Pi image, still in beta, that carries the container engine and starts with no internet; the docs as a website.
- **1.0:** the first stable release.

## Security

If you find a vulnerability, **don't post it in a public issue**: report it privately with *Report a vulnerability* in this repository's **Security** tab (GitHub Security Advisories). If you can't use that, open an issue labeled `security` that only says there is something to report, without the details, and we'll get in touch. The full policy is in [SECURITY.md](SECURITY.md).

## Contributing

Issues and pull requests are welcome: read [CONTRIBUTING.md](CONTRIBUTING.md) first. Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

[Apache-2.0](LICENSE).
