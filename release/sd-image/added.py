"""What the build added to the SD image or changed in it, anywhere, against the pinned base image it was built from (audit 0.5 S2):
every regular file that is new or differs in its bytes is copied, at its relative path, into <dest>; what the base shipped untouched
stays out (Raspberry Pi OS's own files, its zone catalog among them). A new or changed symlink goes, with its target, into
<dest>/.added-names.txt, and so does every new folder (an empty one has nothing else to show) and new FIFO, socket or device.
The root's own run/, dev/, proc/ and sys/ are walked too: mount points, but what a build leaves there is on the card (verification 0.5 VS3).
check.sh's guardian reads <dest> with everything else it checks.
Usage: python3 -I added.py <base root> <image root> <dest>"""
import hashlib, os, shutil, stat, sys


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
        for d in dirs:
            r = os.path.normpath(os.path.join(rel, d)); q = os.path.join(base, r)
            if not os.path.islink(os.path.join(root, d)) and (os.path.islink(q) or not os.path.isdir(q)):
                links.append(f"{r}/")
        for n in files + [d for d in dirs if os.path.islink(os.path.join(root, d))]:
            p = os.path.join(root, n); r = os.path.normpath(os.path.join(rel, n)); q = os.path.join(base, r)
            st = os.lstat(p)
            if stat.S_ISLNK(st.st_mode):
                t = os.readlink(p)
                if not (os.path.islink(q) and os.readlink(q) == t):
                    links.append(f"{r} -> {t}")
                continue
            try:
                bs = os.lstat(q)
            except (FileNotFoundError, NotADirectoryError):   # new, or under what was a file in the base
                bs = None
            if not stat.S_ISREG(st.st_mode):
                if not (bs and stat.S_IFMT(bs.st_mode) == stat.S_IFMT(st.st_mode) and bs.st_rdev == st.st_rdev):
                    links.append(f"{r} (not a file: {stat.filemode(st.st_mode)[0]})")   # its name; it has no bytes to read
                continue
            same = bs is not None and stat.S_ISREG(bs.st_mode) and bs.st_size == st.st_size and digest(q) == digest(p)
            if not same:
                os.makedirs(os.path.join(dest, os.path.dirname(r)), exist_ok=True)
                shutil.copyfile(p, os.path.join(dest, r)); copied += 1
    with open(os.path.join(dest, ".added-names.txt"), "a") as o:
        o.write("".join(x + "\n" for x in links))
    print(f"{copied} files added or changed, {len(links)} other names")


if __name__ == "__main__":
    main(*sys.argv[1:4])
