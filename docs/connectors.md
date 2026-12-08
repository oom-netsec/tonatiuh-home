# How to add a connector

*Español: [es/conectores.md](es/conectores.md)*

Everything Tonatiuh reads, discovers or writes goes through a **connector**. The list is closed and compiled in: there are no hot-loaded or third-party connectors. Adding one is a PR that touches the contract, the collector, the core and their tests.

The code and the contract are written in Spanish, so identifiers below (`recolector`, `núcleo`, `ejecutor`, `noSabe`…) keep their names: *recolector* is the collector (it reads devices), *núcleo* the core (API, inventory, history), *ejecutor* the executor (the only one that writes).

This guide uses a real connector from the repo as its example, **`ipp`**: it reads a printer's status and ink levels over IPP (RFC 8011). It is small, read-only and has no secrets.

## 1. The rules that don't change

- **Reading never writes.** The collector only reads. Writing belongs to the **executor** alone, with a closed list, a PIN and the audit log (see §8).
- **No block in the configuration, off.** Only `descubrimiento`, `host`, `sondas` and `internet` run out of the box (plus `velocidad`, depending on the first-run answer). No other connector reaches the internet without its block.
- **A half-configured connector doesn't take the others down.** With an incomplete block it is `incompleto` and says what's missing; the rest start anyway.
- **What it doesn't know, it says.** What wasn't read is "unknown" (`null`), never a zero. Each connector declares in `noSabe` what it cannot know.
- **Discovering only proposes.** New things go to "to approve", never straight into the inventory.
- **The full rules** are at the top of `contrato/conectores.yaml`.

## 2. Its block in `contrato/conectores.yaml`

The contract comes first. This is the block for `ipp`:

```yaml
  ipp:
    version: 0.1.0
    fuentes: [impresora]
    reconoce: [{marca: cualquiera, modelo: IPP (RFC 8011), como: configuracion}]
    configuracion:
      recolector: {impresora.url: 'url?', impresora.ip: 'ip?'}
    secretos:
      recolector: []
    tope: {lecturaKb: 512, minimoS: 300}
    noSabe:
    - Lo que la impresora no publica por IPP
```

What each field is:

- **`fuentes`** (sources): the source ids it fills. A source belongs to a single connector, except `camaras`.
- **`reconoce`** (recognizes): which devices it understands. `como` is one of these:
  - `configuracion`: its address is in the configuration;
  - `inventario`: the device's stream type;
  - `propio`: the machine itself or the network.
- **`configuracion`**: per service (`recolector` and, if it writes, `ejecutor`), each field and its type. The types are `ip`, `puerto`, `url`, `huella`, `direccion`, `ruta`, `texto`, `mac`, `campos`, `lista`, `mapa` and `si`. A trailing `?` makes it optional; without `?` it is required, and if it's missing the connector is `incompleto`.
- **`secretos`** (secrets): the **names** of the secrets per service (`UPPER_SNAKE_CASE`, `?` if optional). Secrets are named, never shown: not in the API, the logs or the audit log.
- **`tope`** (limits):
  - `lecturaKb` is the largest delivery accepted; a bigger one is dropped and the status says so.
  - `minimoS` is how often it may deliver at most.
  - Keep `lecturaKb` at 512 unless you measure otherwise (`mayorKb` in `GET /ajustes/conectores` shows what it really delivers).
- **`noSabe`** (doesn't know): short sentences about what it can't know. Each one needs its text in `contrato/textos/es.yaml` and `en.yaml` under the key `conector.nosabe.<id>.<n>` (dashes in the id become `_`):

  ```yaml
  conector.nosabe.ipp.0: {datos: {}, texto: "Lo que la impresora no publica por IPP"}   # es.yaml
  conector.nosabe.ipp.0: "Whatever the printer doesn't publish over IPP"              # en.yaml
  ```

- **`escribe`** and **`descubre`**: only if it writes (§8) or discovers (`macs` or `ws-discovery`).

If the connector brings new data for the interface, add it to `contrato/openapi.yaml` too, with its example in `contrato/ejemplos/<operationId>.json`. `ipp` shows up in `GET /equipos/impresora`. The contract's rules are in `contrato/README.md`.

Check the contract:

```bash
cd release/contrato && npm ci && npm test && npm run generar
```

```bash
backend/generar.sh
```

`generar.sh` copies `conectores.yaml` into the backend and regenerates `internal/api/api.gen.go`.

## 3. The Go package

A connector's code lives in its own package under `backend/internal/modulos/`. `ipp` is in `backend/internal/modulos/casa/impresora.go`:

```go
// Impresora por IPP (RFC 8011): una sola petición, Get-Printer-Attributes. No imprime ni cambia nada.
type Impresora struct {
	URL string // http://<ip>:631/ipp/print
	IP  string
	H   *http.Client
}

func (i Impresora) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) { … }
```

A connector delivers in one of two ways (`backend/internal/recolector/motor.go`, `Modulo`):

- **`Leer`** (read): the collector calls it every `Cada` and delivers what it returns. This is the usual one: SNMP, HTTP or IPP.
- **`Correr`** (run): for data that arrives on its own (MQTT, syslog). It runs until the context is cancelled and delivers with `entregar(data, err)`.

What it returns is a type from `backend/internal/lectura`; for `ipp`, `lectura.DatosImpresora`. If your connector brings new data:

1. add the source constant (`lectura.Impresora = "impresora"`) and its `Datos…` type in `lectura.go`;
2. in `backend/internal/vivo/vivo.go`, add the source to the list `Recibir` accepts and a `case` that stores it in the snapshot (`f.Impresora`);
3. in `backend/internal/servidor`, answer its contract route from the snapshot (`Servidor.Impresora`).

Package rules:

- Put a **time limit** on everything (the `http.Client` has a `Timeout`) and a **size limit** on what you read (`io.LimitReader`). `ipp` reads at most 256 KB.
- Return errors, don't hide them: the engine puts them in the connector's status. A panic is caught and retried with growing backoff.
- Never put a secret in an error or a log.

## 4. How it is registered

In `backend/cmd/recolector/main.go`:

1. **Its block in `config`**, with the same names as in `conectores.yaml`:

   ```go
   Impresora *struct {
   	IP  string `json:"ip"`
   	URL string `json:"url"`
   } `json:"impresora"`
   ```

2. **Its builder in `armadores`**, which says when it is present (there's a block) and how to build its modules:

   ```go
   "ipp": {func(c config) bool { return c.Impresora != nil }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
   	x := c.Impresora
   	return []recolector.Modulo{{Fuente: lectura.Impresora, Cada: 5 * time.Minute, Tope: 20 * time.Second,
   		Leer: casa.Impresora{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Leer}}, nil
   }},
   ```

   Secrets arrive in the map `s` by name (`s["SW_USUARIO"]`). A `registro.Secreto` hides itself when printed, logged or serialized; call `.Valor()` only at the moment you authenticate.

3. **Its id in `orden`**, the list of all connectors. The test `TestCadaModuloLlevaLoDeSuConector` requires it to match `conectores.yaml`.

The engine gives each module its `Conector`, `LecturaKb` and `Minimo` from `conectores.yaml`; don't repeat them.

In `recolector.json`, whoever installs turns it on with its block:

```json
"impresora": {"ip": "192.0.2.6", "url": "http://192.0.2.6:631/ipp/print"}
```

## 5. Its simulator

Every connector is tested against a fake device, never a real one:

- **Small ones, inside the test, with `httptest`.** `ipp` builds a real IPP response (`respuestaIPP` in `backend/internal/modulos/casa/casa_test.go`) and serves it with `httptest.NewServer`.
- **Big ones, in their own `…falso` package**, which the end-to-end tests also use. Examples: `internal/snmp/agentefalso` (a switch over SNMPv3), `internal/controlador/ewcfalso` (the Wi-Fi controller) and `internal/modulos/tplink/tplinkfalso`.

For the real test with the compose, `release/pruebas` has network simulators. If your device is needed there, coordinate with Release.

Simulator and example data use documentation addresses only: IPs `192.0.2.0/24`, `198.51.100.0/24` and `203.0.113.0/24`, and MACs `00:00:5e:00:53:xx`. The guardian (`release/guardian/guardian.sh`) rejects anything else.

## 6. Its tests

Write the test first; it must fail before the code exists. At least:

- **The good read** against the simulator: `TestImpresora` checks status, inks and version.
- **The bad ones**: an empty, cut-off or foreign response, or an HTTP error code. Each one returns an error, never half the data.
- **What it doesn't know**: an unknown ink level comes out `nil`, not `0`.
- **A fuzz test** if you parse a binary or text format (`FuzzIPP`).
- **That it only reads**: the simulator rejects any request that isn't the read.

Then run everything:

```bash
backend/verde.sh
```

It runs the contract tests, checks that the generators are up to date, and runs `go vet`, `go test ./...` and the guardian. That includes `TestCadaModuloLlevaLoDeSuConector`, which checks that each module carries its connector's source, size limit and minimum interval, and the contract test that checks every `noSabe` has its text in both languages.

## 7. Configuration, secrets, limits and `noSabe`, in short

| What | Declared in | Used in |
|---|---|---|
| Configuration fields | `conectores.yaml` → `configuracion` | `config` in `cmd/recolector/main.go` (and `cmd/ejecutor` if it writes) |
| Secrets | `conectores.yaml` → `secretos` (names only) | Each service's secrets file (`NAME=value`, 0600); they arrive as `registro.Secreto` |
| Limits | `conectores.yaml` → `tope` | The engine applies them on its own |
| What it doesn't know | `conectores.yaml` → `noSabe` | `GET /ajustes/conectores`, with its text `conector.nosabe.<id>.<n>` |

What's missing is computed from the contract alone: `GET /ajustes/conectores` reports `incompleto` with the **names** of the missing fields and secrets, never their values.

## 8. If the connector writes

Writing is the only dangerous part, and it has its own path:

1. **Only the executor writes.** The collector never holds write credentials. The executor listens only on a Unix socket, only to the core, with signed requests (HMAC, `internal/firma`).
2. **Closed list.** What it may do is in a contract file:
   - `acciones.yaml` for switch ports;
   - `plantillas.yaml` and `bloqueos.yaml`;
   - or a single thing described under `escribe:` in `conectores.yaml` (for example `luz`, the light of `bambu`).

   Declare `escribe: [<list>]` in your connector, plus its `ejecutor` `configuracion` and `secretos`. Nothing outside the list.
3. **PIN.** Every write goes through a route with `x-pin: true` in `openapi.yaml`. The executor checks the PIN (5 failures lock it for 15 minutes for everyone) and answers 423 while locked.
4. **Audit log.** Every write is recorded: who, from where, what and how it ended, even if it failed. The vocabulary is in `contrato/textos/valores.yaml` (`asiento.que`), and the contract test requires an entry for every action and every PIN operation.
5. **Read back.** After writing, it reads again to check the change stuck. If it didn't, it says so; it never assumes.
6. **Protected ports.** Ports that are never touched, or only with a warning, are in each installation's `protegidos.json`. The executor applies them before any write.

A connector that writes also needs a simulator **that accepts writes**: the SNMP `agentefalso` records every write so the test can check exactly what changed and what didn't.
