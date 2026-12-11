"""The byte after the first cpio archive (newc, crc or odc) and the zeros that pad it, where an initramfs puts the next one.
Fails (exit 1) on a broken header or a member that climbs out («..»); cpio itself refuses a member under a symlink member.
Used by release/clean.sh and release/sd-image/check.sh.   Usage: python3 -I cpio-end.py <file>   (prints the offset)"""
import sys
f = open(sys.argv[1], "rb"); o = 0
def up(x, a): return (x + a - 1) // a * a
while True:
    f.seek(o); m = f.read(6)
    if m in (b"070701", b"070702"):
        h = f.read(104); ns, fs, hl, a = int(h[88:96], 16), int(h[48:56], 16), 110, 4
    elif m == b"070707":
        h = f.read(70); ns, fs, hl, a = int(h[53:59], 8), int(h[59:70], 8), 76, 1
    else: sys.exit(1)
    name = f.read(ns).rstrip(b"\0")
    if name == b"TRAILER!!!": o = up(up(o + hl + ns, a) + fs, a); break
    if b".." in name.split(b"/"): sys.exit(1)
    o = up(up(o + hl + ns, a) + fs, a)
if o > f.seek(0, 2): sys.exit(1)
f.seek(o)
while c := f.read(65536):
    t = c.lstrip(b"\0"); o += len(c) - len(t)
    if t: break
print(o)
