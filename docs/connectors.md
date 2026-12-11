# How to add a connector

*Español: [es/conectores.md](es/conectores.md)*

Everything Tonatiuh reads, discovers or writes goes through a **connector**. The list is closed and compiled in: there are no hot-loaded or third-party connectors. Adding one is a PR that touches the contract, the collector, the core, the device catalog and their tests.

Since 0.4 the code and the contract are in English: the *collector* reads devices, the *core* holds the API, inventory and history, and the *executor* is the only one that writes. If you meet an older Spanish name (`recolector`, `noSabe`, `conectores.yaml`…), [glossary.md](glossary.md) maps it to its English one.

This guide uses a real connector from the repo as its example, **`ipp`**: it reads a printer's status and ink levels over IPP (RFC 8011). It is small, read-only and has no secrets.

## 1. The rules that don't change

- **Reading never writes.** The collector only reads. Writing belongs to the **executor** alone, with a closed list, a PIN and the audit log (see §9).
- **No block in the configuration, off.** Only `discovery`, `host`, `probes` and `internet` run out of the box (plus `speedtest`, depending on the first-run answer). No other connector reaches the internet without its block.
- **A half-configured connector doesn't take the others down.** With an incomplete block it is `incomplete` and says what's missing; the rest start anyway.
- **What it doesn't know, it says.** What wasn't read is "unknown" (`null`), never a zero. Each connector declares in `unknowns` what it cannot know.
- **Discovering only proposes.** New things go to «pending», never straight into the inventory.
- **Never claim more than was tested.** Its entry in the device catalog says `verified` only after a real test (§7).
- **The full rules** are at the top of `contract/connectors.yaml`.

## 2. Its block in `contract/connectors.yaml`

The contract comes first. This is the block for `ipp`:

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

What each field is:

- **`sources`**: the source ids it fills. A source belongs to a single connector, except `cameras`.
- **`recognizes`**: which devices it understands. `how` is one of these:
  - `configuration`: its address is in the configuration;
  - `inventory`: the device's stream type;
  - `own`: the machine itself or the network.
- **`configuration`**: per service (`collector` and, if it writes, `executor`), each field and its type. The types are `ip`, `port`, `url`, `fingerprint`, `address`, `path`, `text`, `mac`, `fields`, `list`, `map` and `yes`. A trailing `?` makes it optional; without `?` it is required, and if it's missing the connector is `incomplete`.
- **`secrets`**: the **names** of the secrets per service (`UPPER_SNAKE_CASE`, `?` if optional). Secrets are named, never shown: not in the API, the logs or the audit log.
- **`limit`**:
  - `readingKb` is the largest delivery accepted; a bigger one is dropped and the status says so.
  - `minIntervalS` is how often it may deliver at most.
  - Keep `readingKb` at 512 unless you measure otherwise (`largestKb` in `GET /settings/connectors` shows what it really delivers).
- **`unknowns`**: short sentences about what it can't know. Each one needs its text in `contract/texts/en.yaml` (exactly the same sentence) and `es.yaml` under the key `connector.unknowns.<id>.<n>` (dashes in the id become `_`):

  ```yaml
  connector.unknowns.ipp.0: "What the printer does not publish over IPP"                     # en.yaml
  connector.unknowns.ipp.0: {data: {}, text: "Lo que la impresora no publica por IPP"}     # es.yaml
  ```

- **`writes`** and **`discovers`**: only if it writes (§9) or discovers (`macs` or `ws-discovery`).

If the connector brings new data for the interface, add it to `contract/openapi.yaml` too, with its example in `contract/examples/<operationId>.json`. `ipp` shows up in `GET /devices/printer`. The contract's rules are in `contract/README.md`.

Check the contract:

```bash
cd release/contract && npm ci && npm test && npm run generate
```

```bash
backend/generate.sh
```

`generate.sh` copies `connectors.yaml` and `devices.yaml` into the backend and regenerates `internal/api/api.gen.go`.

## 3. The Go package

A connector's code lives in its own package under `backend/internal/modules/`. `ipp` is in `backend/internal/modules/home/printer.go`:

```go
// Printer over IPP (RFC 8011): a single request, Get-Printer-Attributes. It doesn't print or change anything.
type Printer struct {
	URL string // http://<ip>:631/ipp/print
	IP  string
	H   *http.Client
}

func (i Printer) Read(ctx context.Context, _ reading.Orders) (any, error) { … }
```

A connector delivers in one of two ways (`backend/internal/collector/engine.go`, `Module`):

- **`Read`**: the collector calls it every `Every` and delivers what it returns. This is the usual one: SNMP, HTTP or IPP.
- **`Run`**: for data that arrives on its own (MQTT, syslog). It runs until the context is cancelled and delivers with `deliver(data, err)`.

What it returns is a type from `backend/internal/reading`; for `ipp`, `reading.PrinterData`. If your connector brings new data:

1. add the source constant (`reading.Printer = "printer"`) and its `…Data` type in `reading.go`;
2. in `backend/internal/live/live.go`, add the source to the list `Receive` accepts and a `case` that stores it in the snapshot (`f.Printer`);
3. in `backend/internal/server`, answer its contract route from the snapshot (`Server.Printer`).

Package rules:

- Put a **time limit** on everything (the `http.Client` has a `Timeout`) and a **size limit** on what you read (`io.LimitReader`). `ipp` reads at most 256 KB.
- Return errors, don't hide them: the engine puts them in the connector's status. A panic is caught and retried with growing backoff.
- Never put a secret in an error or a log.

## 4. How it is registered

In `backend/cmd/collector/main.go`:

1. **Its block in `config`**, with the same names as in `connectors.yaml`:

   ```go
   Printer *struct {
   	IP  string `json:"ip"`
   	URL string `json:"url"`
   } `json:"printer"`
   ```

2. **Its builder in `builders`**, which says when it is present (there's a block) and how to build its modules:

   ```go
   "ipp": {func(c config) bool { return c.Printer != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
   	x := c.Printer
   	return []collector.Module{{Source: reading.Printer, Every: 5 * time.Minute, Limit: 20 * time.Second,
   		Read: home.Printer{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Read}}, nil
   }},
   ```

   Secrets arrive in the map `s` by name (`s["SW_USER"]`). A `logging.Secret` hides itself when printed, logged or serialized; call `.Value()` only at the moment you authenticate.

3. **Its id in `order`**, the list of all connectors. The test `TestEveryModuleCarriesOfItsConnector` requires it to match `connectors.yaml`.

The engine gives each module its `Connector`, `ReadingKb` and `Min` from `connectors.yaml`; don't repeat them.

Whoever installs turns it on with its block: in «Add device» (the core saves it in `settings/connectors.json`), or by hand in `collector.json`:

```json
"printer": {"ip": "192.0.2.6", "url": "http://192.0.2.6:631/ipp/print"}
```

## 5. Its simulator

Every connector is tested against a fake device, never a real one:

- **Small ones, inside the test, with `httptest`.** `ipp` builds a real IPP response (`ippResponse` in `backend/internal/modules/home/home_test.go`) and serves it with `httptest.NewServer`.
- **Big ones, in their own `fake…` package**, which the end-to-end tests also use. Examples: `internal/snmp/fakeagent` (a switch over SNMPv3), `internal/controller/fakeewc` (the Wi-Fi controller) and `internal/modules/tplink/faketplink`.

For the real test with the compose, `release/tests` has network simulators. If your device is needed there, coordinate with Release.

Simulator and example data use documentation addresses only: IPs `192.0.2.0/24`, `198.51.100.0/24` and `203.0.113.0/24`, and MACs `00:00:5e:00:53:xx`. The guardian (`release/guardian/guardian.sh`) rejects anything else.

## 6. Its tests

Write the test first; it must fail before the code exists. At least:

- **The good read** against the simulator: `TestPrinter` checks status, inks and version.
- **The bad ones**: an empty, cut-off or foreign response, or an HTTP error code. Each one returns an error, never half the data.
- **What it doesn't know**: an unknown ink level comes out `nil`, not `0`.
- **A fuzz test** if you parse a binary or text format (`FuzzIpp`).
- **That it only reads**: the simulator rejects any request that isn't the read.

Then run everything:

```bash
backend/green.sh
```

It runs the contract tests, checks that the generators are up to date, and runs `go vet`, `go test ./...` and the guardian. That includes `TestEveryModuleCarriesOfItsConnector`, which checks that each module carries its connector's source, size limit and minimum interval; the contract test that checks every `unknowns` sentence has its text in both languages; and `TestCatalogFollowsTheContract` (§7).

## 7. Its entry in the device catalog

People find a connector through the device they own. `contract/devices.yaml` is the catalog «Add device» searches (`GET /connectors/devices`): one entry per brand and family, with the connector that reads it. A new connector adds its entries there:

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

- **`models`**: glob patterns, case-insensitive. A brand's families must not overlap and its catch-all `*` goes after them (`TestFirstMatchIsTheModelsFamily` checks it), so the first entry that matches is the model's own family.
- **`guide`**: `docs/devices/<file>.md#<anchor>`. Write that section of the guide in English, and its Spanish copy at the same file name under `docs/es/devices/` with the same anchor. The guide says how to create the read-only user step by step.
- **`sees`**, **`misses`** and **`steps`**: each sentence also goes in `contract/texts/en.yaml` (the same English) and `es.yaml`, under `device.<id>.sees|misses|steps.<i>`.
- **`verified`**: leave it out until the device was really tested. Fill it only after a real test, saying the level (`hardware`, `vendor_software`, `recorded` or `community`), what it was tested on and with which Tonatiuh version. A connector that is not compiled in yet goes in `upcoming` and has nothing verified.

`TestCatalogFollowsTheContract` (`backend/internal/devices/devices_test.go`) checks all of this, and that the catalog holds no addresses.

The compatibility matrix, `docs/devices/README.md` (and `docs/es/devices/README.md`), is generated from the catalog by `release/device_matrix.py`. **Never edit it by hand**: change the catalog and run the script. `release/device_matrix.py --check`, which the release runs, fails on a stale matrix or on a guide anchor that is missing in English or Spanish.

## 8. Configuration, secrets, limits and `unknowns`, in short

| What | Declared in | Used in |
|---|---|---|
| Configuration fields | `connectors.yaml` → `configuration` | `config` in `cmd/collector/main.go` (and `cmd/executor` if it writes) |
| Secrets | `connectors.yaml` → `secrets` (names only) | Each service's secrets file (`NAME=value`, 0600); they arrive as `logging.Secret` |
| Limits | `connectors.yaml` → `limit` | The engine applies them on its own |
| What it doesn't know | `connectors.yaml` → `unknowns` | `GET /settings/connectors`, with its text `connector.unknowns.<id>.<n>` |
| Which devices it reads | `devices.yaml` → its entries | «Add device» and the generated matrix |

What's missing is computed from the contract alone: `GET /settings/connectors` reports `incomplete` with the **names** of the missing fields and secrets, never their values.

## 9. If the connector writes

Writing is the only dangerous part, and it has its own path:

1. **Only the executor writes.** The collector never holds write credentials. The executor listens only on a Unix socket, only to the core, with signed requests (HMAC, `internal/signing`).
2. **Closed list.** What it may do is in a contract file:
   - `actions.yaml` for switch ports;
   - `templates.yaml` and `blocks.yaml`;
   - or a single thing described under `writes:` in `connectors.yaml` (for example `light`, the light of `bambu`).

   Declare `writes: [<list>]` in your connector, plus its `executor` `configuration` and `secrets`. Nothing outside the list.
3. **PIN.** Every write goes through a route with `x-pin: true` in `openapi.yaml`. The executor checks the PIN (5 failures lock it for 15 minutes for everyone) and answers 423 while locked.
4. **Audit log.** Every write is recorded: who, from where, what and how it ended, even if it failed. The vocabulary is in `contract/texts/values.yaml` (`auditEntry.what`), and the contract test requires an entry for every action and every PIN operation.
5. **Read back.** After writing, it reads again to check the change stuck. If it didn't, it says so; it never assumes.
6. **Protected ports.** Ports that are never touched, or only with a warning, are in each installation's `protected.json`. The executor applies them before any write.

A connector that writes also needs a simulator **that accepts writes**: the SNMP `fakeagent` records every write so the test can check exactly what changed and what didn't.
