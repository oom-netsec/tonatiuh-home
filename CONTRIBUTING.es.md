# Cómo contribuir a Tonatiuh

[English](CONTRIBUTING.md)

¡Gracias por ayudar! Son bienvenidos los reportes de fallas, los arreglos, las traducciones, los manuales y los conectores de aparatos. Para algo grande (una pantalla nueva, un conector nuevo, un cambio en la API), abre primero un issue y acordamos el enfoque antes de que le dediques tiempo.

La excepción son los problemas de seguridad: nunca en un issue público. Lee [SECURITY.es.md](SECURITY.es.md).

## Cómo está organizado

| Carpeta | Qué hay |
|---|---|
| `contract/` | El contrato OpenAPI: la única fuente de verdad de la API |
| `backend/` | Los servicios en Go (el núcleo, el descubridor, el recolector, el ejecutor…) |
| `frontend/` | La aplicación web en SvelteKit, su simulador y sus pruebas en navegador |
| `release/` | Las imágenes de contenedor, el instalador y el comando `tonatiuh` (POSIX `sh`), la imagen de SD, la matriz de pruebas y la CI en la laptop |
| `docs/` | Los manuales, en inglés; en español, en `docs/es/` |

**Todo está en inglés desde la 0.4**: los identificadores, la API, el contrato, la configuración y los guiones (`release/build.sh`, `release/rehearse.sh`…). [docs/glossary.md](docs/glossary.md) da el nombre en inglés de cada nombre en español de la 0.3; úsalo cuando encuentres un nombre viejo en un issue o en una instalación 0.3. Algunos comentarios viejos pueden seguir en español: tradúcelos cuando toques ese código. Los comentarios, los manuales y los mensajes de commit van en inglés.

## Qué necesitas

- Go (la versión de `backend/go.mod`) y gcc (las pruebas de Go corren con `-race`)
- Node.js 22 o posterior
- Linux con las herramientas de GNU, Python 3 y Bash (en macOS, corre los guiones en una VM o un contenedor de Linux)
- Podman, solo para armar las imágenes de contenedor y el paquete

Los guiones guardan sus cachés en `~/.cache/tonatiuh-producto` y no instalan nada global. Las herramientas de versión fija (shellcheck, gitleaks, syft) las baja ahí `release/tools/fetch.sh`, que comprueba cada una contra su SHA-256. Esas descargas son para Linux x86-64; en otra plataforma (arm64, por ejemplo) `fetch.sh` usa la copia de tu `PATH` si es esa versión exacta y, si no, te dice qué versión instalar.

## Compilar y correr

```bash
cd frontend && npm ci && npm run simulate  # el simulador: la aplicación web con datos de ejemplo, sin aparatos
```

```bash
cd frontend && npm run dev                 # la aplicación web en modo desarrollo
```

```bash
release/build.sh                       # el paquete (imágenes de contenedor amd64 y arm64) en release/output/
```

## Pruebas

No hay CI en la nube: la CI corre en una laptop, con los guiones de `release/ci/`. Antes de abrir un pull request, corre la parte que tocaste:

```bash
release/ci/backend.sh    # gofmt, go vet, las pruebas con -race, govulncheck y lo generado contra el contrato
```

```bash
release/ci/frontend.sh   # npm audit, lint, tipos, pruebas unitarias, la compilación y su presupuesto de tamaño
```

```bash
release/ci/release.sh    # shellcheck, las pruebas del instalador y la CLI, y todo lo de release/ que no necesita contenedores ni VMs
```

`release/ci/all.sh` es para los mantenedores: corre todo lo anterior más el guardián sobre el historial con una lista privada de datos personales, en un clon limpio, y se detiene de inmediato sin esa lista o sin los ganchos. No lo necesitas; los tres guiones de arriba y el guardián (abajo) son la CI de quien contribuye. Antes de cada versión, los mantenedores corren además `release/rehearse.sh`: arma el paquete dos veces (tiene que ser reproducible byte a byte) y lo instala, lo usa, reinicia y lo desinstala en cada distribución de Linux de la tabla del README, en VMs. Tú no necesitas correrlo.

Cada cambio trae una prueba que falla sin él. Si arreglas una falla, agrega la prueba que la habría detectado.

### Cómo se publica una versión (mantenedores)

Cuatro cosas nunca viven en el repositorio; cada mantenedor las guarda fuera de él:

- `TONATIUH_BLOCKLIST`: el archivo con los datos personales que busca el guardián.
- `TONATIUH_REPO_URL`: la URL del repositorio público, terminada en `/` (guardada como `repo-url.txt` junto a la lista negra). `build.sh` la enlaza en los binarios; de ella el núcleo saca los enlaces a las guías (`docsBase`) y el de «Reportar un aparato». Una versión se arma con ella: `rehearse.sh` se detiene sin ella y `build.sh` rechaza una mal formada. Las compilaciones de desarrollo y de CI van sin ella: esos enlaces simplemente no aparecen. El guardián permite exactamente esa URL, y la de su sitio de Pages (`https://<dueño>.github.io/<repositorio>/`), en cualquier archivo, con una ruta después; el usuario del dueño en cualquier otro lado sigue en rojo, y sin la variable el guardián lo dice.

- `TONATIUH_FROM`: el `tonatiuh-0.3.1.tar.gz` sellado (su suma está fijada en `release/matrix/from-0.3.1.sha256`), desde el que actualizan las celdas de actualización de la matriz.
- `TONATIUH_FROM_04`: el `tonatiuh-0.4.0.tar.gz` publicado (su suma está fijada en `release/matrix/from-0.4.0.sha256`), desde el que actualizan las celdas `update04` de la matriz.
- `TONATIUH_FROM_02`: el `tonatiuh-0.2.0.tar.gz` armado desde la etiqueta `v0.2.0` con su propio `release/construir.sh` (un dato de prueba, nunca publicado: el archivo de esa Release se retiró; su suma está fijada en `release/matrix/from-0.2.0.sha256`), con el que empiezan las celdas `getupdate02` de la matriz.

En orden, con las cinco exportadas (`export TONATIUH_REPO_URL="$(cat <carpeta privada>/repo-url.txt)"`), sobre un árbol ya confirmado y con `sudo` sin contraseña (la imagen de la SD se arma y se revisa con dispositivos loop):

1. `release/rehearse.sh`: en un clon limpio del commit, la CI, dos compilaciones que tienen que ser idénticas, la matriz, y luego la imagen de la SD de ese paquete (`release/sd-image/build.sh`), su revisión (`release/sd-image/check.sh`) y las dos celdas sin red (`release/sd-image/offline-test.sh`, en una red con router y con `--no-router`). Solo si todo sale en verde deja el sello `release/output/rehearsed-<commit>` (nombra el paquete, la imagen, las dos celdas sin red y los resultados de la matriz) y, junto a él, el paquete probado, la imagen, la lista de paquetes del motor de la imagen (`.engine.txt`), sus archivos `.sha256`, `get.sh` y los resultados de la matriz (`result-<x.y>.md`).
2. `release/assemble.sh release/output <carpeta nueva>`: los archivos de la Release en una carpeta: el paquete y la imagen con sus `.sha256`, el `.engine.txt`, `get.sh`, la llave pública de las versiones y un solo `SHA256SUMS` sobre el paquete, la imagen y `get.sh`. Rechaza un paquete o una imagen que el sello no nombra, un sello sin las dos celdas sin red en verde, o resultados de la matriz distintos de los que el sello nombra, e imprime la orden para firmar.
3. El dueño firma con esa orden: `release/sign.sh <llave privada de las versiones> <carpeta>/tonatiuh-<versión>.tar.gz <carpeta>/tonatiuh-<versión>-raspberrypi-arm64.img.xz <carpeta>/get.sh <carpeta>/SHA256SUMS`, que deja un `.sig` junto a cada uno.
4. El sitio de los manuales, antes de la Release: `npm ci` en `release/docs-site`, luego `node release/docs-site/site.mjs <salida> <versión> "$TONATIUH_REPO_URL"` y `release/docs-site/publish.sh <salida> <checkout de gh-pages> <versión>`. Primero pasa el guardián con la lista negra sobre el sitio armado, luego pone `v<versión>/` en el checkout y hace el commit; imprime la orden para subirlo, y subirlo es del dueño. Ya subido, abre `https://<dueño>.github.io/<repositorio>/v<versión>/index.html` y `user.html`: la Ayuda y las guías de equipos de esta versión enlazan ahí, así que el sitio tiene que contestar antes de que nadie pueda instalarla.
5. Todos los archivos de esa carpeta, los `.sig` incluidos, se suben a la Release `v<versión>` de GitHub: `get.sh` baja de ahí `SHA256SUMS` y `SHA256SUMS.sig`, y sin ellos no instala nada.

La URL es la única cadena de la lista negra que se permite en lo publicado, y solo exacta: en binarios, donde `clean.sh` y el guardián quitan esa cadena exacta (con mayúsculas y todo) antes de buscar, y en el sitio de los manuales, cuyas páginas enlazan al repositorio, donde `publish.sh` la quita de cada archivo antes de que el guardián los lea. Cualquier otra cosa de la lista sigue en rojo, y en el texto del propio repositorio la URL nunca se permite.

## El guardián y gitleaks

Tonatiuh corre en casas de personas, así que nada personal puede llegar a este repositorio: ni IPs ni MACs reales, nombres de redes, de personas o de aparatos, planos, llaves ni certificados. `release/guardian/guardian.sh` busca justo eso, y corre [gitleaks](https://github.com/gitleaks/gitleaks) (la versión fijada en `release/tools/fetch.sh`) para los secretos:

```bash
release/guardian/guardian.sh --tree .
```

En ejemplos, pruebas y manuales usa solo las direcciones de documentación (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) y las MACs `00:00:5E:00:53:xx`. Si una prueba de verdad necesita una dirección privada, permítela solo para ese archivo en `release/guardian/allowlist.txt` (`network-file`, siempre con su `/prefijo`) y explica por qué en el pull request.

Una captura (PNG) solo puede llevar la imagen misma: los bloques IHDR, PLTE, tRNS, IDAT, IEND, gAMA, cHRM, sRGB y pHYs, y nada después de la imagen. Texto, fechas, perfiles de color y cualquier otra cosa se rechazan, y el guardián nombra el bloque (`png-chunk:tIME`): vuelve a guardar la imagen sin metadatos.

La lista de permitidos nunca se autoriza a sí misma. Un commit se juzga solo con las reglas que ya tenían él y su padre, así que una regla vale desde el commit siguiente: primero la regla, luego el archivo que cubre. Todo cambio a `allowlist.txt` (o a `release/guardian/allowlist-baseline`) necesita una línea `Allowlist-change: <motivo>` en su mensaje de commit, para que el mantenedor lo vea. La historia anterior a la línea base (el commit que agregó `allowlist-baseline` por primera vez, fijado ahí por su hash) se revisó con la regla de antes y se juzga con ella. Un commit que no viene ni después de la línea base ni de esa historia revisada, como una rama empezada antes de la línea base y unida después con `main`, se rechaza (`off-baseline`): rebasa tu rama sobre `main`. Los mantenedores pueden fijar una rama del equipo de ese tipo como `accepted <hash>` en `allowlist-baseline` (con su línea `Allowlist-change:`): deja de rechazarse, y todo lo que alcanza se sigue juzgando con las reglas de hoy. Una fusión se juzga con las reglas de la rama que la recibe, así que una fusión que trae una regla junto con el archivo que cubre se rechaza: avanza (fast-forward) a una rama que ya tenga la regla, o trae primero la regla en su propio commit.

El guardián también revisa cada commit de un pull request. Tu propio nombre y correo están bien; cuando el guardián rechaza algo, dice la regla, nunca lo que coincidió:

| Regla | Qué significa |
|---|---|
| `identity-ai` | el autor o quien hace el commit es un asistente de IA (su nombre, la dirección noreply de su empresa o su cuenta bot) |
| `identity-blocklist` | una palabra o un campo del nombre o del correo está en la lista privada de datos personales de los mantenedores |
| `identity-ip`, `identity-mac` | el correo lleva una IP privada o una MAC (a menudo una dirección `usuario@equipo` que generó la máquina: configura `user.email`) |
| `ai`, o `message:…` con `blocklist`, `private-ip` o `mac` | lo mismo en el mensaje del commit; la línea de coautoría de un asistente también cuenta |

Lo que el guardián no lee a propósito: una red privada 10.x escrita como tres números sueltos (`10.a.b`), porque así se escriben las versiones (`10.6.109`, macOS `10.15.7`) y el árbol está lleno de ellas; con `*` o un prefijo (`10.a.b.*`, `10.a.b/24`) sí la ve.

Si crees que un rechazo está mal, dilo en el pull request; los mantenedores pueden revisarlo sin que les cuentes nada privado.

Los ganchos de git de `.githooks/` (pre-commit, commit-msg, pre-merge-commit y pre-push) corren el guardián en cada commit, merge y push. Son para los equipos de los mantenedores (necesitan esa lista privada y exigen la identidad de los mantenedores en todo commit hecho ahí), así que no los actives. Basta con correr el guardián a mano como arriba.

## Commits y pull requests

- Mensajes de commit en inglés: una línea corta de resumen y, si no es obvio, el porqué.
- Usa el nombre y el correo de autor que quieras; sirve la dirección `noreply` de GitHub. **No** hace falta firmar el Developer Certificate of Origin.
- Las contribuciones llegan solo como pull requests, y un mantenedor las integra en su equipo, con tu autoría (nunca con los botones de GitHub, que no corren nada). Los commits de merge están desactivados en el repositorio.
- Un tema por pull request, con sus pruebas y, si cambia lo que ve la gente, los manuales en los dos idiomas (`docs/` y `docs/es/`).
- Todo texto para el usuario tiene versión en inglés y en español: los diccionarios de la aplicación web en `frontend/`, y `t "<es>" "<en>"` en el instalador y el comando `tonatiuh`.
- Si cambias la API, cambia primero `contract/`; el backend y el frontend se generan de él y se comprueban contra él.

## Para los mantenedores

- Activa los ganchos (`git config core.hooksPath .githooks`) y exporta `TONATIUH_BLOCKLIST` y `TONATIUH_REPO_URL` en cada commit, merge y push (los README enlazan al repositorio y a su sitio de manuales).
- Haz commit con `TZ=UTC` (por ejemplo, `export TZ=UTC` en la terminal desde la que haces commit): git guarda el desfase UTC de tu equipo en las fechas de cada commit, y ese desfase es tu zona horaria. pre-commit y pre-push rechazan cualquier otro desfase en los commits hechos en tu equipo.
- Todo commit hecho en tu equipo debe tener la identidad del mantenedor como autor y como quien hace el commit: pre-commit lo revisa, y pre-push lo revisa otra vez para lo que se saltó pre-commit (`--no-verify`, cherry-pick, rebase, `am`).
- Nunca integres un pull request con los botones *merge*, *rebase* o *squash* de GitHub: no corren el guardián, y la CI vive en tu laptop. Intégralo en tu equipo: `git fetch origin pull/N/head:refs/pull/N/head`, corre `release/guardian/guardian.sh --blocklist "$TONATIUH_BLOCKLIST" --range main..refs/pull/N/head`, avanza `main` hasta él (`git merge --ff-only refs/pull/N/head`; si no está encima de `main`, pídele a quien contribuye que haga rebase: si lo haces tú, salen commits nuevos que ya no son los del pull request), corre `release/ci/all.sh` y haz push. pre-push solo exime una identidad ajena en commits que `origin` mismo tiene como ese pull request, así que los commits de quien contribuye pasan por el guardián con su autoría y no se confunden con los tuyos. Nunca vuelvas a hacer el commit del cambio de alguien con tu identidad, ni el tuyo con la suya.

Al contribuir, aceptas que tu contribución queda bajo la [Licencia Apache 2.0](LICENSE) del proyecto.

Sigue, por favor, nuestro [Código de conducta](CODE_OF_CONDUCT.es.md).
