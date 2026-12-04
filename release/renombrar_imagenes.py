"""Quita «localhost/» de los nombres de un docker-archive de podman y escribe la lista nombre → huella de sus capas.
Uso: renombrar_imagenes.py <entrada.tar> <salida.tar> <imagenes.txt>"""
import hashlib, io, json, sys, tarfile

entrada, salida, lista = sys.argv[1:]
with tarfile.open(entrada) as e, tarfile.open(salida, "w") as s:
    renglones = []
    for m in e:
        if m.name == "repositories":   # formato viejo, sobra
            continue
        if m.name == "manifest.json":
            man = json.load(e.extractfile(m))
            for i in man:
                i["RepoTags"] = [t.removeprefix("localhost/") for t in i["RepoTags"]]
                capas = json.load(e.extractfile(i["Config"]))["rootfs"]["diff_ids"]
                renglones.append(f'{i["RepoTags"][0]} {hashlib.sha256(chr(10).join(capas).encode()).hexdigest()}\n')
            b = json.dumps(man).encode(); m.size = len(b)
            s.addfile(m, io.BytesIO(b))
        else:
            s.addfile(m, e.extractfile(m) if m.isreg() else None)
open(lista, "w").writelines(sorted(renglones))
