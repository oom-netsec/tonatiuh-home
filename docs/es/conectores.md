# Cómo agregar un conector

*English: [../connectors.md](../connectors.md)*

Todo lo que Tonatiuh lee, descubre o escribe pasa por un **conector**. La lista es cerrada y se compila dentro: no hay conectores cargados en caliente ni de terceros. Agregar uno es un PR que toca el contrato, el recolector, el núcleo y sus pruebas.

Esta guía usa como ejemplo un conector real del repo, **`ipp`**: lee el estado y las tintas de una impresora por IPP (RFC 8011). Es chico, solo lee y no tiene secretos.

## 1. Las reglas que no cambian

- **Leer no escribe.** El recolector solo lee. Escribir es solo del **ejecutor**, con una lista cerrada, PIN y bitácora (ver §8).
- **Sin su bloque en la configuración, apagado.** Solo `descubrimiento`, `host`, `sondas` e `internet` corren de fábrica (y `velocidad`, según el primer arranque). Ningún otro sale a internet sin su bloque.
- **Un conector a medias no tumba a los demás.** Con el bloque incompleto queda `incompleto` y dice qué le falta; los demás arrancan igual.
- **Lo que no sabe se dice.** Lo que no se leyó es «no se sabe» (`null`), nunca un cero. Cada conector declara en `noSabe` lo que no puede saber.
- **Descubrir solo propone.** Lo nuevo va a «por aprobar», nunca al inventario solo.
- **Las reglas completas** están al principio de `contrato/conectores.yaml`.

## 2. El bloque en `contrato/conectores.yaml`

El contrato va primero. Este es el bloque de `ipp`:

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

Qué es cada campo:

- **`fuentes`**: los ids de fuente que llena. Una fuente es de un solo conector, salvo `camaras`.
- **`reconoce`**: qué equipos entiende. `como` es uno de estos:
  - `configuracion`: su dirección está en la configuración;
  - `inventario`: el tipo de flujo del equipo;
  - `propio`: la máquina misma o la red.
- **`configuracion`**: por servicio (`recolector` y, si escribe, `ejecutor`), el campo y su tipo. Los tipos son `ip`, `puerto`, `url`, `huella`, `direccion`, `ruta`, `texto`, `mac`, `campos`, `lista`, `mapa` y `si`. Con `?` al final es opcional; sin `?` es obligatorio, y si falta el conector queda `incompleto`.
- **`secretos`**: los **nombres** de los secretos por servicio (`MAYUSCULAS_CON_GUION_BAJO`, `?` si es opcional). Los secretos se nombran, nunca se enseñan: ni en la API, ni en los logs, ni en la bitácora.
- **`tope`**:
  - `lecturaKb` es la entrega más grande que se acepta; una de más se descarta y el estado lo dice.
  - `minimoS` es lo más seguido que entrega.
  - Pon `lecturaKb` en 512 salvo que midas otra cosa (`mayorKb` en `GET /ajustes/conectores` dice cuánto entrega de verdad).
- **`noSabe`**: frases cortas de lo que no sabe. Cada una lleva su texto en `contrato/textos/es.yaml` y `en.yaml` con la clave `conector.nosabe.<id>.<n>` (los guiones del id pasan a `_`):

  ```yaml
  conector.nosabe.ipp.0: {datos: {}, texto: "Lo que la impresora no publica por IPP"}   # es.yaml
  conector.nosabe.ipp.0: "Whatever the printer doesn't publish over IPP"              # en.yaml
  ```

- **`escribe`** y **`descubre`**: solo si escribe (§8) o descubre (`macs` o `ws-discovery`).

Si el conector trae datos nuevos para la interfaz, súmalos también a `contrato/openapi.yaml`, con su ejemplo en `contrato/ejemplos/<operationId>.json`. `ipp` se ve en `GET /equipos/impresora`. Las reglas del contrato están en `contrato/README.md`.

Comprueba el contrato:

```bash
cd release/contrato && npm ci && npm test && npm run generar
```

```bash
backend/generar.sh
```

`generar.sh` copia `conectores.yaml` dentro del backend y regenera `internal/api/api.gen.go`.

## 3. El paquete en Go

El código de un conector vive en su paquete, debajo de `backend/internal/modulos/`. `ipp` está en `backend/internal/modulos/casa/impresora.go`:

```go
// Impresora por IPP (RFC 8011): una sola petición, Get-Printer-Attributes. No imprime ni cambia nada.
type Impresora struct {
	URL string // http://<ip>:631/ipp/print
	IP  string
	H   *http.Client
}

func (i Impresora) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) { … }
```

Un conector entrega por una de dos vías (`backend/internal/recolector/motor.go`, `Modulo`):

- **`Leer`**: el recolector lo llama cada `Cada` y entrega lo que devuelve. Es lo normal: SNMP, HTTP o IPP.
- **`Correr`**: para lo que llega solo (MQTT, syslog). Corre hasta que se cancela el contexto y entrega con `entregar(datos, err)`.

Lo que devuelve es un tipo de `backend/internal/lectura`; para `ipp`, `lectura.DatosImpresora`. Si tu conector trae datos nuevos:

1. agrega la constante de la fuente (`lectura.Impresora = "impresora"`) y su tipo `Datos…` en `lectura.go`;
2. en `backend/internal/vivo/vivo.go`, agrega la fuente a la lista que acepta `Recibir` y un `case` que la guarde en la foto (`f.Impresora`);
3. en `backend/internal/servidor`, contesta su ruta del contrato desde la foto (`Servidor.Impresora`).

Reglas del paquete:

- Ponle **tope de tiempo** a todo (el `http.Client` lleva `Timeout`) y **tope de tamaño** a lo que lee (`io.LimitReader`). `ipp` lee a lo más 256 KB.
- Un error se devuelve, no se esconde: el motor lo pone en el estado del conector. Un pánico se atrapa y se reintenta con espera creciente.
- Nunca pongas un secreto en un error ni en un log.

## 4. Cómo se registra

En `backend/cmd/recolector/main.go`:

1. **Su bloque en `config`**, con los mismos nombres que en `conectores.yaml`:

   ```go
   Impresora *struct {
   	IP  string `json:"ip"`
   	URL string `json:"url"`
   } `json:"impresora"`
   ```

2. **Su armador en `armadores`**, que dice cuándo está presente (hay bloque) y cómo arma sus módulos:

   ```go
   "ipp": {func(c config) bool { return c.Impresora != nil }, func(_ *slog.Logger, c config, _ map[string]registro.Secreto, _ casa.Almacen, _ *salidas) ([]recolector.Modulo, error) {
   	x := c.Impresora
   	return []recolector.Modulo{{Fuente: lectura.Impresora, Cada: 5 * time.Minute, Tope: 20 * time.Second,
   		Leer: casa.Impresora{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Leer}}, nil
   }},
   ```

   Los secretos llegan en el mapa `s` por su nombre (`s["SW_USUARIO"]`). Un `registro.Secreto` se oculta solo al imprimirse, registrarse o serializarse; `.Valor()` se usa solo al momento de autenticarse.

3. **Su id en `orden`**, la lista de todos los conectores. La prueba `TestCadaModuloLlevaLoDeSuConector` exige que sea la misma de `conectores.yaml`.

El motor le pone a cada módulo su `Conector`, su `LecturaKb` y su `Minimo`, sacados de `conectores.yaml`; no los repitas.

En `recolector.json`, quien instala lo enciende con su bloque:

```json
"impresora": {"ip": "192.0.2.6", "url": "http://192.0.2.6:631/ipp/print"}
```

## 5. Su simulador

Cada conector se prueba contra un aparato de mentira, nunca contra uno real:

- **Lo chico, en la misma prueba, con `httptest`.** `ipp` arma una respuesta IPP de verdad (`respuestaIPP` en `backend/internal/modulos/casa/casa_test.go`) y la sirve con `httptest.NewServer`.
- **Lo grande, en su propio paquete `…falso`**, que también usan las pruebas de punta a punta. Ejemplos: `internal/snmp/agentefalso` (un switch por SNMPv3), `internal/controlador/ewcfalso` (el controlador Wi-Fi) y `internal/modulos/tplink/tplinkfalso`.

Para la prueba real con el compose, `release/pruebas` trae simuladores de red. Si tu aparato hace falta ahí, se coordina con Release.

Los datos de los simuladores y de los ejemplos usan solo direcciones de documentación: IP `192.0.2.0/24`, `198.51.100.0/24` y `203.0.113.0/24`, y MAC `00:00:5e:00:53:xx`. El guardián (`release/guardian/guardian.sh`) rechaza cualquier otra.

## 6. Sus pruebas

Escribe la prueba primero; tiene que fallar antes del código. Como mínimo:

- **La lectura buena** contra el simulador: `TestImpresora` comprueba estado, tintas y versión.
- **Lo malo**: respuesta vacía, cortada, de otro tipo o con un código HTTP de error. Cada una devuelve un error, nunca datos a medias.
- **Lo que no sabe**: un nivel de tinta desconocido sale `nil`, no `0`.
- **Un fuzz** si interpretas un formato binario o de texto (`FuzzIPP`).
- **Que solo lee**: el simulador rechaza cualquier petición que no sea la de leer.

Y corre todo:

```bash
backend/verde.sh
```

Pasa el contrato, comprueba que los generadores estén al día y corre `go vet`, `go test ./...` y el guardián. También corre `TestCadaModuloLlevaLoDeSuConector`, que revisa que cada módulo lleve la fuente, el tope y el mínimo de su conector, y la prueba del contrato que revisa que cada `noSabe` tenga su texto en los dos idiomas.

## 7. Configuración, secretos, topes y `noSabe`, en resumen

| Qué | Dónde se declara | Dónde se usa |
|---|---|---|
| Campos de configuración | `conectores.yaml` → `configuracion` | `config` en `cmd/recolector/main.go` (y `cmd/ejecutor` si escribe) |
| Secretos | `conectores.yaml` → `secretos` (solo nombres) | El archivo de secretos de cada servicio (`NOMBRE=valor`, 0600); llegan como `registro.Secreto` |
| Topes | `conectores.yaml` → `tope` | El motor los aplica solo |
| Lo que no sabe | `conectores.yaml` → `noSabe` | `GET /ajustes/conectores`, con su texto `conector.nosabe.<id>.<n>` |

Lo que falta se calcula solo del contrato: `GET /ajustes/conectores` dice `incompleto` con los **nombres** de los campos y secretos que faltan, nunca su valor.

## 8. Si el conector escribe

Escribir es lo único peligroso, y tiene su propio camino:

1. **Solo el ejecutor escribe.** El recolector nunca tiene credenciales de escritura. El ejecutor escucha solo en un socket Unix, solo al núcleo, con peticiones firmadas (HMAC, `internal/firma`).
2. **Lista cerrada.** Lo que puede hacer está en un archivo del contrato:
   - `acciones.yaml` para los puertos del switch;
   - `plantillas.yaml` y `bloqueos.yaml`;
   - o una sola cosa descrita en `escribe:` de `conectores.yaml` (por ejemplo `luz` de `bambu`).

   Declara en tu conector `escribe: [<lista>]` y su `configuracion` y `secretos` del `ejecutor`. Nada fuera de la lista.
3. **PIN.** Toda escritura pasa por una ruta con `x-pin: true` en `openapi.yaml`. El ejecutor verifica el PIN (5 fallos lo bloquean 15 minutos para todos) y responde 423 si está bloqueado.
4. **Bitácora.** Cada escritura queda en la bitácora, con quién, desde dónde, qué y cómo terminó, aunque falle. El vocabulario está en `contrato/textos/valores.yaml` (`asiento.que`), y la prueba del contrato exige una entrada por cada acción y cada operación con PIN.
5. **Se relee.** Después de escribir, se lee de vuelta para comprobar que quedó. Si no quedó, se dice; nunca se da por hecho.
6. **Protegidos.** Los puertos que nunca se tocan, o solo con aviso, están en `protegidos.json` de cada instalación. El ejecutor los aplica antes de cualquier escritura.

Un conector que escribe necesita además su simulador **con escritura**: el `agentefalso` de SNMP registra cada escritura para que la prueba compruebe exactamente qué se cambió y qué no.
