# Installing Tonatiuh

*Versión en español: [docs/es/instalacion.md](es/instalacion.md).*

Tonatiuh installs with one command on any Linux in the list below, on a PC, a server or a Raspberry Pi. It runs in containers (Docker or Podman) and everything it owns lives in a single folder, `/opt/tonatiuh`. Before touching your machine it says what it is going to do and asks you to confirm, and everything it adds can be undone.

The installer and the `tonatiuh` command speak English; they speak Spanish if your `LANG` (or `LC_ALL`) starts with `es`. The commands and options themselves (`install.sh`, `tonatiuh status`, `--yes`…) are the same in both languages. Since 0.4 they are English; the Spanish names of 0.3 (`instalar.sh`, `tonatiuh estado`, `--si`…) keep working until 1.0.

## Where it runs

| Distribution | amd64 | arm64 | Engine |
|---|---|---|---|
| Debian 12 and 13 | yes | yes | Docker |
| Ubuntu 24.04 and 26.04 LTS | yes | yes | Docker |
| Fedora 44 and 45 | yes | yes | Podman |
| AlmaLinux 9 and 10, Rocky Linux 10 | yes | yes | Podman |
| Arch Linux | yes | — | Docker |
| openSUSE Tumbleweed | yes | yes | Podman |
| Alpine (current stable, with OpenRC) | yes | yes | Docker |
| Raspberry Pi OS 64-bit (Bookworm and Trixie), Pi 4 and Pi 5 | — | yes | Docker |

You need Docker 24 or newer, or Podman 4.9 or newer, with compose v2. If there is no container engine, the installer offers to install one with your distribution's package manager. On Debian 12 (and Raspberry Pi OS Bookworm), AlmaLinux and Rocky what the distribution ships is not enough, so it offers to add Docker's official repository (download.docker.com). Either way it says so in the plan and records it so it can be removed.

On Arch, installing the engine upgrades the whole system (`pacman -Syu`: Arch does not support anything else). If that brings a new kernel, the engine cannot start until you reboot: the installer stops there, tells you the exact command, and you run it again after rebooting; it picks up where it left off. If you would rather not go on, `sudo sh tonatiuh uninstall` from the package undoes what was done.

For a home, 1 GB of free memory and 2 GB of disk are enough. All the containers together use at most 750 MB.

## Install

### In one command: get.sh

Download `get.sh` from the [Releases](../../../releases/latest) page, read it, and run it:

```bash
less get.sh
```

```bash
sh get.sh
```

In order, and stopping at the first thing that does not match, it:

1. downloads `SHA256SUMS` and `SHA256SUMS.sig` from one release (the latest, or the one `--version X.Y.Z` names) and checks that signature with the release public key written inside it (the same as `release/signing/tonatiuh-release.pub`), whose fingerprint is `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`;
2. downloads that release's `tonatiuh-<version>.tar.gz` and its `.sig`, and checks the package's sum against `SHA256SUMS` and its signature;
3. unpacks it in a temporary folder and runs its `install.sh --require-signature` with that same key or, if Tonatiuh is already installed (0.3 and 0.4 included), the package's own `tonatiuh update`: it never installs over an installation. The same version is left as it is, and it never goes to an older version: over an installation not at all (`tonatiuh update` only goes forward), and over the data an uninstall left behind only with `--allow-downgrade`. On any machine, a new one too, it installs nothing older than the release it came with, unless given `--allow-downgrade`. An install that was cut halfway is carried on.

It needs root only for step 3: as root it just runs; otherwise it shows the `sudo` command and asks first (`--yes` does not ask). It needs `curl` (or GNU `wget`: BusyBox's, as on Alpine, cannot keep to https, so there install curl first: `apk add curl`), `ssh-keygen`, `sha256sum` and `tar`. It sends nothing anywhere: it only downloads from the project's Releases, and deletes what it downloaded when it ends. On a new install `--root DIR` and the [options](#options) below go to the installer, except `--key` and `--require-signature`, which get.sh refuses: it always checks with its own key. Of those options an update takes only `--yes` and `--root`, and ignores the rest. `sh get.sh --version 0.5.0` takes that version, but never an older one than what is here: over an installation not at all (`tonatiuh update` only goes forward); over the data an uninstall left behind, or on any machine below the release get.sh came with, only with `--allow-downgrade`. `get.sh` is itself in the release's signed `SHA256SUMS` and has its own `get.sh.sig`: to check it before running it, use the two `ssh-keygen` lines under [By hand](#by-hand) with `get.sh` in place of the package.

The same without reading it first, as one line:

```bash
curl -fsSL https://github.com/oom-netsec/tonatiuh-home/releases/latest/download/get.sh | sh
```

### By hand

For a machine with no internet, or to check each step yourself. Download the `tonatiuh-<version>.tar.gz` package and its checksum, `tonatiuh-<version>.tar.gz.sha256`, from the [Releases](../../../releases/latest) page. Check that the package arrived complete and unchanged (it should say `OK`):

```bash
sha256sum -c tonatiuh-0.5.0.tar.gz.sha256
```

The checksum proves the package is complete; the **signature** proves it is ours. Download also `tonatiuh-0.5.0.tar.gz.sig` and check it with the release public key, [`release/signing/tonatiuh-release.pub`](../release/signing/tonatiuh-release.pub) in this repository and on the Releases page (`ssh-keygen -lf tonatiuh-release.pub` must show `SHA256:xyS8oBFENrHDkzGWyjpt3L92RC4g4GNPjvlriAiT6kw`; the check should say `Good "tonatiuh-release" signature`):

```bash
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 tonatiuh-release.pub)" >allowed_signers
```

```bash
ssh-keygen -Y verify -f allowed_signers -I tonatiuh-release -n tonatiuh-release -s tonatiuh-0.5.0.tar.gz.sig <tonatiuh-0.5.0.tar.gz
```

With the `.sig` next to the package, `install.sh` checks it by itself against the release key pinned inside it (the same as `release/signing/tonatiuh-release.pub`) and prints that key's fingerprint; a `.pub` lying next to the package is never trusted; `--key <path>` is only for a fork that signs its releases with its own key: install.sh then checks with that key and warns that it is not Tonatiuh's release key; it is never a way past a signature that does not check out. `--require-signature` makes it stop if the signature cannot be checked.

Unpack it and run the installer as root:

```bash
tar xzf tonatiuh-0.5.0.tar.gz
```

```bash
sudo ./0.5.0/install.sh
```

It first detects your distribution, the architecture, the container engine, the init system (systemd, OpenRC or other), the firewall and whether avahi is there. Then it shows the plan, step by step, and asks "Continue?". If you answer no, it touches nothing.

To see only the plan, without touching anything:

```bash
sudo ./0.5.0/install.sh --plan
```

When it finishes it gives you two things:

- the address: `https://<this machine's IP>` or `https://tonatiuh.local`;
- the **one-time code** for the first start. `sudo tonatiuh status` shows it again.

### Options

| Option | What it does |
|---|---|
| `--plan` | Only shows the plan. |
| `--require-signature` | Stops if the release signature cannot be checked (`tonatiuh-<version>.tar.gz.sig` next to the package, checked with the pinned key or `--key`). |
| `--key <path>` | Only for a fork with its own key: checks with that public key and warns it is not Tonatiuh's. Never to get past a signature error. |
| `--allow-downgrade` | Over the data an uninstall left behind, installs even a version older than that data's. Without it, it stops: a newer version's data may not be readable by an older one. |
| `--yes` | Answers yes to everything, except the firewall, which is never forced, and installing an engine, which needs `--install-engine`. |
| `--install-engine` | If there is no container engine, installs one without asking. |
| `--firewall yes\|no` | Opens (or not) Tonatiuh's ports in the firewall it detects. |
| `--avahi yes\|no` | Announces (or not) `tonatiuh.local` with avahi, if it is there. |
| `--limit yes\|no` | On a machine with a public IP, lets (or not) only private networks reach 5514/udp, 8555 and 8883. |
| `--https-port N`, `--http-port N` | Uses other ports if 443 or 80 are taken. |
| `--mqtt-port N`, `--agents-mqtt-port N`, `--syslog-port N`, `--webrtc-port N` | The same for 1883, 8883, 5514/udp and 8555 (tcp and udp). |
| `--root DIR` | Installs in another folder instead of `/opt/tonatiuh`: an absolute path of its own (letters, digits and `/ . _ -`), owned by root and writable only by it; never `/` or a system folder. |

### If a port is taken

Before touching anything, the installer checks every port Tonatiuh uses: 443 and 80, 1883 and 8883 (MQTT), 5514/udp (syslog) and 8555 (video). If one is taken (another Mosquitto on 1883 is common), it says so, suggests a free one and does not install. For example:

```bash
sudo ./0.5.0/install.sh --https-port 8443 --http-port 8080
```

The address becomes `https://<IP>:8443`.

### Firewall

If the machine has an active firewall (firewalld, ufw, an nftables chain that drops input, or iptables, in that order), the installer **offers** to open Tonatiuh's ports and shows you which: 443 and 80, and 5353/udp when Tonatiuh announces `tonatiuh.local` itself. It only does it if you say yes, and records each rule so it can remove it when uninstalling. A port that was already open stays open. Even if you open nothing, the web panel only answers private network addresses (your LAN and your VPN).

MQTT in the clear (1883) is only published on the machine itself. **On a machine with a public IP** (a server on the internet, not a home LAN), syslog (5514/udp), video (8555) and the agents' MQTT (8883) would be open to the internet: Docker and Podman publish them past ufw and firewalld. The installer notices the public IP and offers `--limit yes`, which lets only private networks reach those ports, over IPv4 and IPv6, with Docker or Podman (rules in the `raw` table of iptables and ip6tables, before the engine's own, put back on every start).

### tonatiuh.local

If your machine has avahi, the installer registers the name `tonatiuh.local` there. If not, Tonatiuh announces it itself.

## Raspberry Pi: writing the image

On a Raspberry Pi 4 or 5 you don't need a terminal: there is a ready-made image, based on Raspberry Pi OS Lite 64-bit (Trixie), that already carries Tonatiuh and the container engine, with Tonatiuh's images loaded in it. It installs itself on the first start, **with no internet**. The Pi only needs an address on your network (through the Wi-Fi or cable you set up in Raspberry Pi Imager), from your router or any DHCP server. With no router (a network with DHCP but no gateway), it uses the Pi's own address on that network, and the note on the card gives it and says so. A network with no DHCP at all is not enough: the installation stops and the note says why.

> **Beta:** the image's own boot chain on a Raspberry Pi (its firmware, its kernel, the card growing) has not been tested on a card for 0.5. What is tested: the engine and Tonatiuh's images inside it, `check.sh` on the real image, and this: each release's image boots in an arm64 VM with no way out to the internet, once on a network with a router and once on one with no router, and finishes its first start the first time: the note carries the one-time code, the home page answers and nothing was downloaded. That VM runs the image's own system with a Debian arm64 kernel: the Pi's own boot chain (its firmware, its kernel, the card growing) is not part of that test. If something fails, the [normal method](#install) works just as well on the Pi.

**The clock:** with no internet the Pi has no time server, so its clock may be behind (it starts from the image's build time or its last shutdown). Tonatiuh's certificates are made for that: a browser with the right time still accepts them with the Pi's clock up to 132 days behind. When the clock was not set, the note on the card says so: if the browser ever says the certificate has expired, connect the Pi to the internet once and the time is set.

1. **Download the image and its checksum** from the Releases page: `tonatiuh-0.5.0-raspberrypi-arm64.img.xz` and `tonatiuh-0.5.0-raspberrypi-arm64.img.xz.sha256`. Check that it arrived complete (it should say `OK`):

   ```bash
   sha256sum -c tonatiuh-0.5.0-raspberrypi-arm64.img.xz.sha256
   ```

   On Windows: `certutil -hashfile tonatiuh-0.5.0-raspberrypi-arm64.img.xz SHA256`, and compare the result with the one in the `.sha256` file.

2. **Write it with Raspberry Pi Imager** (from raspberrypi.com/software):
   - *Device*: your Raspberry Pi 4 or 5.
   - *Operating system*: scroll down to **Use custom** and pick the `.img.xz`. No need to unpack it.
   - *Storage*: your card. Everything on it is erased.
   - When it asks whether you want to **customise the OS settings**, say yes and set:
     - a **username and password** (the image has none);
     - your **Wi-Fi** (name, password and country), if the Pi is not on a cable: the first start needs a network, not the internet;
     - **SSH** on, if you want to log in from a terminal (optional).

3. **Put the card in the Pi and power it on.** The first start takes a few minutes: it grows the card, installs Tonatiuh with the engine and images already on the card, and starts it.

4. **Open `https://tonatiuh.local`** from any computer or phone on your network. If it does not open, use the Pi's IP (your router shows it).

5. **The one-time code and the fingerprint** are left on the card, in the file `tonatiuh-first-run.txt` on the boot partition (the one your computer sees as `bootfs`). To read it:
   - over SSH: `cat /boot/firmware/tonatiuh-first-run.txt`; once the installation is done, also `sudo tonatiuh status` (before that the command does not exist yet: the progress is in `systemctl status tonatiuh-first-run`);
   - without a terminal: shut the Pi down (unplug it once the green LED stops blinking), put the card in your computer and open that file.

   With the code, the wizard goes on as in the next section. When you finish it, the note says "already used" and no longer carries the code. If the installation failed, that same file says why; the Pi tries again by itself every 30 seconds.

## First start

Open the address in your browser. The first time it warns that the certificate is not trusted: Tonatiuh creates its own local certificate authority (CA) on every installation. You can go on, or [install the CA](#installing-the-ca), which you can download from `http://<IP>/ca.crt`. Its fingerprint is shown at the end of the wizard so you can check that it is yours.

The wizard asks for:

1. the one-time code (it expires after 24 hours; after 5 failed attempts it locks for 15 minutes);
2. the language (English or Spanish);
3. the administrator account (the password, 12 characters or more);
4. the 6-to-8-digit PIN, which is asked for any write (blocking a device, changing a port);
5. whether to measure the internet speed: it goes out to speed.cloudflare.com and is on by default;
6. the name of your internet provider and of your home (optional).

When you finish, the wizard is gone. The first thing you see is "On your network": what Tonatiuh found on your network (IP, MAC, maker, when it was last seen). From there you approve devices one by one or with "Approve all". To add your router, switches, access points and the rest with «Add device», see [Supported devices](devices/README.md) (every brand and family, how far each was tested, and a guide for each) and the [tutorials](tutorials/README.md).

### Installing the CA

Optional: it only stops the browser's warning, and Tonatiuh works the same without it. Install it only on your own devices.

1. **Download it** from `http://<IP>/ca.crt` or `http://tonatiuh.local/ca.crt` (if you installed with `--http-port`, add `:<that port>`). It is saved as `tonatiuh-ca.crt`. That page is not encrypted, so check the file before trusting it.
2. **Check its fingerprint.** It must be the SHA-256 fingerprint the wizard showed at the end (the same digits; colons and upper or lower case don't matter). If it is different, stop and don't install it.
   - Linux and macOS: `openssl x509 -in tonatiuh-ca.crt -noout -fingerprint -sha256`
   - Windows: `certutil -dump tonatiuh-ca.crt`, the line `Cert Hash(sha256)`.
3. **Install it** on each device. Menu names change a little between versions:
   - **Windows:** double-click `tonatiuh-ca.crt` → *Install Certificate* → *Current User* → *Place all certificates in the following store* → *Browse* → *Trusted Root Certification Authorities* → *Finish*, and say yes to the warning. Edge and Chrome use it.
   - **macOS:** double-click `tonatiuh-ca.crt`; it goes into the *login* keychain in Keychain Access. Open the certificate there (its name starts with "Tonatiuh"), expand *Trust* and set *When using this certificate* to *Always Trust*; close it and type your password. Safari and Chrome use it.
   - **Linux:** on Debian, Ubuntu and Raspberry Pi OS, `sudo cp tonatiuh-ca.crt /usr/local/share/ca-certificates/` and then `sudo update-ca-certificates`; on Fedora, AlmaLinux and Rocky, `sudo cp tonatiuh-ca.crt /etc/pki/ca-trust/source/anchors/` and then `sudo update-ca-trust`.
   - **Firefox** (on any system) may keep its own list: if it still warns, *Settings* → *Privacy & Security* → *Certificates* → *View Certificates* → *Authorities* → *Import*, pick `tonatiuh-ca.crt` and tick *Trust this CA to identify websites*.
   - **Android:** *Settings* → *Security* → *Encryption & credentials* → *Install a certificate* → *CA certificate*, and pick the downloaded file (on some phones it is under *More security settings*).
   - **iPhone and iPad:** open `http://<IP>/instalar` in **Safari**; that page walks you through it (in Spanish for now). In short: download the certificate and allow it; *Settings* → *Profile Downloaded* → *Install* (check the SHA-256 fingerprint under *More Details* first); then *Settings* → *General* → *About* → *Certificate Trust Settings* and turn on "Tonatiuh".

After a reinstall Tonatiuh has a new CA: remove the old one and install the new one the same way.

## The `tonatiuh` command

| Command | What it does |
|---|---|
| `sudo tonatiuh status` | Version, the state of each service and, if still pending, the one-time code. |
| `sudo tonatiuh logs [service]` | The latest lines of the log. |
| `sudo tonatiuh recover` | Brings everything up again and waits until it is healthy. If you edited `IP_LAN`, `TZ` or `LAN_NETWORK` in `/opt/tonatiuh/tonatiuh.env`, it carries them into the configuration first. |
| `sudo tonatiuh backup` | Copies everything needed to restore (data, credentials, PIN, certificates, settings and configuration) to `/opt/tonatiuh/backups`, readable only by root. Pauses all the services for a few seconds (and starts them again even if you press Ctrl-C). With age recipients (below), it comes out encrypted. |
| `sudo tonatiuh archive` | Asks the core for its encrypted copy now, without waiting for the 1st or the 15th: within a minute or two it is in `/opt/tonatiuh/archives/<YYYYMMDD-HHMMSS>.tar.gz.age`. It needs age recipients in `config/core.json` (`archives.recipients`); without them there are no copies, never in the clear. |
| `sudo tonatiuh update <new package folder>` | Loads the new images, replaces the compose file and the CLI, and restarts. Your data stays. It first checks the folder against its `SHA256SUMS` and, when the release signature (`tonatiuh-<version>.tar.gz.sig`) is next to the folder, that signature with the pinned key; `--require-signature` stops without one. The 0.4.0 CLI does not check: from 0.4.0, use `get.sh`, or check the signature by hand first (above). If the new version does not start, it goes back to the one you had; it never goes to an older version. It also rewrites the startup unit and the configuration in `config/`; a file you edited stays, with the new one next to it as `<name>.json.new`. From 0.3, see [Updating from 0.3](#updating-from-03). |
| `sudo tonatiuh create-admin <user>` | Creates another administrator if you lost access (asks for the password). |
| `sudo tonatiuh uninstall [--delete-data]` | Undoes the installation (below). |

**Encrypted copies** (on days 1 and 15, kept six months) are made by Tonatiuh itself in `/opt/tonatiuh/archives`, only if you give it one or more [age](https://age-encryption.org) public keys in `archives.recipients` of `/opt/tonatiuh/config/core.json`. Without keys it copies nothing: it never keeps an unencrypted copy. The days are changed with `archives.days` (for example `[1, 8, 15, 22]`), and you can ask for a copy at any time by leaving a file named `request` next to the copies (`sudo tonatiuh archive` does the same):

```bash
sudo touch /opt/tonatiuh/archives/request
```

In less than a minute the copy appears (with the time in its name) and the `request` file is removed. Copies older than six months are pruned, only when the machine's clock can be trusted.

What each one carries:
- `tonatiuh backup` carries everything, including the collector's store: the cameras' passwords and the secrets of the devices you added, encrypted, together with their key (`connector-secrets.key`). That is why it restores completely.
- The encrypted copies of days 1 and 15 are made by the core, which cannot read the store: they carry the databases, the settings, the devices' blocks (`connectors.json`, without secrets), the switches' configuration backups (`backups/`) and the floors' backgrounds (`backgrounds/`). Those two folders go in `data` when restoring. If you restore from one of them, type the devices' and cameras' passwords again.

The devices' secrets are kept encrypted, with their key in another file of the same store. That protects a copy of the store that does not carry the key; it does not protect against someone who can read the whole disk. Look after the backup as you would look after those passwords.

## Updating from 0.3

Since 0.4 the folders and files under `/opt/tonatiuh`, the configuration and the databases have English names, so the update from
0.3.x does more than usual, and it is careful about it. `get.sh` does it by itself; by hand, run the new package's own CLI:

```bash
sudo sh ./0.5.0/tonatiuh update ./0.5.0
```

(The 0.3 command, `sudo tonatiuh actualizar ./0.5.0`, does the same: it hands over to the new one.) In order, it:

1. checks there is room on the disk for a full copy of `/opt/tonatiuh` (it touches nothing if there is not);
2. loads the new version's images, stops 0.3 and copies `/opt/tonatiuh` whole, next to it, as `/opt/tonatiuh.<0.3 version>-backup-<date>`;
3. migrates the data, the settings, the secrets and both databases (the core's own migration, from the new image, without
   network), and renames its own files (`install.json`, `tonatiuh.env`…);
4. starts the new version and waits until every service is healthy.

If anything fails in steps 3 or 4, it goes back to 0.3 **with its data**: it moves the half-migrated tree aside (and tells
you where), puts the copy back and starts 0.3 again. Your data is never left halfway.

When it is done it tells you where the copy is. Keep it until the new version has convinced you, then delete it with the command it gives.
A backup made with `tonatiuh respaldar` on 0.3 is a 0.3 tree: restore it onto 0.3 (below), then update.
If you uninstalled 0.3 and kept its data, a newer version does not install over that data (the installer stops and says so): install 0.3.1 again over it, with the `instalar.sh` of its own package from the v0.3.1 Release, then update.

## Restoring a backup

There is no restore command yet; it is done by hand, with the same version installed:

```bash
sudo systemctl stop tonatiuh
```

If the backup is encrypted (`.tar.gz.age`), decrypt it first with your age private key, on your own machine:

```bash
age -d -i your-key.txt tonatiuh-YYYYMMDD-HHMMSS.tar.gz.age > tonatiuh-YYYYMMDD-HHMMSS.tar.gz
```

Then, on the Tonatiuh machine, replace the folders with those from the backup and start again:

```bash
sudo tar -xzf tonatiuh-YYYYMMDD-HHMMSS.tar.gz -C /opt/tonatiuh
```

```bash
sudo tonatiuh recover
```

The backup keeps each folder's owners and permissions. If you restore on another machine, install the same version there first.

## Uninstall

```bash
sudo tonatiuh uninstall
```

It shows what it will undo and asks for confirmation. It undoes exactly what the installation recorded in `/opt/tonatiuh/install.json`, in reverse: containers, images, the startup unit, the firewall rules, the avahi announcement, the configuration and, if Tonatiuh installed them, the container engine and the dependencies it brought in (only those nothing else uses). The engine only goes if it holds nothing else: if it finds containers, images or volumes that are not Tonatiuh's, or if the engine does not answer, it leaves it and tells you why. It never touches anything that was there before. If the installation was cut halfway, it undoes only what it got to do.

Your data stays in `/opt/tonatiuh` and a new installation uses it again. To delete it too:

```bash
sudo tonatiuh uninstall --delete-data
```

This time it asks you to type "delete data" to confirm.

If Tonatiuh installed the engine and the engine goes, its `docker` group (if it did not exist before), its `docker0` interface and the rules Docker added (its chains, the jumps to them, its MASQUERADE and its `docker0` rules in FORWARD, only in the exact form it uses) go too, and the FORWARD policy goes back to what it was before installing if it is still DROP: no reboot needed. The `DOCKER-USER` chain only goes if it holds just what Docker put there; with any rule of yours it stays whole, as does any rule of yours even if it looks similar or names `docker0`.

## Where everything lives

Everything is in `/opt/tonatiuh`. Outside it there are only the `/usr/local/bin/tonatiuh` command, the startup unit (`/etc/systemd/system/tonatiuh.service` or `/etc/init.d/tonatiuh`) and, if you said yes, the avahi announcement and the firewall rules. All of it is recorded in the manifest.

| Folder | What it holds |
|---|---|
| `data`, `anchor` | The databases and the audit log's anchor. |
| `settings`, `store` | What the first start answered and the devices' blocks; the collector's encrypted secrets. |
| `config`, `compose`, `tonatiuh.env` | The configuration the installer wrote. |
| `secrets` | The keys between services and the devices' credentials, each service in its own folder. |
| `agents`, `mqtt` | The agents' MQTT users; the CA and certificate of their broker. |
| `edge`, `executor`, `pin` | The web front's certificates and its local CA, the executor's journal and the PIN. |
| `archives`, `backups` | The encrypted copies and the `tonatiuh backup` backups. |

On Fedora, AlmaLinux and Rocky (SELinux on), the folders are mounted with the label SELinux needs; there is no need to turn it off.

## Known limits

- **The web front's own certificate authority lives 3600 days.** Each installation's edge makes its local CA on its first start; the root of that CA lasts 3600 days (about 9.9 years), and the Caddy that Tonatiuh ships does not renew it. Caddy refuses to start once that root has no more left than its intermediate's 800 days, so the edge stops starting about 7.7 years after the first start. Re-creating the CA (a new root, and accepting its fingerprint again in the browser) is planned as a `tonatiuh` command before then; there is no supported step for it yet.

## If something fails

- `sudo tonatiuh status` says which service is not healthy.
- `sudo tonatiuh logs <service>` says why.
- `sudo tonatiuh recover` brings everything up again.
- If the installer says **your distribution's mirror failed**, it is your distribution's package server (sometimes it is halfway through an update): it already tried 3 times. Wait a few minutes and run the same command again; if it failed before touching anything it says so, and if not, it picks up where it left off.
- If you changed networks and the machine has another IP, run the installer from the same package again: it rewrites the configuration and keeps your data.
- On Podman, start and stop Tonatiuh through `tonatiuh` or its service (`sudo systemctl restart tonatiuh`), not with a bare `podman compose … down` and `up`. The reason: Podman leaves a file per network in `/run/sysctl.d` after `down`, and on the next `up` an internal network's «no forwarding» can land on the network the panel is reached through. If the panel stopped answering after a manual `down`/`up` while `tonatiuh status` says everything is healthy, reboot the machine, or run `sudo podman compose --env-file /opt/tonatiuh/tonatiuh.env -f /opt/tonatiuh/compose/compose.yml down` and then `sudo tonatiuh recover`, which clears those files before starting.
