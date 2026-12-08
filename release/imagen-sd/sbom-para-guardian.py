"""Una SBOM (SPDX JSON) lista para el guardián: un renglón por valor («ruta<TAB>valor»), sin los fileName del catálogo de zonas de
tzdata (usr/share/zoneinfo/, con right/ y posix/ debajo), que trae cientos de ciudades y no es un dato de nadie. Todo lo demás queda.
Uso: python3 -I sbom-para-guardian.py <sbom.spdx.json>   (escribe a la salida estándar)"""
import json, sys


def zona(ruta, valor):
    # solo el campo fileName, la diagonal tras zoneinfo y sin «..» (que saldría del catálogo)
    return ruta.endswith(".fileName") and isinstance(valor, str) and valor.startswith("usr/share/zoneinfo/") and ".." not in valor.split("/")


def andar(x, ruta):
    if isinstance(x, dict):
        for k, v in x.items():
            yield from andar(v, f"{ruta}.{k}")
    elif isinstance(x, list):
        for v in x:
            yield from andar(v, f"{ruta}[]")
    elif not zona(ruta, x):
        yield f"{ruta}\t{x}"


if __name__ == "__main__":
    for renglon in andar(json.load(open(sys.argv[1], encoding="utf-8")), ""):
        print(renglon)
