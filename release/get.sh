#!/bin/sh
# Tonatiuh in one command: downloads a release from the project's GitHub Releases, checks it, and installs it, or updates the
# Tonatiuh already on this machine. Read it before running it:
#   curl -fsSLO <Releases URL>/latest/download/get.sh && less get.sh && sh get.sh
# What it does, in order, and it stops at the first thing that does not match:
#   1. downloads SHA256SUMS and SHA256SUMS.sig from ONE release (the latest, or --version X.Y.Z), and checks that signature with the
#      release public key written below (PINNED_KEY, the same one as in install.sh and in the manual);
#   2. downloads that release's tonatiuh-<version>.tar.gz and .sig, checks the package's SHA-256 against SHA256SUMS and its signature;
#   3. unpacks it in a temporary folder and runs its install.sh --require-signature with that same key, or, if Tonatiuh is installed
#      (its root's manifest records a finished install, whatever the PATH), the package's own «tonatiuh update»: never a fresh
#      install over it. It never goes to an older version than what is here: over an installation never, over the data an
#      uninstall left behind only with --allow-downgrade; nor, on any machine, older than its own version (OWN_VERSION, below)
#      without --allow-downgrade.
# It needs root for step 3 only. As root it just runs; otherwise it says the sudo command and asks first (with --yes, it does not ask).
# Nothing is sent anywhere: it only downloads from the Releases URL below, with curl or wget, and deletes what it downloaded on exit.
# Usage: sh get.sh [--version X.Y.Z] [--yes] [--root DIR] [--allow-downgrade] [more install.sh options]
set -eu
PINNED_KEY='ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPcC9VGDbcDc56cwoKEYc+hw3pN0Fos4GdXtSNCPB4yH'
RELEASES='@RELEASES@'
# the release this get.sh came with (get-for.sh stamps it): it never installs an older one
OWN_VERSION='@VERSION@'
PROTO=${RELEASES%%:*}   # https for every built get.sh (build.sh only takes an https repository URL); downloads never leave it
case "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}" in es*) ES=1 ;; *) ES= ;; esac
t() { if [ -n "$ES" ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }
die() { t "get.sh: $1" "get.sh: $2" >&2; exit 1; }
case $OWN_VERSION in [0-9]*.[0-9]*.[0-9]*) ;; *) RELEASES=@ ;; esac   # not stamped: not built for a release either
case $RELEASES in @*) die "este get.sh no se armó para una versión (le falta la dirección de las Releases): baja el de una Release" \
  "this get.sh was not built for a release (it has no Releases URL): download the one from a Release" ;; esac

want='' yes='' root='' down=''
n=$#; i=0
while [ "$i" -lt "$n" ]; do
  a=$1; shift; i=$((i + 1))
  case $a in
    --version) [ "$i" -lt "$n" ] || die "--version necesita X.Y.Z" "--version needs X.Y.Z"
      want=$1; shift; i=$((i + 1)) ;;
    --yes) yes=--yes ;;
    --allow-downgrade) down=1 ;;
    --root | --raiz) [ "$i" -lt "$n" ] || die "$a necesita una carpeta" "$a needs a folder"
      root=$1; set -- "$@" "$a" "$1"; shift; i=$((i + 1)) ;;   # also for install.sh, and the install-or-update decision is made on it
    # install.sh keeps the last --key: one from here would check with another key than the one get.sh checked with (audit 0.5 T6)
    --key | --llave | --require-signature | --exigir-firma) die "$a es de get.sh: siempre comprueba la firma con la llave de la versión; quítalo" \
      "$a is get.sh's own: it always checks the signature with the release key; leave it out" ;;
    *) set -- "$@" "$a" ;;
  esac
done
case $want in '' | [0-9]*.[0-9]*.[0-9]*) ;; *) die "--version $want no es X.Y.Z" "--version $want is not X.Y.Z" ;; esac

if command -v curl >/dev/null 2>&1; then fetch() { curl -q -fsSL --proto "=$PROTO" --proto-redir "=$PROTO" --retry 3 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then   # https only, like curl (audit 0.5 T3); BusyBox's wget cannot promise that
  if [ "$PROTO" = https ]; then
    wget --help 2>&1 | grep -q -- --https-only || die "este wget (el de BusyBox) no puede quedarse en https: instala curl (en Alpine: apk add curl) y vuelve a correrlo" \
      "this wget (BusyBox's) cannot keep to https: install curl (on Alpine: apk add curl) and run it again"
    fetch() { wget -q --https-only -O "$2" "$1"; }
  else fetch() { wget -q -O "$2" "$1"; }; fi
else die "hace falta curl o wget" "it needs curl or wget"; fi
for x in ssh-keygen sha256sum tar; do
  command -v "$x" >/dev/null 2>&1 || die "hace falta $x para comprobar la firma (en Debian y Ubuntu viene en openssh-client)" \
    "it needs $x to check the signature (on Debian and Ubuntu it comes in openssh-client)"
done

T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$PINNED_KEY" >"$T/signers"
verify() { ssh-keygen -q -Y verify -f "$T/signers" -I tonatiuh-release -n tonatiuh-release -s "$1.sig" <"$1" >/dev/null 2>&1; }

# 1. SHA256SUMS of one release, signed
if [ -n "$want" ]; then base=$RELEASES/download/v$want; else base=$RELEASES/latest/download; fi
fetch "$base/SHA256SUMS" "$T/SHA256SUMS" ||
  die "no se pudo bajar $base/SHA256SUMS${want:+ (¿existe la versión $want?)}" "could not download $base/SHA256SUMS${want:+ (does version $want exist?)}"
fetch "$base/SHA256SUMS.sig" "$T/SHA256SUMS.sig" || die "no se pudo bajar $base/SHA256SUMS.sig: sin firma no se instala" \
  "could not download $base/SHA256SUMS.sig: without its signature nothing is installed"
verify "$T/SHA256SUMS" || die "la firma de SHA256SUMS NO es válida con la llave de la versión: no se instala nada" \
  "the signature of SHA256SUMS is NOT valid with the release key: nothing is installed"
v=$(sed -n 's/^[0-9a-f]\{64\}  tonatiuh-\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)\.tar\.gz$/\1/p' "$T/SHA256SUMS")
case $v in '' | *[!0-9.]*) die "SHA256SUMS no nombra exactamente un paquete tonatiuh-X.Y.Z.tar.gz" "SHA256SUMS does not name exactly one tonatiuh-X.Y.Z.tar.gz package" ;; esac
[ -z "$want" ] || [ "$v" = "$want" ] || die "pediste $want y el SHA256SUMS de esa Release es de $v: no se instala" \
  "you asked for $want and that Release's SHA256SUMS is for $v: nothing is installed"
# what is here (audit 0.5 T11, T3; verification 0.5 VT1, 0.5b XT1): installed is what «tonatiuh install» calls installed, the
# manifest's «done» record, or a tonatiuh.env naming another version than this Release (a live 0.3 root too): a root begun at
# 0.1/0.2 never got that record, and uninstall removes tonatiuh.env. Its version is tonatiuh.env's; otherwise (a cut install of this
# version, or the data a default uninstall kept) install.sh carries it on, and the manifest's first line names that data's version;
# over 0.3's kept data (XT2) the CLI says what to do.
# Never backwards from either
# the root: --root, TONATIUH_ROOT (or 0.3's TONATIUH_RAIZ), else the one the CLI's wrapper names, so an installation made with another
# --root is found again (verification 0.5 VT4); TONATIUH_SYSROOT is the CLI's own test prefix
w=$(sed -n -e 's/^TONATIUH_ROOT=\(.*\) exec .*/\1/p' -e 's/^TONATIUH_RAIZ=\(.*\) exec .*/\1/p' "${TONATIUH_SYSROOT:-}/usr/local/bin/tonatiuh" 2>/dev/null | head -1)
root=${root:-${TONATIUH_ROOT:-${TONATIUH_RAIZ:-${w:-/opt/tonatiuh}}}}
# a manifest only root can read (a root umask of 077): what is here cannot be told, so never guessed (verification 0.5b XT6)
[ ! -e "$root/install.json" ] || [ -r "$root/install.json" ] || die "no se puede leer $root/install.json (solo root puede): corre get.sh como root (sudo sh get.sh)" \
  "cannot read $root/install.json (only root can): run get.sh as root (sudo sh get.sh)"
older() { awk -v a="$1" -v b="$2" 'BEGIN { split(a, x, "."); split(b, y, "."); for (i = 1; i <= 3; i++) { if (x[i] + 0 < y[i] + 0) exit 0; if (x[i] + 0 > y[i] + 0) exit 1 } exit 1 }'; }
# a fresh machine too (verification 0.5 T3): never older than the release this get.sh came with, unless asked for
[ -n "$down" ] || ! older "$v" "$OWN_VERSION" || die "la Release es $v, anterior a la $OWN_VERSION de este get.sh: no se instala (con --allow-downgrade, si de verdad lo quieres)" \
  "the Release is $v, older than this get.sh's $OWN_VERSION: nothing is installed (with --allow-downgrade, if you really mean it)"
ev=$(sed -n 's/^TONATIUH_VERSION=//p' "$root/tonatiuh.env" 2>/dev/null | head -1)
installed=; if grep -q '"type": "done", "value": "complete"' "$root/install.json" 2>/dev/null || { [ -n "$ev" ] && [ "$ev" != "$v" ]; }; then installed=1; fi
if [ -n "$installed" ]; then iv=$ev
else iv=$(sed -n '1s/^{"version": "\([0-9.]*\)".*/\1/p' "$root/install.json" 2>/dev/null || true); fi
if [ -n "$installed" ] && [ "$iv" = "$v" ]; then t "Tonatiuh $v ya está instalado en $root: está al día." "Tonatiuh $v is already installed in $root: it is up to date."; exit 0; fi
if [ -n "$iv" ] && older "$v" "$iv"; then
  [ -z "$installed" ] || die "la Release es $v y aquí está instalada $iv, más nueva: «tonatiuh update» solo va hacia adelante, nunca a una versión anterior" \
    "the Release is $v and $iv, a newer one, is installed: «tonatiuh update» only goes forward, never to an older version"
  [ -n "$down" ] || die "la Release es $v y $root tiene los datos de $iv, más nueva: no se instala una versión anterior encima (con --allow-downgrade, si de verdad lo quieres)" \
    "the Release is $v and $root holds the data of $iv, a newer one: an older version is not installed over it (with --allow-downgrade, if you really mean it)"
fi

# 2. the package, its sum and its signature
p=tonatiuh-$v.tar.gz
fetch "$RELEASES/download/v$v/$p" "$T/$p" || die "no se pudo bajar $p" "could not download $p"
fetch "$RELEASES/download/v$v/$p.sig" "$T/$p.sig" || die "no se pudo bajar $p.sig" "could not download $p.sig"
(cd "$T" && grep "  $p\$" SHA256SUMS | sha256sum -c - >/dev/null 2>&1) ||
  die "$p no coincide con su suma en SHA256SUMS: no se instala" "$p does not match its sum in SHA256SUMS: nothing is installed"
verify "$T/$p" || die "la firma de $p NO es válida con la llave de la versión: no se instala" \
  "the signature of $p is NOT valid with the release key: nothing is installed"
fpr=$(printf '%s\n' "$PINNED_KEY" | ssh-keygen -lf - | cut -d' ' -f2)
t "Tonatiuh $v: firma y suma comprobadas (llave $fpr)." "Tonatiuh $v: signature and sum checked (key $fpr)."
tar -xzf "$T/$p" -C "$T"

# 3. install, or update what is here: decided on the root's own files, never on what the PATH holds (audit 0.5 T1), and updated with
# the new package's CLI (installed, as decided above: the «done» record, or a tonatiuh.env of another version)
# install.sh, or «update», checks the signature again, with the same key this script checked it with (audit 0.5 T4)
printf '%s tonatiuh-release\n' "$PINNED_KEY" >"$T/tonatiuh-release.pub"
if [ -n "$installed" ]; then
  set -- env TONATIUH_ROOT="$root" sh "$T/$v/tonatiuh" update "$T/$v" --require-signature --key "$T/tonatiuh-release.pub" ${yes:+"$yes"}
else
  set -- env TONATIUH_ROOT="$root" sh "$T/$v/install.sh" --require-signature --key "$T/tonatiuh-release.pub" ${yes:+"$yes"} ${down:+--allow-downgrade} "$@"
fi
if [ "$(id -u)" != 0 ]; then
  t "Hace falta root para esto; se va a correr: sudo $*" "This needs root; it will run: sudo $*"
  if [ -z "$yes" ]; then
    ( : </dev/tty ) 2>/dev/null || die "no hay terminal para preguntar: córrelo como root, o con --yes para que use sudo" \
      "there is no terminal to ask on: run it as root, or with --yes to let it use sudo"
    printf '%s ' "$(t "¿Sigo con sudo? [s/N]" "Continue with sudo? [y/N]")"; read -r r </dev/tty
    case $r in [sSyY]*) ;; *) exit 1 ;; esac
  fi
  set -- sudo "$@"
fi
"$@"
