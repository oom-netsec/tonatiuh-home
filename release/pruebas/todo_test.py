import pathlib, re, subprocess, unittest

R = pathlib.Path(__file__).resolve().parents[2]
SHA = r"[0-9a-f]{40} # v[0-9.]+"
# Cada renglón de «jobs:» tiene que ser uno de estos. Lo demás (if, continue-on-error, env, strategy, needs, container, shell, uses nuevos…) es rojo:
# cambiaría lo que corre GitHub sin que todo.sh se entere. Un renglón nuevo a propósito se agrega aquí Y, si corre algo, en todo.sh.
RENGLONES = [r"", r"  [A-Za-z_][\w-]*:", r"    runs-on: ubuntu-24\.04", r"    timeout-minutes: \d+", r"    steps:", r"      - name: .+", r"        run: (?![|>]).+", r"        working-directory: [\w/.-]+",
             r"      - uses: actions/(checkout|setup-node|setup-go|setup-python|cache)@" + SHA, r"        with:", r"          persist-credentials: false", r"          fetch-depth: 0 # .*", r"          fetch-depth: 0",
             r"          node-version: \$\{\{ env\.NODE_VERSION \}\}", r"          go-version: \$\{\{ env\.GO_VERSION \}\}", r'          python-version: "3\.13"', r"          cache: (npm|false)", r"          cache-dependency-path: release/contrato/package-lock\.json",
             r"        if: hashFiles\('(backend/go\.sum|frontend/package-lock\.json)'\) != ''", r"          path: (\||~/\.cache/tonatiuh-producto/npm)", r"            ~/\.cache/tonatiuh-producto/(go|mod)", r"          key: [\w${}. '/()-]+"]
ANTES = '''name: ci
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
concurrency:
  group: ci-${{ github.ref }}
  cancel-in-progress: true
defaults:
  run:
    shell: bash
env:
  GO_VERSION: "X"
  NODE_VERSION: "X"
jobs:
'''


def del_flujo(texto):
    """(trabajo, carpeta, orden) de cada paso con «run», en orden. Error si hay algo que no entiende o no espera."""
    cabeza, _, resto = texto.partition("\njobs:\n")
    cabeza = re.sub(r'(_VERSION: )"[\d.]+"', r'\1"X"', "\n".join(l for l in cabeza.splitlines() if not l.startswith("#"))) + "\njobs:\n"
    if cabeza != ANTES:
        raise ValueError("cambió lo de antes de jobs: (disparadores, permisos, env, shell)")
    r, trabajo, paso = [], None, {}

    def cerrar():
        if "run" in paso:
            r.append((trabajo, paso.get("working-directory", "."), paso["run"]))
        paso.clear()
    for l in resto.splitlines():
        if not any(re.fullmatch(x, l) for x in RENGLONES):
            raise ValueError(f"renglón inesperado: {l!r}")
        if m := re.fullmatch(r"  ([\w-]+):", l):
            cerrar(); trabajo = m[1]
        elif l.startswith("      - "):
            cerrar()
        if l.startswith("        if: "):
            if "cache@" not in paso.get("uses", ""):
                raise ValueError("if en un paso que no es de caché")
        if m := re.fullmatch(r"(?:      - |        )(run|working-directory|uses): (.+)", l):
            paso[m[1]] = m[2]
    cerrar(); return r


FLUJO = (R / ".github/workflows/ci.yml").read_text()
TODO = (R / "release/ci/todo.sh").read_text()
LISTA = [tuple(l.split("|")) for l in subprocess.run([R / "release/ci/todo.sh", "--lista"], capture_output=True, text=True, check=True).stdout.splitlines()]


def igual(texto):
    try:
        return del_flujo(texto) == LISTA
    except ValueError:
        return False


class T(unittest.TestCase):
    def test_corren_lo_mismo(self):
        self.assertEqual(del_flujo(FLUJO), LISTA)
        self.assertEqual(list(dict.fromkeys(x[0] for x in LISTA)), ["contrato", "legado", "backend", "frontend", "release", "secretos"])

    def test_se_da_cuenta(self):
        paso = "      - name: app actual\n"
        for a, b in (("run: npm test", "run: npm test -- --solo"), ("        run: release/ci/secretos.sh\n", ""), ("working-directory: release/contrato\n      - name: Genera", "working-directory: contrato\n      - name: Genera"),
                     ("  secretos:\n", "  otro:\n"), ("  secretos:\n", "  secretos-2:\n"), (paso, "      - name: nuevo\n        run: echo hola\n" + paso), (paso, paso + "        if: false\n"), (paso, paso + "        if: ${{ github.actor == 'x' }}\n"),
                     (paso, paso + "        continue-on-error: true\n"), (paso, paso + "        env:\n          X: 1\n"), (paso, paso + "        shell: sh\n"), (paso, paso + "        timeout-minutes: 1\n"),
                     ("  legado:\n", "  legado:\n    if: false\n"), ("  legado:\n", "  legado:\n    continue-on-error: true\n"), ("  legado:\n", "  legado:\n    needs: [contrato]\n"), ("  legado:\n", "  legado:\n    env:\n      A: b\n"),
                     ('python-version: "3.13"', 'python-version: "3.14"'), ('GO_VERSION: "', 'OTRA: "1"\n  GO_VERSION: "'), ("run: legado/app/verificar.sh", "run: |\n          legado/app/verificar.sh"), ("shell: bash", "shell: sh"),
                     ("    branches: [main]", "    branches: [otra]"), ("  pull_request:\n", "")):
            self.assertIn(a, FLUJO); self.assertFalse(igual(FLUJO.replace(a, b, 1)), (a, b))

    def test_versiones(self):
        self.assertIn('python-version: "3.13"', FLUJO); self.assertIn("PYTHON=3.13", TODO)


unittest.main()
