# Cómo agregar un conector

*English: [../connectors.md](../connectors.md)*

Todo lo que Tonatiuh lee, descubre o escribe pasa por un **conector**. La lista es cerrada y se compila dentro: no hay conectores cargados en caliente ni de terceros. Agregar uno es un PR que toca el contrato, el recolector, el núcleo, el catálogo de aparatos y sus pruebas.

Desde 0.4 el código y el contrato están en inglés: el *collector* (recolector) lee los aparatos, el *core* (núcleo) lleva la API, el inventario y el historial, y el *executor* (ejecutor) es el único que escribe. Si te encuentras un nombre viejo en español (`recolector`, `noSabe`, `conectores.yaml`…), [glossary.md](../glossary.md) dice cuál es su nombre en inglés.

Esta guía usa como ejemplo un conector real del repo, **`ipp`**: lee el estado y las tintas de una impresora por IPP (RFC 8011). Es chico, solo lee y no tiene secretos.

## 1. Las reglas que no cambian

- **Leer no escribe.** El recolector solo lee. Escribir es solo del **ejecutor**, con una lista cerrada, PIN y bitácora (ver §9).
- **Sin su bloque en la configuración, apagado.** Solo `discovery`, `host`, `probes` e `internet` corren de fábrica (y `speedtest`, según el primer arranque). Ningún otro sale a internet sin su bloque.
- **Un conector a medias no tumba a los demás.** Con el bloque incompleto queda `incomplete` y dice qué le falta; los demás arrancan igual.
- **Lo que no sabe se dice.** Lo que no se leyó es «no se sabe» (`null`), nunca un cero. Cada conector declara en `unknowns` lo que no puede saber.
- **Descubrir solo propone.** Lo nuevo va a «por aprobar», nunca al inventario solo.
- **Nunca se promete más de lo probado.** Su entrada en el catálogo de aparatos dice `verified` solo después de una prueba real (§7).
- **Las reglas completas** están al principio de `contract/connectors.yaml`.

## 2. El bloque en `contract/connectors.yaml`

El contrato va primero. Este es el bloque de `ipp`:

```yaml
  ipp:
    version: 0.1.0
    sources: [printer]
    recognizes: [{brand: any, model: IPP (RFC 8011), how: configuration}]
    configuration:
      collector: {printer.url: 'url?', printer.ip: 'ip?'}
    secrets:
      collector: []
    limit: {readingKb: 512, minIntervalS: 300}
    unknowns:
    - What the printer does not publish over IPP
```

Qué es cada campo:

- **`sources`** (fuentes): los ids de fuente que llena. Una fuente es de un solo conector, salvo `cameras`.
- **`recognizes`** (reconoce): qué aparatos entiende. `how` es uno de estos:
  - `configuration`: su dirección está en la configuración;
  - `inventory`: el tipo de flujo del aparato;
  - `own`: la máquina misma o la red.
- **`configuration`**: por servicio (`collector` y, si escribe, `executor`), el campo y su tipo. Los tipos son `ip`, `port`, `url`, `fingerprint`, `address`, `path`, `text`, `mac`, `fields`, `list`, `map` y `yes`. Con `?` al final es opcional; sin `?` es obligatorio, y si falta el conector queda `incomplete`.
- **`secrets`** (secretos): los **nombres** de los secretos por servicio (`MAYUSCULAS_CON_GUION_BAJO`, `?` si es opcional). Los secretos se nombran, nunca se enseñan: ni en la API, ni en los logs, ni en la bitácora.
- **`limit`** (tope):
  - `readingKb` es la entrega más grande que se acepta; una de más se descarta y el estado lo dice.
  - `minIntervalS` es lo más seguido que entrega.
  - Pon `readingKb` en 512 salvo que midas otra cosa (`largestKb` en `GET /settings/connectors` dice cuánto entrega de verdad).
- **`unknowns`** (lo que no sabe): frases cortas de lo que no sabe. Cada una lleva su texto en `contract/texts/en.yaml` (la misma frase, igualita) y `es.yaml` con la clave `connector.unknowns.<id>.<n>` (los guiones del id pasan a `_`):

  ```yaml
  connector.unknowns.ipp.0: "What the printer does not publish over IPP"                     # en.yaml
  connector.unknowns.ipp.0: {data: {}, text: "Lo que la impresora no publica por IPP"}     # es.yaml
  ```

- **`writes`** y **`discovers`**: solo si escribe (§9) o descubre (`macs` o `ws-discovery`).

Si el conector trae datos nuevos para la interfaz, súmalos también a `contract/openapi.yaml`, con su ejemplo en `contract/examples/<operationId>.json`. `ipp` se ve en `GET /devices/printer`. Las reglas del contrato están en `contract/README.md`.

Comprueba el contrato:

```bash
cd release/contract && npm ci && npm test && npm run generate
```

```bash
backend/generate.sh
```

`generate.sh` copia `connectors.yaml` y `devices.yaml` dentro del backend y regenera `internal/api/api.gen.go`.

## 3. El paquete en Go

El código de un conector vive en su paquete, debajo de `backend/internal/modules/`. `ipp` está en `backend/internal/modules/home/printer.go`:

```go
// Printer over IPP (RFC 8011): a single request, Get-Printer-Attributes. It doesn't print or change anything.
type Printer struct {
	URL string // http://<ip>:631/ipp/print
	IP  string
	H   *http.Client
}

func (i Printer) Read(ctx context.Context, _ reading.Orders) (any, error) { … }
```

Un conector entrega por una de dos vías (`backend/internal/collector/engine.go`, `Module`):

- **`Read`** (leer): el recolector lo llama cada `Every` y entrega lo que devuelve. Es lo normal: SNMP, HTTP o IPP.
- **`Run`** (correr): para lo que llega solo (MQTT, syslog). Corre hasta que se cancela el contexto y entrega con `deliver(data, err)`.

Lo que devuelve es un tipo de `backend/internal/reading`; para `ipp`, `reading.PrinterData`. Si tu conector trae datos nuevos:

1. agrega la constante de la fuente (`reading.Printer = "printer"`) y su tipo `…Data` en `reading.go`;
2. en `backend/internal/live/live.go`, agrega la fuente a la lista que acepta `Receive` y un `case` que la guarde en la foto (`f.Printer`);
3. en `backend/internal/server`, contesta su ruta del contrato desde la foto (`Server.Printer`).

Reglas del paquete:

- Ponle **tope de tiempo** a todo (el `http.Client` lleva `Timeout`) y **tope de tamaño** a lo que lee (`io.LimitReader`). `ipp` lee a lo más 256 KB.
- Un error se devuelve, no se esconde: el motor lo pone en el estado del conector. Un pánico se atrapa y se reintenta con espera creciente.
- Nunca pongas un secreto en un error ni en un log.

## 4. Cómo se registra

En `backend/cmd/collector/main.go`:

1. **Su bloque en `config`**, con los mismos nombres que en `connectors.yaml`:

   ```go
   Printer *struct {
   	IP  string `json:"ip"`
   	URL string `json:"url"`
   } `json:"printer"`
   ```

2. **Su armador en `builders`**, que dice cuándo está presente (hay bloque) y cómo arma sus módulos:

   ```go
   "ipp": {func(c config) bool { return c.Printer != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
   	x := c.Printer
   	return []collector.Module{{Source: reading.Printer, Every: 5 * time.Minute, Limit: 20 * time.Second,
   		Read: home.Printer{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Read}}, nil
   }},
   ```

   Los secretos llegan en el mapa `s` por su nombre (`s["SW_USER"]`). Un `logging.Secret` se oculta solo al imprimirse, registrarse o serializarse; `.Value()` se usa solo al momento de autenticarse.

3. **Su id en `order`**, la lista de todos los conectores. La prueba `TestEveryModuleCarriesOfItsConnector` exige que sea la misma de `connectors.yaml`.

El motor le pone a cada módulo su `Connector`, su `ReadingKb` y su `Min`, sacados de `connectors.yaml`; no los repitas.

Quien instala lo enciende con su bloque: en «Agregar aparato» (el núcleo lo guarda en `settings/connectors.json`), o a mano en `collector.json`:

```json
"printer": {"ip": "192.0.2.6", "url": "http://192.0.2.6:631/ipp/print"}
```

## 5. Su simulador

Cada conector se prueba contra un aparato de mentira, nunca contra uno real:

- **Lo chico, en la misma prueba, con `httptest`.** `ipp` arma una respuesta IPP de verdad (`ippResponse` en `backend/internal/modules/home/home_test.go`) y la sirve con `httptest.NewServer`.
- **Lo grande, en su propio paquete `fake…`**, que también usan las pruebas de punta a punta. Ejemplos: `internal/snmp/fakeagent` (un switch por SNMPv3), `internal/controller/fakeewc` (el controlador Wi-Fi) e `internal/modules/tplink/faketplink`.

Para la prueba real con el compose, `release/tests` trae simuladores de red. Si tu aparato hace falta ahí, se coordina con Release.

Los datos de los simuladores y de los ejemplos usan solo direcciones de documentación: IP `192.0.2.0/24`, `198.51.100.0/24` y `203.0.113.0/24`, y MAC `00:00:5e:00:53:xx`. El guardián (`release/guardian/guardian.sh`) rechaza cualquier otra.

## 6. Sus pruebas

Escribe la prueba primero; tiene que fallar antes del código. Como mínimo:

- **La lectura buena** contra el simulador: `TestPrinter` comprueba estado, tintas y versión.
- **Lo malo**: respuesta vacía, cortada, de otro tipo o con un código HTTP de error. Cada una devuelve un error, nunca datos a medias.
- **Lo que no sabe**: un nivel de tinta desconocido sale `nil`, no `0`.
- **Un fuzz** si interpretas un formato binario o de texto (`FuzzIpp`).
- **Que solo lee**: el simulador rechaza cualquier petición que no sea la de leer.

Y corre todo:

```bash
backend/green.sh
```

Pasa el contrato, comprueba que los generadores estén al día y corre `go vet`, `go test ./...` y el guardián. También corre `TestEveryModuleCarriesOfItsConnector`, que revisa que cada módulo lleve la fuente, el tope y el mínimo de su conector; la prueba del contrato que revisa que cada frase de `unknowns` tenga su texto en los dos idiomas; y `TestCatalogFollowsTheContract` (§7).

## 7. Su entrada en el catálogo de aparatos

La gente llega a un conector por el aparato que tiene. `contract/devices.yaml` es el catálogo que busca «Agregar aparato» (`GET /connectors/devices`): una entrada por marca y familia, con el conector que la lee. Un conector nuevo agrega ahí sus entradas:

```yaml
  ipp_printer:
    brand: "any"
    family: "Network printers (IPP)"
    models: ["*"]
    connector: ipp
    verified: {level: hardware, testedOn: "a network printer", tonatiuh: "0.2"}
    guide: docs/devices/printers.md#ipp
    sees:
    - "State, and ink or toner levels"
    misses:
    - "Print jobs and their content: not read"
    steps:
    - "Make sure IPP is on (it usually is)"
    - "In “Add device”, fill in its address, then press “Test connection”"
```

- **`models`**: patrones glob, sin distinguir mayúsculas. Las familias de una marca no se enciman y su comodín `*` va después de ellas (`TestFirstMatchIsTheModelsFamily` lo revisa), así que la primera entrada que coincide es la familia del modelo.
- **`guide`**: `docs/devices/<archivo>.md#<ancla>`. Escribe esa sección de la guía en inglés, y su copia en español con el mismo nombre de archivo en `docs/es/devices/` y la misma ancla. La guía dice paso a paso cómo crear el usuario de solo lectura.
- **`sees`**, **`misses`** y **`steps`** (lo que se ve, lo que no y los pasos): cada frase va también en `contract/texts/en.yaml` (el mismo inglés) y `es.yaml`, con la clave `device.<id>.sees|misses|steps.<i>`.
- **`verified`**: no lo pongas hasta que el aparato se haya probado de verdad. Se llena solo después de una prueba real, con el nivel (`hardware`, `vendor_software`, `recorded` o `community`), en qué se probó y con qué versión de Tonatiuh. Un conector que todavía no se compila va en `upcoming` y no tiene nada verificado.

`TestCatalogFollowsTheContract` (`backend/internal/devices/devices_test.go`) revisa todo esto, y que el catálogo no lleve direcciones.

La matriz de compatibilidad, `docs/devices/README.md` (y `docs/es/devices/README.md`), se genera del catálogo con `release/device_matrix.py`. **Nunca se edita a mano**: se cambia el catálogo y se corre el guion. `release/device_matrix.py --check`, que corre el release, falla si la matriz está vieja o si falta en inglés o en español un ancla de guía del catálogo.

## 8. Configuración, secretos, topes y `unknowns`, en resumen

| Qué | Dónde se declara | Dónde se usa |
|---|---|---|
| Campos de configuración | `connectors.yaml` → `configuration` | `config` en `cmd/collector/main.go` (y `cmd/executor` si escribe) |
| Secretos | `connectors.yaml` → `secrets` (solo nombres) | El archivo de secretos de cada servicio (`NOMBRE=valor`, 0600); llegan como `logging.Secret` |
| Topes | `connectors.yaml` → `limit` | El motor los aplica solo |
| Lo que no sabe | `connectors.yaml` → `unknowns` | `GET /settings/connectors`, con su texto `connector.unknowns.<id>.<n>` |
| Qué aparatos lee | `devices.yaml` → sus entradas | «Agregar aparato» y la matriz generada |

Lo que falta se calcula solo del contrato: `GET /settings/connectors` dice `incomplete` con los **nombres** de los campos y secretos que faltan, nunca su valor.

## 9. Si el conector escribe

Escribir es lo único peligroso, y tiene su propio camino:

1. **Solo el ejecutor escribe.** El recolector nunca tiene credenciales de escritura. El ejecutor escucha solo en un socket Unix, solo al núcleo, con peticiones firmadas (HMAC, `internal/signing`).
2. **Lista cerrada.** Lo que puede hacer está en un archivo del contrato:
   - `actions.yaml` para los puertos del switch;
   - `templates.yaml` y `blocks.yaml`;
   - o una sola cosa descrita en `writes:` de `connectors.yaml` (por ejemplo `light`, la luz de `bambu`).

   Declara en tu conector `writes: [<lista>]` y su `configuration` y `secrets` del `executor`. Nada fuera de la lista.
3. **PIN.** Toda escritura pasa por una ruta con `x-pin: true` en `openapi.yaml`. El ejecutor verifica el PIN (5 fallos lo bloquean 15 minutos para todos) y responde 423 si está bloqueado.
4. **Bitácora.** Cada escritura queda en la bitácora, con quién, desde dónde, qué y cómo terminó, aunque falle. El vocabulario está en `contract/texts/values.yaml` (`auditEntry.what`), y la prueba del contrato exige una entrada por cada acción y cada operación con PIN.
5. **Se relee.** Después de escribir, se lee de vuelta para comprobar que quedó. Si no quedó, se dice; nunca se da por hecho.
6. **Protegidos.** Los puertos que nunca se tocan, o solo con aviso, están en `protected.json` de cada instalación. El ejecutor los aplica antes de cualquier escritura.

Un conector que escribe necesita además su simulador **con escritura**: el `fakeagent` de SNMP registra cada escritura para que la prueba compruebe exactamente qué se cambió y qué no.
