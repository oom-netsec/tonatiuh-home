#!/bin/bash
# clean.sh: nothing from the laptop that built it (its $HOME, its user, its host name) and no build paths may go into what is
# published, through any route: content, tar headers (uname/gname), names of files and folders, link targets, files without
# permission, and inside tar, gzip, xz, zstd, bzip2 and zip at any depth. Fails closed: what it cannot read or open is red.
# With fake terms (TONATIUH_PRIVATE_TERMS, which only counts with TONATIUH_TEST=1).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "clean"
export TONATIUH_TEST=1 TONATIUH_PRIVATE_TERMS="/home/fulano fulano equipo-de-fulano"
is_clean() { "$R/release/clean.sh" "$1" >"$tmp/s" 2>&1; }
d=$tmp/d
fresh() { chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$d" "$tmp/w"; mkdir -p "$d" "$tmp/w"; echo "nothing odd" >"$d/version.txt"; }
red() { if is_clean "$d"; then bad "$1: should have been red"; else ok "$1: red"; fi; }
green() { if is_clean "$d"; then ok "$1: passes"; else bad "$1: did not pass: $(head -2 "$tmp/s")"; fi; }

fresh; green "something clean"
fresh; echo '{"name":"/home/fulano/.cache/x/una.tar"}' >"$d/a.spdx.json"; red "\$HOME in a file"; grep -q 'a.spdx.json' "$tmp/s" && ok "and it says which" || bad "it did not say which"
fresh; echo 'hecho por fulano' >"$d/x.txt"; red "the user"
fresh; echo 'en equipo-de-fulano' >"$d/x.txt"; red "the host name"
fresh; echo 'capa de /var/x/.cache/tonatiuh-producto/tmp/construir.Ab12/y' >"$d/x.txt"; red "a build path"
# the raw tar: the user in the header (uname/gname), even if the files inside are clean
fresh; echo clean >"$tmp/w/f"; tar -C "$tmp/w" --owner=fulano:1000 --group=fulano:1000 -cf "$d/p.tar" f; red "the user in the tar header"
fresh; mkdir -p "$tmp/w/fulano"; echo clean >"$tmp/w/fulano/f"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" fulano; red "the user in the name of a folder in the tar"
fresh; echo clean >"$tmp/w/de-fulano.txt"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" de-fulano.txt; red "the user in the name of a file in the tar"
fresh; ln -s /home/fulano/x "$d/enlace"; red "\$HOME in a link target"
fresh; ln -s /home/fulano/x "$tmp/w/enlace"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" enlace; red "\$HOME in a link target inside the tar"
fresh; echo "/home/fulano" >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 --mode=000 -czf "$d/p.tar.gz" f; red "a mode 000 file inside the tar.gz"
fresh; echo clean >"$d/cerrado"; chmod 000 "$d/cerrado"; red "a file that cannot be read"
# compressed files: they get opened, or red
fresh; echo "/home/fulano" | gzip >"$d/suelto.gz"; red "a loose .gz"
fresh; echo "/home/fulano" >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -cJf "$d/p.tar.xz" f; red "a .tar.xz"
fresh; echo "/home/fulano" | zstd -q >"$d/x.zst"; red "a .zst"
fresh; echo "/home/fulano" | bzip2 >"$d/x.bz2"; red "a .bz2"
fresh; echo "/home/fulano" >"$tmp/w/f"; (cd "$tmp/w" && zip -q "$d/x.zip" f); red "a zip"
fresh; echo "/home/fulano" >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/P.TAR" f; red "an upper-case .TAR"
fresh; printf '7z\274\257\047\034\000\004algo' >"$d/x.7z"; red "a compressed format it cannot open (7z)"
fresh; echo "not a gzip" >"$d/roto.tar.gz"; red "a tar.gz that cannot be opened"; grep -q 'could not be opened' "$tmp/s" && ok "and it says so" || bad "it did not say «could not be opened»"
fresh; echo clean >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -czf "$d/p.tar.gz" f; echo clean | xz >"$d/l.xz"; green "clean compressed files"
# nested: tar → tar.gz → tar with the file inside; and nested too deep
fresh; mkdir -p "$tmp/w/c"; echo "ruta /home/fulano/src" >"$tmp/w/c/f"; tar -C "$tmp/w/c" --owner=0 --group=0 -cf "$tmp/w/capa.tar" f
tar -C "$tmp/w" --owner=0 --group=0 -czf "$tmp/w/img.tar.gz" capa.tar; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/images.tar" img.tar.gz
red "inside tar → tar.gz → tar"; grep -q 'images.tar!img.tar.gz' "$tmp/s" && ok "and it says where" || bad "it did not say where: $(head -1 "$tmp/s")"
fresh; echo clean >"$tmp/w/f"; a=f; for i in $(seq 1 13); do tar -C "$tmp/w" --owner=0 --group=0 -cf "$tmp/w/n$i.tar" "$a"; a=n$i.tar; done; cp "$tmp/w/$a" "$d/"
red "nested too deep"; grep -q 'nested too deep' "$tmp/s" && ok "and it says so" || bad "it did not say «nested too deep»"
# the old variable names (TONATIUH_PRUEBA, TONATIUH_PRIVADOS) still work
fresh; echo 'hecho por mengano' >"$d/x.txt"
if env -u TONATIUH_TEST -u TONATIUH_PRIVATE_TERMS TONATIUH_PRUEBA=1 TONATIUH_PRIVADOS="mengano" "$R/release/clean.sh" "$d" >"$tmp/s" 2>&1; then bad "the old names TONATIUH_PRUEBA and TONATIUH_PRIVADOS no longer work"; else ok "the old names TONATIUH_PRUEBA and TONATIUH_PRIVADOS still work"; fi
# the real terms: without the test flag, TONATIUH_PRIVATE_TERMS does not count and the real $HOME is searched
fresh; echo "$HOME/algo" >"$d/x.txt"
if env -u TONATIUH_TEST -u TONATIUH_PRUEBA "$R/release/clean.sh" "$d" >"$tmp/s" 2>&1; then bad "without the test flag it should search the real \$HOME"; else ok "without the test flag, TONATIUH_PRIVATE_TERMS does not count: it searches the real terms"; fi
# the public repository's URL (build.sh links it into the binaries; its owner's handle may be one of the laptop's terms): with
# TONATIUH_REPO_URL, exactly that string passes, in content and inside tars at any depth; nothing else does, nor another case
url=https://example.com/fulano/tonatiuh/
core() { printf 'ELF\0%s\0docs\0' "$1" >"$2"; }
fresh; core "$url" "$d/core"; red "the repository URL without TONATIUH_REPO_URL"
fresh; core "$url" "$d/core"; TONATIUH_REPO_URL=$url green "the repository URL, exactly, with TONATIUH_REPO_URL"
fresh; core "$url" "$tmp/w/core"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$tmp/w/l.tar" core; gzip -n "$tmp/w/l.tar"
  tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/images.tar" l.tar.gz; TONATIUH_REPO_URL=$url green "the repository URL inside tar → tar.gz → binary"
fresh; core "$url" "$tmp/w/core"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" core; TONATIUH_REPO_URL=$url green "the repository URL in a raw tar"
fresh; core "$url and /home/fulano" "$d/core"; TONATIUH_REPO_URL=$url red "the repository URL plus \$HOME"
fresh; core "https://example.com/FULANO/tonatiuh/" "$d/core"; TONATIUH_REPO_URL=$url red "the URL in another case"
fresh; echo "fulano" >"$d/x.txt"; TONATIUH_REPO_URL=$url red "the user alone, with TONATIUH_REPO_URL"
# audit 0.4: the URL is allowed only in binaries (CONTRIBUTING.md), and only a real https repository URL exempts anything (R16, R17)
fresh; echo "see $url" >"$d/notes.txt"; TONATIUH_REPO_URL=$url red "the repository URL in a text file"
fresh; echo "ruta /home/fulano/src" >"$d/x.txt"; TONATIUH_REPO_URL=/home/fulano red "TONATIUH_REPO_URL that is not an https repository URL"
grep -q 'TONATIUH_REPO_URL' "$tmp/s" && ok "and it says why" || bad "it did not name TONATIUH_REPO_URL: $(head -1 "$tmp/s")"
fresh; core "${url%/*/}/other/" "$d/core"; TONATIUH_REPO_URL=${url%/*/}/ red "TONATIUH_REPO_URL with an owner and no repository (audit 0.5 S13)"
# audit 0.4, R11: each guard has a test that fails without it
fresh; echo clean >"$d/de-fulano.txt"; red "the user in the name of a loose file"
fresh; echo clean >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 --mode=000 -czf "$d/p.tar.gz" f; green "a clean mode 000 file inside the tar.gz"
fresh; printf '\037\213\010\000garbage' >"$d/roto.bin"; red "a gzip that cannot be opened"; grep -q 'roto.bin: could not be opened$' "$tmp/s" && ok "and it says so" || bad "it did not say «could not be opened»: $(head -1 "$tmp/s")"
# audit 0.4, R18: a zip member named «x» does not hide the others
fresh; echo clean >"$tmp/w/x"; echo "/home/fulano" >"$tmp/w/y.txt"; (cd "$tmp/w" && zip -q "$d/p.zip" x y.txt); red "a zip with a member named x and a dirty one"
# audit 0.4, R19: a folder that cannot be read is red
fresh; mkdir "$d/cerrada"; echo "/home/fulano" >"$d/cerrada/f"; chmod 000 "$d/cerrada"; red "a folder that cannot be read"
# audit 0.4, R20: archive metadata, data after a tar's end, containers it does not open, UTF-16 and base64
fresh; echo clean >"$tmp/w/de-fulano"; gzip "$tmp/w/de-fulano"; mv "$tmp/w/de-fulano.gz" "$d/a.gz"; red "the user in a gzip's stored name"
fresh; python3 -I -c 'import sys, zlib; c = zlib.compressobj(9, zlib.DEFLATED, -15); b = b"clean\n"; d = c.compress(b) + c.flush()
sys.stdout.buffer.write(b"\x1f\x8b\x08\x10\0\0\0\0\0\3" + b"/home/fulano\0" + d + zlib.crc32(b).to_bytes(4, "little") + len(b).to_bytes(4, "little"))' >"$d/c.gz"
red "\$HOME in a gzip's comment"
fresh; echo clean >"$tmp/w/f"; (cd "$tmp/w" && zip -q "$d/x.zip" f && echo "/home/fulano" | zip -qz "$d/x.zip"); red "\$HOME in a zip's comment"
fresh; echo clean >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" f; echo "/home/fulano" | gzip >>"$d/p.tar"; red "a gzip after the tar's end"
fresh; echo "/home/fulano" | gzip >"$tmp/w/data.gz"; (cd "$tmp/w" && ar rc "$d/x.a" data.gz); red "an ar archive (it does not open it)"
# cpio (newc, crc, odc), as an initramfs ships it: an early cpio, then a compressed one after its trailer; opened with cpio, both read
fresh; echo "/home/fulano" | gzip >"$tmp/w/data.gz"; (cd "$tmp/w" && echo data.gz | cpio -o -H newc 2>/dev/null >"$d/x.cpio"); red "\$HOME in a gzip inside a cpio"
grep -qF 'x.cpio!data.gz' "$tmp/s" && ok "and it says where inside the cpio" || bad "it did not say where inside the cpio: $(head -2 "$tmp/s")"
mkcpio() { (cd "$tmp/w" && printf '%s\n' "$@" | cpio -o -H newc 2>/dev/null); }   # mkcpio <member...> (from $tmp/w) > out
fresh; echo clean >"$tmp/w/f"; mkcpio f >"$d/x.cpio"; green "a clean cpio"
fresh; echo clean >"$tmp/w/f"; (cd "$tmp/w" && echo f | cpio -o -H odc 2>/dev/null >"$d/x.cpio"); green "a clean odc cpio"
fresh; mkdir -p "$tmp/w/kernel"; echo clean >"$tmp/w/kernel/fw"; echo clean >"$tmp/w/init"
{ mkcpio kernel kernel/fw; mkcpio init | zstd -q; } >"$d/initramfs8"; green "a clean initramfs (an early cpio and a zstd cpio after it)"
fresh; echo clean >"$tmp/w/fw"; echo "/home/fulano" >"$tmp/w/init"; { mkcpio fw; mkcpio init | zstd -q; } >"$d/initramfs8"; red "\$HOME in the compressed cpio after the first"
grep -qF 'initramfs8!(zst)!init' "$tmp/s" && ok "and it names the second cpio's member" || bad "it did not name the second cpio's member: $(head -2 "$tmp/s")"
fresh; echo clean >"$tmp/w/de-fulano"; mkcpio de-fulano >"$d/x.cpio"; red "the user in a member's name in a cpio"
fresh; echo clean >"$tmp/w/f"; { mkcpio f; printf '7z\274\257\047\034\000\004algo'; } >"$d/x.cpio"; red "a format it cannot open after the cpio's trailer"
fresh; mkdir -p "$tmp/w/s"; echo clean >"$tmp/w/f"; (cd "$tmp/w/s" && echo ../f | cpio -o -H newc 2>/dev/null >"$d/x.cpio"); red "a cpio member that climbs out («..»)"
fresh; mkdir -p "$tmp/w/real"; echo clean >"$tmp/w/real/x"; ln -s real "$tmp/w/l"; mkcpio real real/x l l/x >"$d/x.cpio"; red "a cpio member under a symlink member"
fresh; echo clean >"$tmp/w/f"; mkcpio f >"$d/x.cpio"
if TONATIUH_CPIO=/no/such/cpio "$R/release/clean.sh" "$d" >"$tmp/s" 2>&1; then bad "without cpio, a cpio should stay red"; else grep -q 'a compressed format it cannot open' "$tmp/s" && ok "without cpio, a cpio stays red (cannot open)" || bad "without cpio: $(head -2 "$tmp/s")"; fi
fresh; printf '\211LZO\000\r\n\032\nalgo' >"$d/x.lzo"; red "an lzop file (it does not open it)"
fresh; printf 'ruta /home/fulano/src' | iconv -t UTF-16LE >"$d/x.txt"; red "\$HOME in UTF-16"
fresh; printf 'ruta /home/fulano/src' | base64 >"$d/x.txt"; red "\$HOME in base64"
# audit 0.4, R22: under sudo the laptop's terms are the user who called sudo (its user and home), not root's
fresh; mkdir -p "$tmp/sudo"; printf '#!/bin/bash\ncase "$1" in -u) echo 0 ;; -un) echo root ;; *) exec /usr/bin/id "$@" ;; esac\n' >"$tmp/sudo/id"
printf '#!/bin/bash\necho "fulano:x:1000:1000::/home/fulano:/bin/bash"\n' >"$tmp/sudo/getent"; chmod +x "$tmp/sudo/id" "$tmp/sudo/getent"
as_sudo() { env -u TONATIUH_TEST -u TONATIUH_PRUEBA HOME=/root SUDO_USER=fulano PATH="$tmp/sudo:$PATH" "$R/release/clean.sh" "$d" >"$tmp/s" 2>&1; }
echo "a /root path, owned by root" >"$d/x.txt"; as_sudo && ok "under sudo, root and /root are not the laptop's terms" || bad "under sudo it looked for root: $(head -2 "$tmp/s")"
echo "ruta /home/fulano/src" >"$d/x.txt"; as_sudo && bad "under sudo it did not look for the invoking user's home" || ok "under sudo, the invoking user's home is red"
echo; [ "$failures" = 0 ] && echo "clean: all green" || echo "clean: $failures red"; exit "$failures"
