"""What the build added to the SD image or changed in it, anywhere, against the pinned base image it was built from (audit 0.5 S2):
every regular file that is new or differs in its bytes is copied, at its relative path, into <dest>; what the base shipped untouched
stays out (Raspberry Pi OS's own files, its zone catalog among them). A new or changed symlink goes, with its target, into
<dest>/.added-symlinks.txt. check.sh's guardian reads <dest> with everything else it checks.
Usage: python3 -I added.py <base root> <image root> <dest>"""
import hashlib, os, shutil, stat, sys

SKIP = {"proc", "sys", "dev", "run"}   # mount points: empty in an image


def digest(p):
    h = hashlib.sha256()
    with open(p, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.digest()


def main(base, image, dest):
    links, copied = [], 0
    for root, dirs, files in os.walk(image):
        rel = os.path.relpath(root, image)
        if rel == ".":
            dirs[:] = [d for d in dirs if d not in SKIP]
        for n in files + [d for d in dirs if os.path.islink(os.path.join(root, d))]:
            p = os.path.join(root, n); r = os.path.normpath(os.path.join(rel, n)); q = os.path.join(base, r)
            st = os.lstat(p)
            if stat.S_ISLNK(st.st_mode):
                t = os.readlink(p)
                if not (os.path.islink(q) and os.readlink(q) == t):
                    links.append(f"{r} -> {t}")
                continue
            if not stat.S_ISREG(st.st_mode):
                continue
            try:
                bs = os.lstat(q)
                same = stat.S_ISREG(bs.st_mode) and bs.st_size == st.st_size and digest(q) == digest(p)
            except FileNotFoundError:
                same = False
            if not same:
                os.makedirs(os.path.join(dest, os.path.dirname(r)), exist_ok=True)
                shutil.copyfile(p, os.path.join(dest, r)); copied += 1
    with open(os.path.join(dest, ".added-symlinks.txt"), "a") as o:
        o.write("".join(x + "\n" for x in links))
    print(f"{copied} files added or changed, {len(links)} symlinks")


if __name__ == "__main__":
    main(*sys.argv[1:4])
