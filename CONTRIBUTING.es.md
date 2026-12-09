# Cómo contribuir a Tonatiuh

[English](CONTRIBUTING.md)

¡Gracias por ayudar! Son bienvenidos los reportes de fallas, los arreglos, las traducciones, los manuales y los conectores de aparatos. Para algo grande (una pantalla nueva, un conector nuevo, un cambio en la API), abre primero un issue y acordamos el enfoque antes de que le dediques tiempo.

La excepción son los problemas de seguridad: nunca en un issue público. Lee [SECURITY.es.md](SECURITY.es.md).

## Cómo está organizado

| Carpeta | Qué hay |
|---|---|
| `contrato/` | El contrato OpenAPI: la única fuente de verdad de la API |
| `backend/` | Los servicios en Go (el núcleo, el descubridor, el recolector, el ejecutor…) |
| `frontend/` | La aplicación web en SvelteKit, su simulador y sus pruebas en navegador |
| `release/` | Las imágenes de contenedor, el instalador y el comando `tonatiuh` (POSIX `sh`), la imagen de SD, la matriz de pruebas y la CI en la laptop |
| `docs/` | Los manuales, en inglés; en español, en `docs/es/` |

**Los identificadores internos siguen en español** (funciones, variables, carpetas, guiones como `construir.sh` o `ensayar.sh`), igual que muchos comentarios viejos. Pasarlos al inglés está previsto para la 0.4. Mientras tanto, usa los nombres que ya usa el código de alrededor; los comentarios nuevos, los manuales y los mensajes de commit van en inglés.

## Qué necesitas

- Go (la versión de `backend/go.mod`) y gcc (las pruebas de Go corren con `-race`)
- Node.js 22 o posterior
- Python 3 y Bash
- Podman, solo para armar las imágenes de contenedor y el paquete

Los guiones guardan sus cachés en `~/.cache/tonatiuh-producto` y no instalan nada global. Las herramientas de versión fija (shellcheck, gitleaks, syft) las baja ahí `release/herramientas/traer.sh`, que comprueba cada una contra su SHA-256.

## Compilar y correr

```bash
cd frontend && npm ci && npm run simular   # el simulador: la aplicación web con datos de ejemplo, sin aparatos
```

```bash
cd frontend && npm run dev                 # la aplicación web en modo desarrollo
```

```bash
release/construir.sh                       # el paquete (imágenes de contenedor amd64 y arm64) en release/salida/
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

`release/ci/todo.sh` corre todo sobre un clon limpio del commit actual. Antes de cada versión, los mantenedores corren además `release/ensayar.sh`: arma el paquete dos veces (tiene que ser reproducible byte a byte) y lo instala, lo usa, reinicia y lo desinstala en cada distribución de Linux de la tabla del README, en VMs. Tú no necesitas correrlo.

Cada cambio trae una prueba que falla sin él. Si arreglas una falla, agrega la prueba que la habría detectado.

## El guardián y gitleaks

Tonatiuh corre en casas de personas, así que nada personal puede llegar a este repositorio: ni IPs ni MACs reales, nombres de redes, de personas o de aparatos, planos, llaves ni certificados. `release/guardian/guardian.sh` busca justo eso, y corre [gitleaks](https://github.com/gitleaks/gitleaks) (la versión fijada en `release/herramientas/traer.sh`) para los secretos:

```bash
release/guardian/guardian.sh --arbol .
```

En ejemplos, pruebas y manuales usa solo las direcciones de documentación (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) y las MACs `00:00:5E:00:53:xx`. Si una prueba de verdad necesita una dirección privada, permítela solo para ese archivo en `release/guardian/permitidos.txt` y explica por qué en el pull request.

El guardián también revisa cada commit de un pull request: los nombres y correos de autor y de quien hace el commit, y el mensaje, no pueden llevar la firma de un asistente de IA (tampoco sus líneas de coautoría) ni nada de una lista privada de datos personales que guardan los mantenedores. Tu propio nombre y correo están bien.

Los ganchos de git de `.githooks/` (pre-commit, commit-msg, pre-merge-commit y pre-push) corren el guardián en cada commit, merge y push. Están preparados para los equipos de los mantenedores (necesitan esa lista privada y exigen la identidad de los mantenedores para los commits hechos ahí), así que no necesitas activarlos. Basta con correr el guardián a mano como arriba; los mantenedores corren la CI completa, con los ganchos, al integrar, y tus commits conservan tu autoría.

## Commits y pull requests

- Mensajes de commit en inglés: una línea corta de resumen y, si no es obvio, el porqué.
- Usa el nombre y el correo de autor que quieras; sirve la dirección `noreply` de GitHub. Tus commits se integran con tu autoría. **No** hace falta firmar el Developer Certificate of Origin.
- Un tema por pull request, con sus pruebas y, si cambia lo que ve la gente, los manuales en los dos idiomas (`docs/` y `docs/es/`).
- Todo texto para el usuario tiene versión en inglés y en español: los diccionarios de la aplicación web en `frontend/`, y `t "<es>" "<en>"` en el instalador y el comando `tonatiuh`.
- Si cambias la API, cambia primero `contrato/`; el backend y el frontend se generan de él y se comprueban contra él.

Al contribuir, aceptas que tu contribución queda bajo la [Licencia Apache 2.0](LICENSE) del proyecto.

Sigue, por favor, nuestro [Código de conducta](CODE_OF_CONDUCT.es.md).
