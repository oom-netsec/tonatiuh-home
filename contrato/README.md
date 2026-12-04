# Contrato v1

La frontera entre backend y frontend. **Nadie inventa endpoints**: se propone un PR aquí y lo revisa el arquitecto.

| Archivo | Qué es |
|---|---|
| `openapi.yaml` | Rutas `/api/v1`, esquemas, `x-roles` (quién puede) y `x-pin` (además pide PIN en `X-Pin`) |
| `eventos.yaml` | Mensajes en vivo de `GET /eventos` (SSE) |
| `acciones.yaml` | Lo único que puede cambiar en la red. Lista cerrada |
| `paridad.yaml` | Cada cosa que no se puede perder → con qué se cubre |
| `textos/` | Lo que dice el servidor por clave (`es.yaml`, `en.yaml`) y los vocabularios que se traducen por su valor (`valores.yaml`) |
| `plantillas.yaml` | Plantillas de puerto: renglones, cómo se pone cada uno y qué se prohíbe. Lista cerrada |
| `bloqueos.yaml` | Lo único que se le escribe al controlador Wi-Fi. Lista cerrada; apagado hasta configurarlo |
| `ejemplos/` | Datos inventados (IP `192.0.2.x`, MAC `02:00:5e:…`); nunca datos de la casa |

En `release/contrato` (Node): `npm ci`, `npm test` (reglas), `npm run generar` (¿compila en Go y TypeScript?), `npm run simular`
(API falsa en :4010; usuarios `admin` y `lector`, cualquier contraseña).

Cambio compatible: subir la versión menor. Cambio que rompe: versión mayor y ADR.

## v1.1 (2026-11-30)
Se concedió: interfaces con modo e IP esperada, quitar del plano, contorno de cuartos, 503/404/400 que faltaban, origen `semanal`,
`Hallazgo.puerto`, `Camara.id`, URL de video completas, evento `puerto`, `confirmo` = nombre exacto, qué significa cada 401.
No se concedió, y por qué: señal de «estoy mirando» (basta el flujo abierto) · lista de diagramas (hay uno) · PIN al tomar o subir
respaldos (el diseño §5 lo pide al descargar y borrar) · PDF (se imprime el SVG).
Comparar: lector y pared comparan respaldos guardados; `ahora` y `arranque` le piden una copia al switch (escribe por SNMP), así que son solo de admin: 403.

## v1.2 (2026-11-30, de la auditoría de paridad)
Solo agrega: `GET /red/expediente/{mac}` (aparatos sin alta), `GET /casa/planos` y `?equipos=false`, `Internet.caidoMin7d`, `SaludPi.discoLibreGb` y
`voltajeConocido`, `Computadora.discos`, `nombre` en `Hallazgo` y `EventoRed`. Métricas nuevas en `/operacion/metricas`: `sw.<puerto>.descartes` (por hora),
`wifi.<mac>.rssi` (se guarda si cambia 3 dB), `pi.bajo_voltaje`. `direcciones` con `mac` no está libre aunque no tenga `equipo`.
`AccionDisponible` solo trae lo que aplica al estado del puerto. El catálogo de iconos es el de `/equipos/catalogos`.

## v1.3 (2026-11-30, del ensayo de la interfaz contra los servicios)
«No se sabe» deja de tener forma de medición: en `ClienteWifi` pueden venir `null` `ssid`, `banda`, `canal`, `rssi`, `snr`, `mbps` y `calidad`; `Ap.calidad` agrega
`sin_senal` (con clientes, ninguno medido). `Expediente` de un equipo que existe y nunca se ha visto: 200 con `primera` y `ultima` en `null`; 404 solo si el equipo no existe.
`ExpedienteMac` sigue en 404: una MAC nunca vista no existe. Menor y no mayor: la interfaz y el servicio son un solo despliegue y no hay otros clientes.

## v1.4 (2026-11-30, del primer día en la Pi)
Solo agrega: `PorAprobar.macCambiadaDe` y `SaludPi.frenoConocido`. Lo que ya significaba y no estaba dicho: `Interfaz.ip` es la última observada y va nula si nunca se vio en
la red de la casa; se enseña `ip` o, si no hay, `ipEsperada` marcada; si difieren, `ipEsperada` y «se ve en `ip`». Se vigila siempre `ipEsperada` si la hay.
`Computadora.leido` nulo = sin reportar, y los demás datos nulos: `GET /equipos/computadoras` ya no da 503. `ProveedorPeriodo` cuenta lo medido aquí más las caídas guardadas (también
las importadas), una sola vez; un día con caída guardada y sin medición cuenta entero.

## v1.5 (2026-11-30, dos idiomas)
Solo agrega. Todo texto en español que hoy manda el servidor se queda; **`textos`** (opcional) dice el mismo por clave y datos, y lo traduce la interfaz. Sin `textos`, sin la clave o con un dato que falte, se
enseña el español. Lo llevan `Error`, `Hallazgo`, `Incidente` y su `linea`, `AccionEstado`, `AccionDisponible`, `Plan`, `Direccion`, `Hallado`, `Interfaz`, `PorAprobar`, `Presencia`, `RespaldosEquipo` y las radios de `Ap`.

```json
{"codigo": "mac_repetida", "mensaje": "La MAC 00:00:5e:00:53:01 ya es de «DVR»", "idPeticion": "…",
 "textos": {"mensaje": {"clave": "error.equipo.mac_repetida", "datos": {"mac": "00:00:5e:00:53:01", "de": "DVR"}}}}
```
- **Campo → texto.** `pasos.0`, `pasos.1` si el campo es una lista. Si un campo son varios textos seguidos también van numerados: `porque` con rebotes es `porque.0` y `porque.1` (se leen con un espacio en medio).
- **`textos/es.yaml`:** `clave: {datos: {nombre: tipo}, texto}`. **`en.yaml`:** `clave: texto`, con los mismos datos. Los tipos se escriben una sola vez para que no se separen.
  Un texto es una frase con `{dato}` o `{one, other}`, que cuenta `n`. No hay más sintaxis: si la frase cambia, es otra clave.
- **Datos sin formato:** números sin unidad, momentos RFC 3339, duraciones en segundos. Lo que escribió el dueño o dijo un aparato viaja como `cadena` y no se traduce.

| Tipo | Es | Se enseña |
|---|---|---|
| `cadena`, `mac`, `ip`, `puerto` | texto | tal cual |
| `entero` | número | con el formato del idioma; el valor de `n` escoge la forma |
| `segundos` | duración | «5 min», «96 h» |
| `momento` | RFC 3339 | fecha y hora |
| `accion`, `campo` | id de `acciones.yaml`; nombre de un campo | con el nombre que les da la interfaz |
| `cadenas` | lista de textos | unidos |
| `puertos` | lista de `{puerto, descripcion}` (`descripcion` nula si no hay) | «DVR (Gi0/9)», unidos |
| `pares` | prueba de cable: `{pines, estado, distancia, unidad, distanciaEs}` | «par 1-2 bien (12 m)», unidos |
| `texto` | otro `Texto` | traducido en su lugar |

- **`pares`:** la distancia de un par `bien` o `sin terminar` es su largo («(12 m)»); la de los demás, dónde está la falla («a 4 m»). Desde 1.21 `distanciaEs` lo dice: `largo` o `falla` (nula sin distancia). `lugar.ap_detalle` une con « · ».
- **Estable:** una clave no cambia de significado ni de datos; si hace falta, es otra. Agregar una clave es versión menor.
- **Sin migración:** la bitácora, el historial y las acciones guardadas no llevan `textos`; su `detalle` y su `resumen` se enseñan en español, como se escribieron. `Asiento.que` sí se traduce, por su valor (`textos/valores.yaml`); uno
  que no esté se enseña tal cual. `AccionEstado` lleva `textos` en vivo (evento y consulta reciente); después o tras un reinicio, puede no traerlos.
- **Idioma:** `Preferencias.idioma` (siempre viene; al guardar sin él no cambia; de fábrica `es`) y `LlavePared.idioma` (opcional al crearla). `?idioma=` en guías y planos, por omisión `es`: el mismo enlace da siempre lo mismo.
- **Valores con lista cerrada** (`enum`, se traducen por su valor): `Puerto.poe.estado`, `Puerto.duplex` (`""` = no se sabe), `Foto.puertos[].estado`, `Bambu.estado`, `Impresora.estado`, `Incidente.linea[].fuente`.
  No son `enum`: `Impresora.tintas[].color` («tinta N» es libre), `Github.ci[].estado` (la lista es de GitHub), `Serie.unidad` (lista en su descripción: cerrarla rompía la compilación de la interfaz de hoy) y `Vecino.propio` (es el nombre de un equipo).
- **`RespaldosEquipo.enVivo`** (opcional) y `enVivoNo`: si hoy se puede leer lo que corre, para no ofrecer «Tomar respaldo», «ahora» ni «arranque» que darían 503 `sin_tftp`. Falta = no se sabe, o el equipo se sube a mano.
- **No llevan `textos`:** `Fuente.error`, `Switch.error`, `Bambu.errores`, los avisos de `protegidos.json`, syslog y cambios de configuración: es lo que dijo un aparato o escribió el dueño.
- **Códigos:** se declaran los que faltaban: 502 y 503 en `GET /acciones`, 503 donde se pide PIN y al poner la contraseña de una cámara, 409 (y 502 en puertos) al comparar contra «ahora» o «arranque», y 400 y 409 en el plan de
  reemplazo. De cualquier operación, aunque no lo repita: 400 (`forma` y parecidos), 401, 403, 429, 500, y 502 `equipo_no_responde` si pasa del tope de una petición.

## v1.6 (2026-12-01, progreso)
Solo agrega. Iniciada → en progreso → completada o falló, en todas las pantallas (la pared también). No lleva PIN ni direcciones; a la **pared** no le llegan `antes`, `despues`, `detalle` ni `textos` de `descripcion` y `vlan`.
- **`AccionEstado`:** `duraS` (lo que suele tardar como mucho), `paso` (en qué va; solo mientras corre y si se sabe) y `quien`. Evento `accion` también al cambiar de paso; un paso muy corto puede no verse.
- **`Tarea`** y el evento **`tarea`:** tomar un respaldo (también el semanal, `quien` «automático»), leer la configuración en vivo para comparar (solo si de verdad se le pide al equipo) y la luz de la 3D. Puede correr una por equipo a la vez.
  Es nuevo y no un `accion` más porque `AccionEstado.accion` es un `enum`. Los pasos de una tarea son `leyendo` y `guardando`.
- **`Resumen.accion` y `Resumen.tareas`:** lo que corre ahora, para quien entra a media o perdió un evento. **Manda el resumen:** si algo ya no viene, terminó. Al reiniciar el núcleo, la acción sigue (la corre el ejecutor) y vuelve a venir
  en cuanto él contesta; una tarea del núcleo se corta, deja de venir y su evento final no llega.
- **Cerrar la app no corta nada:** un respaldo o una lectura ya pedidos terminan, y su final llega a las demás pantallas.
- Los `textos` de `paso` son por valor (es `enum`); los de `detalle`, por clave (`tarea.*`, o la del error si falló).
- **Lo que dijo un aparato** (con sus direcciones) no va en acciones ni tareas: ahí es «el equipo no contesta» o «rechazó el cambio». El error crudo queda en la bitácora y en el log, y en la respuesta de error solo a quien administra;
  a lector y pared, la misma respuesta dice `error.aparato.no_contesta`.

## v1.7 (2026-12-01, ola 2)
Solo agrega. Nada nuevo se escribe por SNMP, nunca se guarda en el switch y no se usa `ccCopyTable` para meter configuración. Las lecturas de la ola 2 traen configuración: son de admin y lector, **no de la pared**.
**Plantillas.** `GET …/puertos/{puerto}/plantillas`: las dos, con lo que piden, lo que hay hoy, `motivoNo` si ahí no se puede, y el último plan del puerto (`ultima`).
- **Simulacro** (`GET …/simulacro`): no cambia ni guarda nada. Con `leer=true` (solo admin, si no 403) le pide al switch su configuración de ahora (tarea `leer_config`); si no, el último respaldo, con su fecha y un aviso si es vieja: ese solo se mira, `huella` nula.
  Renglón por renglón: quién lo hace (`hace`: Tonatiuh o a mano), y si `ya_esta`, `cambia` o `no_se_sabe`. `copiar`: lo que falta pegar, en orden. `inverso`: cómo regresarlo, según lo leído.
  Sin `descripcion` o `vlan`, las de hoy. Lo que Tonatiuh cambia se compara con lo leído del switch; lo demás, con la configuración. `no_se_sabe`: no está escrito en el puerto, pero puede valer por una regla general o una plantilla del propio switch.
  Un renglón que IOS no escribe porque vale lo de fábrica (`callado`) cuenta como `ya_esta` si no hay otro en su lugar. Lo que el puerto tenga de más no se toca.
- **Aplicar** (PIN): se manda la `huella` del simulacro aprobado; si el puerto o la plantilla ya no dan esa huella, 409 y no hace nada; la huella lleva también lo que hay detrás y la espera . Solo vale un simulacro con `leer=true` de hace menos de 15 min; si no, 409 `sin_config`. El ejecutor decide además con lo que él leyó, sin ningún cambio suyo desde entonces. El ejecutor vuelve a leer cada cosa antes de escribir. Si todo es para pegar, solo pide el PIN. Cambia solo los renglones de Tonatiuh, menos prender. Una cosa a la vez, como las acciones (409 `ocupado`).
- **Prender va aparte y al final** (PIN), después de comprobar lo pegado; lo que diga un respaldo no comprueba, y comprobar vale 10 min. Si falta algo, 409 `error.plan.falta_comprobar` hasta que se mande `deTodosModos`.
- **Comprobar** (admin, sin PIN): lee la configuración de ahora y pone `resultado` a cada renglón. Lo pegado que falte no deshace nada.
- **Se deshace solo, y solo lo de Tonatiuh:** si algo no queda, o lo que estaba detrás (vecino CDP; si no, una MAC; si no, el enlace) no vuelve en lo que dice `esperas`. `deshecha`: se regresó todo. `fallo`: ni eso se pudo, hay que mirar el puerto.
  Si no había nada detrás no se espera a nadie; si al aplicar hay enlace y el simulacro no lo vio, 409. Si el switch no contesta, insiste en regresar hasta 5 min y después queda `revisar`.
  **El ejecutor nunca escribe al arrancar:** un plan que se cortó a la mitad queda `revisar`.
- **`fallo` y `revisar`:** no se pudo regresar, o no se sabe cómo quedó (el ejecutor se cortó a la mitad, o el switch no contestó). Por renglón, lo último que se leyó: `quedo`, `se_deshizo`, `distinto` (alguien lo cambió, con `leido`) o `no_se_sabe`.
- **Regresar** (PIN, 428 sin `confirmado` si apaga o mueve energía): vuelve a intentarlo en `fallo` o `revisar`, mirando cada cosa antes; lo que alguien cambió no se toca.
- **Dar por bueno** (PIN): cierra el plan como está (`cerrado`); no toca el switch y queda en la bitácora. Con un plan en `fallo`, `revisar`, o `hecha` con algo de Tonatiuh que se pueda deshacer, y sin cerrar, en ese puerto no se acepta otro: 409 `error.plan.sin_cerrar`.
- Lo que por SNMP no se podría dejar como estaba (descripción con acentos o cortada, VLAN que ya no existe, `power inline static`) sale en `a_mano`, con su inverso.
- **Deshacer** (PIN, y 428 sin `confirmado` si corta): regresa lo hecho por SNMP si sigue como el plan lo dejó. `puede` y `noPuede` (con su motivo) dicen qué se ofrece ahora.
- **Solo puertos con renglones conocidos** (descripción, shutdown, acceso, VLAN de acceso, nonegotiate, power inline, storm-control, spanning-tree, cdp, lldp, load-interval): con cualquier otra cosa, 403 `error.plan.no_reconozco` y dice cuál.
- **Prohibidos:** los de `plantillas.yaml` (403 `error.plan.puerto`), ni siquiera simulacro; 403 `protegido` si `protegidos.json` bloquea alguna acción; su aviso pide `confirmado` (428).
- **`corta`:** puede cortarle la energía a lo conectado. `power inline static` sobre un AP vivo se trata así mientras no se sepa; pide «Entiendo» y la espera larga (`conPoe`).
- `inicio`, `fin` y `duraS` son de la última corrida: aplicar, prender o deshacer.
- Evento `plan` y `Resumen.plan`, como `accion`; `Resumen.accion` es nulo mientras corre un plan. Cada cambio queda en la bitácora. A la **pared** le llega el plan con `renglones`, `copiar` e `inverso` vacíos, `vecino` nulo y sin `detalle`.

**`AccionDisponible`.** `noAplica`: las demás acciones del puerto, con por qué no, para pintarlas en gris; con `acciones` son todas, cada una una vez (`guardar`, solo en el renglón del switch). Lo protegido va ahí con su aviso: la VLAN de Gi0/1 y Gi0/3 nunca se ofrece.
`limitadas`: lo que la vista SNMP del switch no deja: `rechazada` (está en `noAplica`) o `sin_comprobar` (sí viene en `acciones`, con su aviso). Es `rechazada` solo si el switch la rechazó por permiso, hasta que el ejecutor se reinicie o salga bien. Hoy `probar_cable` es `sin_comprobar`: `ccdTdrIfAction` no está en la vista.

**Auditoría.** `GET /operacion/auditoria`: reglas sobre el último respaldo, con su fecha; no toca equipos. `calificacion` 0–100, nula con su `motivo`; lo que no se sabe (`noSeSabe`) y lo silenciado no la bajan. Renglones tapados. Un equipo sin reglas probadas no sale (hoy, el EWC).
Silenciar no pide PIN: pide un motivo, queda en la bitácora y no borra el hallazgo. Vale para esos renglones y ese comando: si cambian, vuelve a salir sin silenciar. Lo que una regla no reconoce es `noSeSabe`, nunca «cumple»; con la foto del switch de hace más de 5 min, tampoco se afirma qué hay conectado.

**Línea de tiempo.** `GET /operacion/linea-tiempo`: se calcula con respaldos, acciones, planes, syslog y revisiones. `hasta`: solo se sabe que fue entre los dos. `quien` nulo: no se sabe, y `noSeSabe` dice por qué; `candidatos`, si pudo ser uno de varios. `quien` sale solo de lo que hizo Tonatiuh, si los renglones coinciden y nadie más pudo. Lo que dice el syslog va siempre en `candidatos` (también quien salió de `conf t` hasta una hora después). «Se tocó y quedó igual» solo con la configuración vista antes y después. Las acciones que no acabaron bien salen y se dice. El syslog viejo se lee por vueltas: lo que falte sale como `noSeSabe`.
Los efectos de puerto y el inventario van en el carril `otros`: no son cambios de configuración. Cada cambio trae sus `bloques` de renglones (de una acción sin respaldo después, lo que leyó antes y después). `efecto` solo sale si se pide por `tipo`; los de un cambio van en sus `enlazados`.
Se busca por vueltas de 30 días, hasta 6 meses: si `siguiente` no es nulo, hay que seguir. Más atrás de `comparableDesde` no hay con qué comparar.

**Lo que pidió Frontend y quedó distinto:** el avance del plan es el evento `plan` y no `accion`/`tarea` (son varios renglones, no uno); `hace` en lugar de `quien` para Tonatiuh/a mano (`quien` ya es el usuario); `bloques[].filas` en lugar de filas sueltas (se ve a qué puerto pertenecen);
y la auditoría y la línea avisan que cambiaron con el evento `inventario` (objeto `auditoria` o `linea`), no con uno nuevo.

## v1.8 (2026-12-01, olas 3, 4a y 5)
Solo agrega. Lo nuevo es de admin y lector. A la **pared** solo le toca `GET /pared/panel`; sin panel puesto, su pantalla sigue igual.
**Paneles** (`/paneles`). Los de la cuenta que pregunta, y nadie más; el lector edita los suyos; sin PIN. El orden y el que abre (`abre`) se guardan juntos en `/paneles/orden`. Cada panel lleva `revision`: si otra pantalla lo guardó antes, 409 `revision` con `detalle.actual`.
- Topes: 12 paneles, 24 piezas cada uno, 64 KB los de una cuenta; texto y listas, acotados. El orden de las piezas es el de la lista, sin coordenadas. Cada pieza lleva solo lo de su tipo (400 `error.panel.pieza`).
- Se validan tipos y topes, **no existencia**: lo que una pieza nombra puede dejar de existir, y se guarda y se devuelve igual. Un panel no da más permisos que los de quien lo mira: cada pieza pide sus datos como siempre.
- **Escena:** un panel con `escena`. Cambia el tema y las cámaras de esa pantalla mientras está abierta; no manda nada a equipos ni toca las preferencias. El tope de video (4 a la vez, 2 en pared) es de la interfaz.
- **Pared:** un admin le pone uno **suyo** (`PUT /ajustes/paredes/{llave}/panel`; queda en la bitácora). La pared lee ese y ninguno más; si se borra, vuelve a su pantalla.
- Evento `inventario` con objeto `panel`, **solo a las sesiones de esa cuenta** y a las paredes que lo enseñan. Los paneles se borran con la cuenta y no van a la bitácora.

**Cambios programados** (`/programadas`). Una acción de un puerto, de una vez o semanal, en `zona`. Nunca `guardar`, planes ni plantillas.
- **PIN al programar.** El ejecutor guarda el permiso (acción, puerto, valor, horario y quién), nunca el PIN. A la hora el núcleo se lo pide, y lo corre solo si ese permiso existe, **él** ve que es su hora (±5 min) y esa ocasión no se ha corrido. Sin permiso del ejecutor no hay forma de correr nada sin PIN.
- **Puertos:** los que no están en `protegidos.json`, todas sus acciones. Con **solo aviso** ahí, únicamente `bounce` y `poe_reiniciar` (se restauran solas), con `confirmado` (428) y el aviso a la vista. Con algo bloqueado, ninguna. Los de la lista de puertos intocables (por donde se llega a la Pi y a internet), jamás: 403 `error.programada.puerto`, al programar y otra vez a la hora. `AccionDisponible.programables` y `noProgramable` lo dicen antes.
- **El aviso aceptado es parte de lo programado:** si se pone, se quita o cambia después, `no_se_hizo` (`programada.no.aviso`). Un puerto en `protegidos.json` sin aviso ni bloqueos cuenta como «en la lista»: mismas acciones que con aviso, sin `confirmado`.
- **Cambiar el PIN revoca** todos los permisos dados con el anterior, y volver a él no los revive: siguen en la lista con `motivoNo` `programada.no.pin_cambio` hasta cancelarlas y volver a programar.
- Quien programó se reconoce por su cuenta, no por el nombre.
- Si el puerto deja de casar con lo programado (cambió su descripción, ya no da energía, se volvió troncal o protegido), `no_se_hizo`. Cancela cualquier admin.
- **Se revalida todo a la hora:** quien la programó sigue siendo admin activo, hay PIN configurado, puerto, estado, valor, plan sin cerrar y turno. Lo que no pasa es `no_se_hizo`, con su motivo. Si se mandó y no quedó, o el switch no contestó, `fallo`. **Ninguna se repite.**
- **Pi apagada o reloj:** si a su hora el núcleo no corría, o la hora saltó o no está sincronizada, esa ocasión no se corre después: `no_se_hizo`, en la bitácora y 7 días en Salud. Una hora que salta hacia delante no dispara nada de en medio; una que regresa no repite lo ya corrido: la agenda vuelve a la hora buena y lo dice con un `no_se_hizo`.
- **Cambio de horario:** una hora que no existe ese día se corre en la siguiente que exista; una que existe dos veces, en la primera. `siguiente` la calcula el núcleo.
- `GET /programadas/simular` (admin) dice cuándo tocaría y si hoy se podría, sin crear nada. 409 `error.programada.igual` si ya hay una activa igual. Topes: 20 activas, 366 días.
- **Cancelar** no pide PIN: quita riesgo; queda en la bitácora. Evento `programada` al crear, cancelar o cambiar de corrida (a la pared no le llega); el avance es el evento `accion` de siempre, con `programada` y `quien` = quien la programó.

**Reporte** (`/operacion/reportes/{mes}`). Datos que ya hay, por mes de la zona de la casa; Frontend arma el HTML y no se manda a nadie. Cada sección trae su `cobertura`: qué tanto se midió y por qué no está entero. De los puertos solo se guardan 30 días de tráfico y errores: de un mes pasado esa parte puede salir incompleta. Lo que no se midió o ya no se guarda va nulo, nunca 0: un día con solo una caída importada no cuenta como medido.

**Tendencias** (`/operacion/tendencias`). Por puerto: errores, descartes, velocidad negociada y pruebas de cable; la señal es de clientes Wi-Fi fijos (un puerto no tiene). Compara los últimos 7 días con los anteriores: hacen falta al menos 14, con datos en 10; lo demás va en `sinHistoria` con cuánto falta. Dice qué se midió y con qué `regla`, nunca «va a fallar»; `puedeSer` es lo que se vio a la vez y también lo explicaría.

**Maqueta** (`GET /casa/maqueta`, con sesión: admin, lector y pared). La geometría que antes iba compilada en la página pública, tal cual y sin proyectar; `no-store`, como todo. `tipo` y `abierto` los calcula el núcleo, para no mirar nombres. `acostado` es nulo en lo importado antes del 1.8: el importador no lo guardaba.

**Filamento: no va en 1.8.** Lo que llega por MQTT no trae gramos por impresión, y en el repositorio no hay una respuesta real de la lista de tareas que ya se baja para la portada. Falta verla.

## v1.9 (2026-12-01, ola 4b: bloquear y desbloquear en el Wi-Fi)
Solo agrega. **Se construye y queda apagado** (`"ewc": {"direccion": "IP_EWC:22"}` en `ejecutor.json`; la llave, el usuario, la huella y los intocables, en archivos `ewc_*` que deja `operar.sh ewc` junto a los secretos; los intocables son `[{"mac","porque"}]`, `nombre` opcional): sin dirección, usuario, llave, huella o lista de intocables, `GET /red/wifi/bloqueos` contesta `no_configurado` y qué falta, y pedir un cambio da 503 `error.bloqueo.no_configurado` sin gastar el PIN ni abrir ninguna conexión. Sin hallazgos ni avisos en otro lado.
**`bloqueos.yaml`** es la lista cerrada: leer la lista, bloquear, desbloquear y sacar. Aparte de `acciones.yaml`, que sigue siendo solo de puertos.
- **Leer** (`GET …/bloqueos`, admin y lector; la pared no): lo que dice el controlador, no lo que Tonatiuh cree. Se le pregunta a lo más una vez por minuto y solo si alguien mira; si tarda más de 1.5 s se contesta lo último sabido (de hace menos de 2 min) o 503, y lo que llegue se avisa con `inventario`, objeto `bloqueos`. `bloqueados` nulo = no se sabe; vacío = no hay. Si no se pudo leer, `bloqueados` y `leido` son los de la última vez que sí, o nulos.
- **Cambiar** (`POST …/bloqueos`, admin, PIN): `accion`, `mac` y el `nombre` que la persona vio. Si ese nombre ya no es, 409 `nombre` con `detalle.actual`. Sin `confirmado`, 428 con `detalle.nombre`, `detalle.mac` y `detalle.avisos`.
  El 428 y lo que se niega van antes del PIN, como en las acciones. 202, y sigue en el evento `bloqueoWifi` o en `…/cambios/{id}`; `enCurso` y `ultimo` son para quien entra a media.
- **Por MAC** (`GET …/bloqueos/{mac}`): si se puede y por qué no, por dónde entra ahora, si está bloqueada y sus `avisos`. Si no está configurado, `puede` falso con ese motivo. 404 una MAC nunca vista.
- **Motivo:** obligatorio al bloquear, de 1 a 100 caracteres (con acentos); se enseña en la lista mientras se sepa de qué cambio es.
- **El aparato desde el que se pide** se busca por su dirección. Si no se reconoce (por la VPN, por ejemplo), no se niega y va el aviso `bloqueo.aviso.desde`; la lista de intocables sigue mandando.
- **Si quedó guardado no se puede saber** (Tonatiuh no lee la configuración de arranque del controlador): no hay campo, y `bloqueo.aviso.reinicio` va siempre. Evento `inventario` con objeto `bloqueos` cuando cambia la lista leída (a la pared no).
- **Se niega:** 403 `intocable` (archivo aparte, nunca vacío; solo se edita en la Pi), 403 `propio` (el aparato desde el que se pide, si se reconoce), 403 `de_la_red` (módem, switch, controlador, AP o router del inventario), 400 una MAC de difusión, multicast o ceros, 404 una que nunca se vio en el Wi-Fi, 409 `ya` o `no_esta`, 429 `tope` (5 bloqueos por hora, contados en el ejecutor; desbloquear no cuenta).
- **Desbloquear** solo lo que está `a_mano` en el controlador, lo haya puesto Tonatiuh o no. Lo que el controlador excluyó solo lo quita él; lo que no se reconoce no se ofrece.
- **`hecha` solo si se leyó de vuelta.** Si la sesión se corta después de mandar algo, se vuelve a leer una vez; si no se puede, `revisar` con `quedo` `no_se_sabe`. No se repite ni se deshace solo. Al arrancar no se escribe: lo que iba a la mitad queda `revisar`.
- **`sesion`:** si se pidió sacar al aparato. Que haya salido no se comprueba; bloqueado y sin sacar es `hecha`, y `detalle` lo dice.
- **Huella:** si la del controlador cambia, no se autentica ni se manda nada; estado `huella`, 502 `error.controlador.huella` y un renglón en la bitácora. No se acepta desde la pantalla.
- **`avisos`:** siempre a la vista: no se guarda (al reiniciarse puede perderse, salvo que alguien guarde), no alcanza cable ni otros routers (con sus nombres del inventario) y una MAC rotatoria vuelve con otra.
- **Línea de tiempo:** tipo y origen `accion` (los valores de hoy, para no romper la interfaz), equipo `ewc`, carril `configuracion`, con su `quien`; el texto es `linea.bloqueo.*`. La bitácora lleva el `motivo`; al controlador solo llega `Tonatiuh-` y los últimos 8 dígitos del id.

## v1.10 (2026-12-01, ficha y versiones)
Solo agrega, y todo es opcional: el inventario de hoy queda igual. Paso 1 de `docs/superpowers/specs/2026-12-01-conectores-y-ficha-design.md`.
**Ficha** (`EquipoNuevo` y `Equipo`): `serie`, `softwareSO`, `softwareVersion`, `compra`, `garantia`, `etiquetas` y `documentos`, escritos por el dueño. Como los demás campos: lo que no se manda no cambia; vacío lo quita. Se deshace como cualquier edición. `Equipo` los trae siempre; a la **pared** no le llega ninguno. **Al lector no le llegan serie ni documentos**, en ningún lado: ni en lo leído, la historia, la línea de tiempo, las revisiones o la bitácora (ahí se quitan del equipo guardado, y el `hash` sigue siendo el del renglón entero), ni al buscar con `q`.
- **Garantía:** `garantiaDias` lo calcula el núcleo con el día de la casa. Las que están por vencer se cuentan en la interfaz con la lista; no son hallazgo.
- **Documentos:** un enlace (`https`; `http` solo a una IP privada o a un nombre `.local`, `.lan` o sin punto; sin usuario ni contraseña; el servidor nunca lo abre) o una nota. No se suben archivos.
- **Etiquetas:** `GET /equipos/etiquetas` da la lista propia con cuántos equipos en uso las llevan; `GET /equipos?etiqueta=` filtra; repetida, los que llevan todas. Mayúsculas iguales, acentos distintos. `q` busca también en la serie y las etiquetas. No tienen efecto sobre permisos.
- **Reemplazo:** el nuevo hereda las etiquetas; serie, software, compra, garantía y documentos son del aparato y se quedan con el viejo.

**Lo leído** (`Equipo.softwareLeido`; nulo = no se lee o no se ha podido) nunca se mezcla con lo escrito a mano: son campos distintos y ninguno llena al otro. Dice de qué `fuente` salió, desde cuándo se ve así y cuándo se leyó por última vez; si el equipo deja de contestar, se queda lo último con su fecha.
- **De dónde:** `snmp` (`sysDescr` y ENTITY-MIB, en cualquier equipo que se lea por SNMP), `restconf` (el controlador y sus AP, en una consulta aparte: si falla no tumba la lectura del Wi-Fi), `sistema` (la Pi: en `version` el kernel, y en `so` el sistema solo si Release deja leer el `os-release` del anfitrión) e `ipp` (la impresora, en la misma petición de hoy). El switch y el controlador, cada 6 horas; la Pi y la impresora, con su lectura de siempre.
- **Se casa con el inventario por su MAC o su dirección**, no por ser «el switch». Si no casa con un solo equipo en uso, no se atribuye a nadie.
- **Se queda a mano:** Bambu (hay que mandarle una orden), Tapo (hay que abrirle sesión), el DVR (nadie ha visto qué contesta el suyo) y todo lo demás. Nada se lee si obliga a escribir.
- Si una parte no la deja ver la vista SNMP, ese dato es nulo; una lectura a medias o ilegible no borra ni cambia nada.

**Historia** (`GET /equipos/{equipo}/versiones`): `datos` por cursor, un renglón por dato que cambió: antes, después y entre qué dos lecturas. La primera vez que se ve algo no es un cambio. Si el dato pasa a nulo no es un cambio; cuenta contra lo último que sí se supo. Lo escrito a mano ya tiene su historia en las revisiones; `escrito` dice quién puso lo de hoy y cuándo, y `leidoNo` por qué no hay lectura. Se guardan 100 por equipo.
**Línea de tiempo:** tipo y origen `version`, carril `otros`, sin autor (`noSeSabe` dice por qué), `equipoId` el del inventario y `equipo` `switch`, `ewc` u `otro`. Evento `inventario` con objeto `equipo` y `linea`.
**Lo que cambia para Frontend:** tres listas cerradas crecen (`CambioLinea.equipo`, `.tipo` y `origenes[].tipo`): `Linea.svelte` no compila hasta agregar `version`. Contrato y Frontend entran juntos.

## v1.11 (2026-12-01, conectores)
Solo agrega: `GET /ajustes/conectores` (admin y lector; la pared no) y **`conectores.yaml`**, la lista cerrada. Paso 2 de `docs/superpowers/specs/2026-12-01-conectores-y-ficha-design.md`.
**Lo que se ve no cambia:** las mismas fuentes con los mismos id y ritmos, el mismo inventario y las mismas acciones; ninguna respuesta de hoy cambia. Lo comprueban dos pruebas de paridad fijadas con el código de antes (`/ajustes/fuentes`, `/equipos` y `/acciones` en la integración, y lo que agenda el recolector).
- **Conector:** todo lo que se lee, se descubre o se escribe pasa por uno. Cada uno dice qué **fuentes** llena (una fuente es de un solo conector, salvo `camaras`: `tapo` y `dahua`), si **descubre** (`macs`: lo nuevo va a por aprobar, nunca al inventario solo), qué **escribe** (el nombre de su lista cerrada; leer nunca escribe y escribir es solo del ejecutor, con PIN y bitácora), qué **reconoce** y cómo (`configuracion`, `inventario` o `propio`), su **tope** y lo que **no sabe**.
  Son 14: `cisco-ios`, `cisco-ewc`, `tapo`, `dahua`, `bambu`, `ipp`, `pc`, `github`, `upnp`, `sondas`, `internet`, `velocidad`, `pi` y `syslog`. Se compilan dentro; no se cargan en caliente.
- **Configuración y secretos, por servicio** (solo en `conectores.yaml`, no en la API): `recolector` para leer (`recolector.json` y su archivo de secretos) y `ejecutor` para escribir (`ejecutor.json` y lo que está junto a sus secretos: los `ewc_*` del bloqueo). «?» = opcional (campo o secreto); obligatorio es solo lo que el código exigía al armar antes de los conectores (d2e5770): host y secretos SNMP del switch, URL y huella del EWC, `go2rtc` con cámaras, y servidor y secretos de Bambu. Sin `GITHUB_TOKEN` o sin los de MQTT, su conector corre como antes. **El ejecutor no cambia:** lo que escribe, cómo se configura y cuándo se apaga sigue igual; el bloqueo del Wi-Fi, encendido en la Pi, sigue encendido.
- **Estado (solo de leer):** `apagado` sin su bloque en `recolector.json`; `incompleto` con el bloque a medias o mal: no corre, `falta` nombra lo que falta (campos o secretos, nunca su valor) y `error` dice por qué. **Hoy eso tumba al recolector entero; desde 1.11 solo a ese conector.** `no_se_sabe` si el recolector no contesta, o si corre y todavía no entrega. Si corre, el peor de sus fuentes, igual que `/ajustes/fuentes`, con el `error` de esa fuente. Escribir lo dice cada escritura (p. ej. `GET /red/wifi/bloqueos`).
- **Fallas:** una entrega de más de `lecturaKb` se descarta y el error es «lectura de N KB, tope M». Un pánico se reintenta con espera creciente (el doble cada vez, hasta 30 min; al leer bien vuelve a su ritmo) y el error dice cuándo. Una lectura colgada no se puede matar: no se lanza otra, y cada vez que tocaría leer se repite el error con desde cuándo. Nada se queda callado hasta reiniciar.
- **Topes:** `minimoS` es lo más seguido que entrega hoy (en vivo o ante un cambio); si entrega antes, se queda la última y sale al cumplirse. Go no mide la memoria por conector: el tope es `lecturaKb` por entrega, más la cola de siempre (256 lotes, 8 MB) para todos.
  **`lecturaKb` se fija midiendo:** `mayorKb` es la entrega más grande desde que arrancó el recolector. En esta versión todos son de 16 MB, para que no se descarte nada; se mide `mayorKb` un día en producción y en el paso 3 se fijan en 4 veces lo medido.
- **No sabe** (`noSabe`): uno o más textos por conector, con su clave `conector.nosabe.<id>.<n>` (el `-` del id como `_`).
- **Nombres de puerto:** siguen siendo `Gi…` en el contrato hasta el paso 3 (varios switches); el conector `cisco-ios` es el único que los conoce por dentro.
**Para Frontend:** nada que cambiar; la ruta es nueva y puede esperar.

## v1.12 (2026-12-01, varios switches)
Solo agrega. Paso 3 de `docs/superpowers/specs/2026-12-01-conectores-y-ficha-design.md`. **Con un solo switch no cambia nada visible:** ni una ruta, ni una clave de métrica, ni un respaldo, ni un evento, ni una carpeta. Las pruebas de paridad de 1.11 siguen iguales.
- **El principal** es el de hoy, con la clave `switch`: el bloque `switch` de `recolector.json` y el `switch` de `ejecutor.json`. Todo lo suyo se queda como está: fuente `switch`, métricas `sw.<puerto>.…` y `sw.cpu`…, respaldos `/respaldos/switch`, `protegidos.json`, `CambioLinea.equipo` `switch`. **No hay migración de datos:** nada se mueve ni se renombra, y por eso tampoco hacen falta alias.
- **Los demás** van en `switches: [{clave, …}]`, a lo más 8. La clave cumple `^[a-z][a-z0-9-]{0,23}$`, la escribe el dueño, es la misma en el recolector y en el ejecutor, y no puede ser `switch` ni `ewc`. Cada uno:
  - **Lectura** (`recolector.json`): `{clave, host, puerto?}`, con secretos `SW_<CLAVE>_USUARIO`, `SW_<CLAVE>_AUTH` y `SW_<CLAVE>_PRIV` (la clave en mayúsculas y con `_` en vez de `-`).
  - **Escritura** (`ejecutor.json`, opcional): `{clave, switch, puerto?, protegidos}`, con `SW_<CLAVE>_RW_USUARIO`, `SW_<CLAVE>_RW_AUTH` y `SW_<CLAVE>_RW_PRIV`. Su archivo de protegidos tiene la misma forma que `protegidos.json`. Sin escritura, se lee y no se le ofrece ninguna acción (`motivoNo` `accion.motivo_no.sin_escritura`).
  - **Sin protegidos no se escribe**, como con los intocables del EWC: si a un switch con escritura le falta su archivo de protegidos, o está vacío o no se entiende, el ejecutor no le manda nada y no se le ofrece ninguna acción (`motivoNo` `accion.motivo_no.sin_protegidos`). Se relee en cada orden. El principal sigue como hoy.
  - **Sin CDP no se escribe:** si la tabla CDP de un switch que no es el principal no se puede leer (error, vista sin permiso, o vacía con puertos arriba), no se sabe cuál puerto es el enlace y no se le escribe nada (`motivoNo` `accion.motivo_no.sin_cdp`, error `error.ejecutor.sin_cdp`). El principal sigue como hoy, con Gi0/1 y Gi0/3 en su lista.
  - **Los enlaces entre switches están protegidos siempre**, en todos los switches (el principal incluido), aunque el archivo no los nombre: un puerto cuyo vecino CDP dice ser switch. Un troncal solo no basta, y un AP de vecino no lo es: sus puertos siguen como hoy. Va en `noAplica` como `protegido`, con el aviso `accion.protegido.enlace_switch` («Enlace con {nombre}»). Lo decide el ejecutor con lo que lee antes de cada orden; si no lo puede leer, no escribe.
  - **Con clave propia:** fuente `sw-<clave>`, métricas `sw-<clave>.<puerto>.…` y `sw-<clave>.cpu`…, respaldos `/respaldos/<clave>`, auditoría y silencios por `<clave>`, syslog en su propia carpeta (como cualquier emisor).
  - **Equipo:** el del inventario con su dirección, si casa con uno solo en uso. Si no, `equipo` nulo y nombre = la clave.
- **Rutas:** `GET /red/switches` (los tres roles) da la lista, el principal primero. Las de un switch y sus puertos (`/red/switch`, `…/puertos/{puerto}`, plantillas, simulacro, plan, `GET /acciones`, `/programadas/simular`) aceptan `?switch=<clave>`; sin ella, el principal. `Accion` y `ProgramadaNueva` traen `switch` opcional. `AccionEstado`, `Programada`, `PlanEstado`, `EventoRed`, `CambioLinea` y el evento `trafico` lo traen solo si no es el principal. Una clave que no existe da 404 `no_existe` (texto `error.switch.no_existe`). Un plan, una acción o una programada es de un solo switch; los planes siguen siendo uno a la vez **en toda la casa**.
- **Nombres de puerto:** el que da el switch (su `ifName`), con `^[A-Za-z0-9][A-Za-z0-9./:-]{0,31}$`; ya no se supone `Gi…`. Vienen en el orden del switch. El principal sigue dando `Gi0/1`…, así que lo de hoy no cambia; Gi0/1 y Gi0/3 siguen protegidos. Lo que necesita el modelo de un puerto (PoE, prueba de cable) sigue saliendo de lo que el switch dice que puede. Un puerto que no se sabe leer no se inventa.
- **Dónde está una MAC** (`donde`, `Puerto.macs`, por aprobar, expediente): como hoy, solo en un puerto sin vecino CDP/LLDP. Ni el enlace entre switches ni el puerto de un AP (aunque sea troncal) ubican: los clientes Wi-Fi salen en su AP. Del principal se escribe como hoy (`Gi0/9`); de otro, con su nombre delante (`Sótano Gi0/9`). Si se ve en dos puertos de acceso a la vez, cuenta el de la lectura más reciente, y el hallazgo de MAC en dos lugares sigue igual.
- **`conectores.yaml`** (se cambia junto con el código, para que la prueba del ejecutor siga comparando lo que de verdad lee): `cisco-ios` gana `switches: 'lista?'` en los dos servicios, y los secretos por clave se nombran `SW_<CLAVE>_*`. `noSabe.0` deja de decir «un solo switch» y pasa a «Switches de otra marca: solo Cisco IOS por SNMP».
- **Volver a una versión anterior:** `recolector.json` y `ejecutor.json` no aceptan campos desconocidos. La configuración la arma cada versión al construirse y al desplegarse: `switches` sale de `SWITCHES` en `sitio.conf` (sin él no aparece), `construir.sh` lo quita si ese backend no lee `switches`, y `ajustar.py` deja fuera un switch sin sus tres secretos. Al volver a una versión anterior a 1.12 se usa su configuración, que no lo trae; `actualizar.sh` prueba la ida y la vuelta.
- **Topes:** este paso fija los `lecturaKb` de `conectores.yaml` en 4 veces el `mayorKb` medido en la Pi con 1.11 instalada (los mide el arquitecto).
- **Pendiente (otro paso):** planes de puerto y simulacro en un switch que no es el principal dan 409 `solo_acciones` («En «{clave}» por ahora no hay planes de puerto: solo en el principal»), y sus plantillas lo dicen en `motivoNo`. La auditoría, el diagrama y la IP por ARP siguen siendo solo del principal.
**Para Frontend:** un selector de switch que solo aparece si `GET /red/switches` trae más de uno; con uno solo, la pantalla es idéntica a la de hoy. Con otro elegido, las mismas pantallas con `?switch=` (y `switch` en el cuerpo de acciones y programadas).

## v1.13 (2026-12-01, cámaras ONVIF y RTSP)
Solo agrega. Paso 4 de `docs/superpowers/specs/2026-12-01-conectores-y-ficha-design.md`. **Tapo y Dahua no cambian:** el mismo flujo en go2rtc, el mismo nombre y la misma URL.
**`camaras.yaml`** es la lista cerrada: lo único que se le pregunta a una cámara. **Solo se lee.** Nunca se mueve (PTZ), no se configura, no se le crean ni se le cambian usuarios o contraseñas, no se reinicia, no se actualiza y no se le pide ninguna suscripción.
- **Dar de alta** es como hoy: un equipo con un flujo y su contraseña (`PUT /equipos/{equipo}/secreto`, un archivo 600 por cámara en el recolector). `Flujo.tipo` agrega `onvif` y `rtsp`:
  - `rtsp`: `ruta` (la de la cámara, sin usuario ni contraseña) y `puerto` (sin él, 554). La URL es `rtsp://usuario:contraseña@<IP del equipo>:<puerto><ruta>`.
  - `onvif`: `puerto` del servicio ONVIF (sin él, 80) y `perfil` (sin él, el de menor resolución, como hoy el subtipo 1 de Dahua y `/stream2` de Tapo). El recolector pide `GetProfiles` y `GetStreamUri`, y esa URL, con la contraseña, va a go2rtc. Si la cámara contesta una URL hacia otra dirección, se descarta.
  - Los tres campos son opcionales y no salen si no se usan: un flujo Tapo o Dahua se ve igual que hoy. Uno solo por equipo, `canal` nulo. El nombre del flujo en go2rtc es el id del equipo, como Tapo. A una IP privada de la casa, la del equipo; nada sale de la LAN.
- **Lo que se lee por ONVIF:** `GetSystemDateAndTime` (para la hora del resumen WS-Security), `GetDeviceInformation` (fabricante, modelo, versión y serie), `GetServices`, `GetProfiles` y `GetStreamUri`. La versión entra a la ficha como lo leído con `FuenteVersion` `onvif`, cada 6 horas, igual que el switch.
  **Eventos de movimiento: no se leen.** Pedirlos crea una suscripción en la cámara, y eso ya es escribir. Están en `noSabe` del conector.
- **Descubrir (WS-Discovery):** `POST /camaras/descubrir` (admin) manda un Probe por multidifusión a la LAN, a lo más uno por minuto (429 `error.camara.descubrir_tope`), espera 3 s y contesta lo que llegó. `GET /camaras/descubiertas` da lo último. Lo que conteste desde fuera de la red de la casa se descarta. **Solo propone:** cada una dice si ya es un equipo del inventario (por su MAC o su IP); darla de alta es como cualquier equipo.
- **Probar antes de dar de alta:** `POST /camaras/probar` (admin, sin PIN: no escribe) lee una vez lo mismo que se leería después, con la contraseña de la prueba, que no se guarda ni sale en la bitácora. Si es RTSP, solo `OPTIONS` y `DESCRIBE`. `ok` dice si hay video; si no, `motivo` (claves `camara.prueba.*`). 400 `error.camara.ip_fuera` si la IP no es de la casa.
- **Conectores:** `onvif` (descubre `ws-discovery`; `Conector.descubre` agrega ese valor) y `rtsp`. Llenan la fuente `camaras`, como `tapo` y `dahua`.
- **Al hacerlo (revisión del arquitecto):**
  - La URL de `GetStreamUri` se acepta solo si apunta exactamente a la IP del equipo, por `rtsp` o `rtsps`, sin usuario ni contraseña; el servicio de medios, también en esa IP.
  - **Probar** dice en `basica` si la cámara pidió Basic para el video: el usuario y la contraseña viajarían sin cifrar por la LAN. Con un tope de 128 KB por respuesta RTSP.
  - **Probar:** a lo más 10 s en total y una a la vez en toda la casa (429 `error.camara.probar_uno`). Solo a una IP de la red de la casa (ni la de red ni la de difusión), y solo a los puertos 80, 443, 554, 8000 y 8080, o al que venga en el pedido. Un flujo `onvif` o `rtsp` mal puesto da 400 `error.equipo.flujo_generico`.
  - **Descubrir en la red de la Pi:** desde el contenedor el multicast no sale, así que lo pregunta `recolector -wsd <carpeta> -lan <red> -puerto 37020`, que Release corre en la red de la Pi cuando aparece `<carpeta>/pedir`. El puerto es fijo para que el cortafuegos deje entrar las respuestas. Escribe `wsd.json` (`{preguntado, camaras}`) completo o nada; con un error de red sale con código 1 y no escribe. El recolector, con `"wsd": {"carpeta": …}`, deja `pedir` y espera hasta 6 s; si no llega nada, 503 `error.camara.descubrir_no`. Sin el bloque, 503 `error.camara.no_disponible`, también en `GET /camaras/descubiertas`.
  - **La contraseña de una cámara** va a go2rtc dentro de la URL del flujo y a ningún otro lado: ni en los registros, ni en lo que contesta la API, ni en la bitácora ni en las bases. Una prueba de integración la busca en todo eso. La API de go2rtc solo se alcanza por su socket.
- **Volver a 1.12 con flujos `onvif` o `rtsp`** (hoy la casa no tiene ninguno): el equipo se carga igual, pero 1.12 arma su flujo como uno de Tapo (`/stream2` en el 554), y queda sin video. Editar ese equipo da 400 mientras lleve el flujo: hay que quitarlo o volver a 1.13. Ruta, puerto y perfil se quedan guardados y vuelven con 1.13.
**Lo que cambia para Frontend:** `FuenteVersion` crece con `onvif` y `Flujo.tipo` con `onvif` y `rtsp`: `Ficha.svelte` (el mapa de fuentes) y `equipos/flujos.ts` (el tipo `Video`) no compilan hasta agregarlos. El alta de un flujo `onvif` o `rtsp` y las tres rutas son nuevas y pueden esperar. Contrato y Frontend entran juntos.

## v1.14 (2026-12-02, agentes en PCs y servidores)
Solo agrega. Paso 5 de `docs/superpowers/specs/2026-12-01-conectores-y-ficha-design.md`. **laptop-1 no cambia:** su tema, su formato plano y su usuario siguen igual. **`agentes.yaml`** es la lista cerrada de lo que un agente dice y cómo.
- **Sentido:** el agente publica y la Pi nunca se conecta a la PC. **Se queda en MQTT**, y no en HTTPS con mTLS, por tres razones:
  - ya hay broker, con usuario y ACL por cliente, y laptop-1 publica por ahí;
  - la ingesta la hace el recolector, así que el núcleo no se abre a la LAN;
  - mTLS pediría emitir, instalar y rotar certificados de cliente en cada PC (en Windows, en su almacén). Con MQTT basta una contraseña por equipo.
  El cifrado va en el broker: TLS en 8883 con la CA de la casa para los agentes nuevos (hoy escucha solo en 1883, sin TLS; eso es de Release).
- **Alta, rotación y revocación** (admin, con PIN, en la bitácora): `POST /equipos/{equipo}/agente` crea el usuario `agente-<12 hex>` con una contraseña de 32 o más caracteres que **se enseña una sola vez** (`AgenteNuevo`); Tonatiuh guarda solo su hash. `POST …/agente/rotar` da otra y la anterior deja de servir. `DELETE …/agente` la revoca. `GET …/agente` (admin y lector) dice usuario, tema, fechas y descartados, nunca la contraseña.
  409 `error.agente.ya` si ya tiene; 404 `error.agente.no_hay`; 409 `error.agente.tope` con 24; 503 `error.agente.broker` si no se pudo poner en el broker (entonces no se dio de alta). Cómo llega la credencial al broker (passwd y ACL de mosquitto) se acuerda con Release. Un usuario revocado se deja de tomar en el recolector desde ese momento, aunque el broker tarde en sacarlo.
- **Revisión de 1.14** (lo que cambia del contrato aprobado):
  - **Acuse del broker:** el núcleo escribe `agentes.json` y el host, después de aplicarlo en mosquitto, escribe `aplicado.json` (`{cambiado, aplicado}`), con el mismo `cambiado`. `Agente.broker` y `AgenteNuevo.broker` (`EstadoBroker`) dicen `aplicado` o `pendiente`: pendiente si falta el acuse, no se entiende o es de otro archivo.
  - **Revocar contesta 202** con `AgenteBaja.broker` (antes 204). Mientras el broker no lo acusa, `GET …/agente` sigue contestando con `revocado`. Después da 404.
  - **Retirar o borrar un equipo revoca su agente** en la misma transacción, también al deshacer una reactivación. Una credencial de un equipo retirado se puede ver y revocar.
  - El recolector tira, y cuenta en `descartados`, los mensajes que el broker tenía retenidos. Un lote sin nada nuevo (el recolector o el broker se reiniciaron) no pisa lo último que dijo el agente.
- **Lo que publica** (JSON, `v: 1`, todo opcional salvo `v` y `enviado`): CPU, RAM, horas encendido, discos (hasta 16), servicios vigilados (hasta 32), sistema y versión, y parches pendientes. El sistema va a la ficha como lo leído, con `FuenteVersion` `agente`.
- **Servicios vigilados:** `serviciosVigilados` del equipo (hasta 32). Uno que el agente diga inactivo pone al equipo en `aviso`; uno que no diga no se sabe.
- **Lo que nunca hace:** no se suscribe a nada, no recibe órdenes ni archivos, no ejecuta lo que mande Tonatiuh, no abre puertos y no publica fuera de su tema. Su usuario solo puede escribir en su tema.
- **Topes:** 16 KB por mensaje; se toma a lo más uno cada 30 s (se sugiere cada 60 s); hasta 24 agentes. Lo que no se entiende, lo de más y lo de antes de tiempo se tira y se cuenta en `descartados`.
- **Estados:** como hoy con laptop-1. Callado 10 min (`calladoS`): caído, o aviso si «Se apaga a propósito», como un equipo que duerme; sin quien escuche, desconocido. Al volver a publicar, ok.
- **El agente:** solo se especifica: tema `tonatiuh/agente/{usuario}/estado`, QoS 0, sin retener, y el ejemplo de `agentes.yaml`. El binario o script para Windows y Linux va después.
- **Conector:** `agente`, que llena la fuente `agentes`.
**Lo que cambia para Frontend:** `FuenteVersion` crece con `agente` (el mapa de `Ficha.svelte`). Lo demás es opcional: `Computadora.servicios`, `so`, `parches` y `parchesRevisado`; `serviciosVigilados` en el equipo; y las rutas del agente.

## v1.15 (2026-12-02, ponerlo al día y exportar/importar)
Solo agrega. Paso 6 de `docs/superpowers/specs/2026-12-01-conectores-y-ficha-design.md`, con el alcance que fijó el arquitecto el 2026-12-02 (ver «Fuera» al final).
**Exportar** (`GET /ajustes/exportar`, solo admin, sin PIN; asiento `exportar` en la bitácora con cuántos equipos llevó): un JSON, `Exportacion`, con `formato` (hoy `1`), la versión, commit y contrato de quien lo hizo, cuándo y quién. Si pasa de 8 MB, lo que acepta importar, no sale: 409 `error.exportar.grande`.
- **Lleva** lo que escribió el dueño: la red de la casa (prefijo y DHCP), los equipos con su ficha completa (serie y documentos incluidos: es solo de admin), interfaces, lugar, vigilancia, flujos y `serviciosVigilados`, también los retirados; enlaces, diagrama, los pisos como se guardan (`PisoExportado`, con todo lo del plano: la maqueta sale de ellos y no se exporta aparte), las programadas activas y los silencios de auditoría (con su huella).
- **Nunca lleva** secretos ni hashes: ni contraseñas de cámaras, ni el PIN, ni usuarios (llevan su hash), ni llaves de pared, ni credenciales de agentes, ni los `.env`. Tampoco lo que se lee o se va juntando: historial, bitácora (tiene su propia exportación), respaldos de configuración, versiones leídas, estados.
- **Plantillas:** son la lista cerrada de `plantillas.yaml`, compilada dentro; no son datos y no se exportan. El `contrato` del archivo dice cuáles había.
- Lo que en `Equipo` sale de la red (`estado`, `estadoDesde`, `interfaces[].ip`, `softwareLeido`, `garantiaDias`, `revision`) va para leerse y se ignora al importar.

**Importar**, siempre en dos pasos y nunca a medias:
1. **Simulacro** (`POST /ajustes/importar/simulacro`, admin, sin PIN, no cambia nada): dice qué **agrega**, qué **cambia** (con qué campos) y qué **quita**, los **conflictos** y los **avisos**, y da una `huella`. El archivo manda: lo que no trae se quita. Los equipos se casan por `id`. Quitar un equipo es retirarlo (como hoy, con su historia), no borrarlo.
   - **Conflictos** (no se puede aplicar): una MAC o una IP fija que ya es de otro equipo que se queda, o una programada para un switch que no existe aquí.
   - **Conflictos** también: dos equipos vigentes del archivo con el mismo AP; una programada (con la bandera) que no pasa lo que pide `programar` (switch que se escribe, cuándo, puerto programable); un silencio de un equipo que no hay aquí (`importar.conflicto.equipo`).
   - **Silencios:** se casan por equipo y hallazgo; entran a nombre de quien importa y con la hora de la importación.
   - **Pisos:** los que se agregan o cambian se validan como para dibujarlos (color `#RRGGBB`, altura, topes de muros, cuartos y puntos).
   - **Avisos:** un equipo nuevo con video no trae contraseña (se pone después, como hoy); uno que se retira y tiene agente pierde su credencial (como al retirarlo a mano, 1.14); sin `programadas`, cuántas trae.
2. **Aplicar** (`POST /ajustes/importar`, admin, **con PIN**): el mismo archivo, la `huella` y la misma bandera `programadas` del simulacro. Si el archivo o lo guardado cambiaron desde el simulacro, 409 `error.importar.cambio`; con conflictos, 409 `error.importar.conflicto`. En una sola transacción; antes, el núcleo exporta lo que había a `datos/importaciones/antes-<momento>.json` y lo dice en `antes`: importarlo lo deja como estaba. Se guardan los 10 últimos; los más viejos se borran (nunca el recién hecho). Si pasa de 8 MB, se guarda igual y la respuesta lo dice en `avisos` (`importar.aviso.antes_grande`). Una sola revisión del inventario y un asiento `importar` con los conteos.
   - **Programadas:** escriben en la red cuando les toca. Sin `programadas: true` (en el simulacro, `?programadas=true`), las de aquí no se tocan, ni se quitan ni se cambian, y las del archivo no entran. Con él se casan por id como lo demás: entran a nombre de quien importa con permisos nuevos del ejecutor (con el PIN de la petición), y las que salen se cancelan. El simulacro dice con cuál se hizo (`conProgramadas`) y la huella lo incluye: aplicar con otra bandera da 409 `cambio`.
   - **Nunca toca secretos:** las contraseñas de cámaras siguen en el recolector por id de equipo, y por eso un equipo que conserva su id conserva su video. Usuarios, llaves de pared, PIN y agentes no cambian.
- **Versiones:** cada formato nuevo trae su conversión desde el anterior, y nunca se deja de leer uno viejo (`convertido` y el aviso `importar.aviso.convertido`). Uno **más nuevo** que el que sabe esta versión se rechaza con 409 `error.importar.mas_nueva`, que dice de qué versión es. Por eso la entrada (`ArchivoImportado`) solo exige `formato`: un campo que esta versión no conoce no debe acabar en un 400 sin explicación. Hasta 8 MB (400 `error.importar.grande`); lo que no es una exportación, 400 `error.importar.formato`.

**Ponerlo al día** (`Acerca`, que ya ven los tres roles):
- `desde`: cuándo arrancó por primera vez la versión que corre.
- `disponible`: la que está lista en la laptop, con versión (la misma forma que la que corre, `2026.12.02-0f2a87d237`, con sufijos como `-ensayo`), commit, contrato y cuándo se preparó, `nueva` (es distinta de la que corre y su `preparada` es posterior al `desde` de la que corre; no se compara por número), `cambios` (qué cambia) y `pasos` (lo que hay que hacer a mano), como los escribió Release y sin traducir.
- **De dónde sale:** de `avisos/disponible.json`, que deja `desplegar.sh` desde la laptop, con la misma forma que `VersionDisponible` menos `nueva`. Se lee como `filtro.json`; si falta o no se entiende, `disponible` es nulo. **La Pi nunca busca versiones en internet**, y la instalación sigue saliendo de la laptop con `desplegar.sh`. La pantalla no instala nada: dice qué hay y que se pone desde la laptop.

**Para Frontend:** todo es nuevo y opcional. `Acerca.disponible` y `desde` (Ajustes → Acerca), Exportar (un botón que descarga) e Importar (subir, enseñar el simulacro, aplicar con PIN).
**Fuera de 1.15** (decidido por el arquitecto): CSV y YAML de NetBox, y «versión vista contra versión conocida» por equipo (necesitaría fuentes de internet).

## v1.16 (2026-12-02, de la auditoría)
Solo agrega, salvo que la pared ya no lee `computadoras`. Son las decisiones del arquitecto sobre la sección «ARQUITECTO» de la auditoría de `main` ff42a98.
- **Syslog sin comprobar** (`CambioLinea.sinComprobar`): lo que solo dice el syslog (sus orígenes son solo `syslog`) se marca «según syslog, sin comprobar» hasta que lo confirme algo leído por SNMP, SSH o RESTCONF, o un respaldo de configuración. El syslog no trae autenticación: cualquiera en la red puede mandar un datagrama con la IP del switch. Un `CONFIG_I` de hasta 1 KB (uno de verdad mide menos de 300 bytes; uno más largo va al cupo normal, con su tope de bytes) no cuenta en el cupo de lo demás del emisor: se descarta solo por encima de 60 por minuto por emisor (una ráfaga solo ciega ese minuto), y se avisa en Salud (`config_topado`). Al llegar al tope de MACs seguidas, sale la vista hace más tiempo que no es de un equipo del inventario, y se avisa en Salud (`macs_tope`).
- **No se midió** (B13 y energía): un tramo sin datos (recolector parado, sin lectura) es un hueco, no «fuera» ni cero.
  - `presenciaLinea`: un hueco ya no sale como franja con `enCasa: false`; queda como espacio entre franjas. La respuesta sigue siendo un arreglo: no cabe un `huecos` al lado sin romperla.
  - `Energia.huecos`: los tramos del mes sin datos (`Hueco`, `{desde, hasta}`); `horas` son las medidas, y con 0 los ceros no son medidos.
- **Importar programadas** (B8): con `programadas: true`, cada programada que entra o cambia trae en el simulacro `programada` (`ProgramadaImportada`): switch, acción, puerto, valor, cuándo y su aviso, con el mismo texto que el 428 de `programar`, y cómo entra. Sin aviso entra activa; con aviso entra **por confirmar** (`Programada.porConfirmar`, `activa: false`, sin permiso del ejecutor; aviso `importar.aviso.por_confirmar`), y el dueño la confirma una por una con PIN en `POST /programadas/{id}/confirmar` (`confirmarProgramada`), con su 428 de siempre. Una que no está por confirmar: 409 `error.programada.no_por_confirmar`.
- **Cámaras:** si `editarEquipo` cambia la IP, la MAC o el flujo de un equipo con contraseña de video puesta, la contraseña se borra (`secreto: falta`), salvo que la petición traiga un PIN bueno en `X-Pin` (`PinOpcional`; malo o bloqueado: 403 o 423, y no cambia nada). Así nadie sin PIN manda la contraseña guardada a otra dirección. «Probar cámara» nunca manda Basic por http sin cifrar: si la cámara solo acepta eso, el motivo es `camara.prueba.basic_sin_cifrar` y no se intenta.
- **Tope de importación:** se queda en 8 MB. El tope de 64 KB de cuerpo del núcleo exceptúa simulacro e importar (ya era así); Release sube Caddy solo para esa ruta.
- **Pared:** no lee `computadoras` (sistema, servicios y parches). El `error` de `Fuente` (en `/ajustes/fuentes` y en el evento `fuente`) llega completo solo al admin; lector y pared reciben el texto público, sin direcciones, usuarios ni URLs.
- **Bloqueo del PIN:** sigue global y en memoria, como ya decía el contrato.

**Para Frontend:** `sinComprobar` en la línea de tiempo («según syslog, sin comprobar»); huecos en presencia (espacio entre franjas) y en energía (`huecos`, y `horas: 0` sin ceros como dato); en el simulacro de importar, el detalle de cada programada y su aviso; en Programadas, las `porConfirmar` con su aviso y un botón de confirmar con PIN (y el 428); al editar un equipo con video, avisar que cambiar IP, MAC o flujo sin PIN borra la contraseña, o pedir el PIN; la pared ya no pide `computadoras` (403).

## v1.17 (2026-12-03, ficha Wi-Fi y el TP-Link del estudio)
Solo agrega. Encargo del dueño: al hacer clic en un equipo (mapa, Equipos, Wi-Fi) se abre una ficha como el «Client Details» del 9800.
- **Ficha** (`GET /red/wifi/clientes/{mac}?horas=24`, `fichaWifi`, los tres roles; `FichaWifi`):
  - `conexion`: `wifi` (lo ve el controlador), `tplink` (lo ve el TP-Link del estudio, o su MAC solo se ve detrás del puerto del switch donde cuelga: nunca `cable`), `cable` o `ninguna`.
  - `ahora` (`EstadoWifi`), de lo que ya se guarda en `series.muestras` y de la última lectura: SSID, AP, banda, canal, RSSI, SNR, velocidad, IP, `conectadoDesde`, y del controlador `protocolo` (802.11ax/ac/n…, en la consulta de siempre), `flujos` espaciales, `vlan` y `autenticacion` (en una consulta RESTCONF aparte, con su propio plazo de 15 s: si falla o tarda, solo esos quedan nulos y la lista de clientes sale igual). Lo que no venga es nulo.
  - `calidad` (`CalidadWifi`), con umbrales fijos: RSSI ≥ −67 buena, de −67 a −75 regular, < −75 mala; SNR ≥ 25 buena, de 15 a 25 regular, < 15 mala. Gana la peor; con una sola, esa. La `calidad` de `ClienteWifi` sigue la misma regla desde 1.17.
  - `tplink` (`ClienteTplink`): lo que dice el TP-Link de él (IP, nombre, banda, tráfico y la señal si su firmware la da; si no, nula y `nota` lo dice, con `textos.nota` = `tplink.sin_senal`).
  - `historia` (`HistoriaWifi`) en el rango: cambios de AP, desconexiones (no se vio con el controlador midiendo), `huecos` (el controlador no midió; no cuentan como desconexión) y la serie de RSSI y SNR por tramo guardado.
    - Cuentan también la desconexión que ya venía del principio del rango (si se había visto antes de él: uno que llegó a media tarde no estaba desconectado) y la que sigue abierta (se fue y no ha vuelto: termina en `hasta` del rango).
  - **La pared** ve solo lo mínimo: `ip`, `vlan`, `autenticacion` e `historia` nulos. Lector y admin, todo. La misma regla en las listas de `ClienteWifi` (`clientesWifi`, `sinIdentificar` y los clientes de `foto`): la pared no recibe `ip`, `vlan` ni `autenticacion`, tampoco de los clientes del TP-Link.
- **`ClienteWifi`** gana, opcionales: `via` (`ewc` | `tplink`; los clientes del TP-Link salen con `ap` «TP-Link estudio», no «sin Wi-Fi»; sin datos del controlador, `clientesWifi` da igual los del TP-Link leídos hace menos de dos vueltas, y el 503 `error.sin_datos.wifi` queda solo para cuando no hay ni uno ni otro: que el controlador no ha dado datos lo dice el estado de la fuente `ewc`), `protocolo`, `flujos`, `vlan` y `autenticacion`.
- **Fuente nueva `tplink`** (conector `tplink`): el TP-Link del estudio (Archer AXE75 / AXE5400) por la API de su página web; no tiene SSH ni SNMP.
  - Solo lectura. Cada 15 min (96 veces al día) entra, lee los clientes y sale en seguida. La contraseña viaja como la manda el aparato (su página no tiene HTTPS): el dueño la usa solo para el TP-Link.
  - Si el aparato no acepta usuario o contraseña («login failed»), **no vuelve a intentar hasta que cambien los secretos**: la fuente queda `caido` con `textos.error` = `tplink.contrasena` y Salud lo dice (`tplink_contrasena`). Así nunca llega al bloqueo de 2 h. Se guarda en el almacén del recolector, junto al bloqueo, una huella con sal de usuario y contraseña (nunca la contraseña), y sobrevive al reinicio.
  - Cualquier otro rechazo del login (otro `errorCode` o `success: false`) cuenta igual que la contraseña mala: solo «user conflict» y «exceeded max attempts» tienen su trato.
  - Si el logout falla, lo leído vale, se registra en el log, y no abre otra sesión hasta que el aparato caduque la suya (se supone 30 min; se medirá en el ensayo): esas vueltas son `aviso` con `tplink.sesion_propia` (no «otra sesión de administrador»).
  - Antes de entrar deja en la marca «dentro desde» y la quita al salir. Si el recolector muere dentro, al arrancar sabe que la sesión abierta es suya y espera a que caduque (`tplink.sesion_propia`).
  - `recolector -tplink-una-vez` (con la misma configuración): entra, lee, sale e imprime cuántos clientes vio y si cerró la sesión, sin contraseña ni datos de los clientes; respeta el bloqueo y la contraseña mala. Es para el ensayo supervisado con el aparato real. Comparte la marca con el recolector bajo un candado (flock en el almacén): mientras la vuelta suelta lo tiene, la vuelta normal se salta sin tocar el aparato ni mandar lote; la suelta espera el candado hasta 1 min.
  - Si hay otra sesión de administrador abierta (la del dueño), **no la expulsa**: esa vuelta no lee, la fuente queda en `aviso` con `textos.error` = `tplink.ocupado`, y reintenta en la siguiente.
  - Credenciales `TPLINK_CONTRASENA` y, opcional, `TPLINK_USUARIO` («admin» si falta) en el archivo de secretos del recolector; las pone el dueño y nunca salen en un log. Configuración: `tplink.url` y, opcional, `tplink.puerto`.
  - El login (RSA y AES) va con la librería estándar: sin dependencias nuevas.
  - `Fuente` gana `textos` (opcional) para decir por qué en los dos idiomas.
- **Equipos detrás del TP-Link:** uno cuya MAC solo se ve detrás del puerto del switch donde cuelga el TP-Link sale «vía TP-Link estudio» (`lugar.tplink`), no como cableado al switch, y la presencia lo cuenta. Ese puerto no va fijo: es el puerto de orilla (sin vecino CDP) donde el switch ve la MAC del propio TP-Link (un equipo vigente del inventario, no retirado, con la IP de `tplink.url`, fija o según la tabla ARP; otra MAC de la ARP no cuenta), y si se mueve, lo sigue; si no se puede deducir, el de `tplink.puerto` (y si el inventario sabe la MAC del TP-Link, él tampoco sale «vía TP-Link estudio»).
  - Sin lectura del TP-Link (o antes de la primera) nadie sale «vía TP-Link estudio»: no hay puerto fijo de respaldo. La presencia del estudio sí sigue contando por Gi0/3 en ese caso, como antes de 1.17. El propio TP-Link nunca sale «vía TP-Link estudio».
  - Lo guardado no se reetiqueta: la etiqueta vale para lo visto en ese puerto desde que se dedujo; lo visto ahí antes sigue como «switch Gi0/x».

**Para Frontend:** la ficha al hacer clic en un equipo o cliente; `via` y «vía TP-Link estudio» en la lista del Wi-Fi y en Equipos; la calidad con la peor de RSSI y SNR; `tplink.sin_senal` cuando no hay señal; la fuente `tplink` en Ajustes → Fuentes (con `tplink.ocupado`, `tplink.sesion_propia`, `tplink.bloqueado` y `tplink.contrasena`).
- **El TP-Link** (AXE75 v1, firmware 1.10.5; lo que dice su página, sin entrar): HTTP en el 80; login con firma (RSA de la contraseña, AES-128-CBC del cuerpo, firma por trozos), usuario fijo «admin»; los clientes salen de su lista de equipos, sin los desconectados ni los sin IP; al terminar, **siempre** cierra la sesión, también si la lectura falla.
  - Nunca pide entrar «a la fuerza» (eso expulsa al otro): «user conflict» es `tplink.ocupado` y se reintenta en la siguiente vuelta.
  - «exceeded max attempts» bloquea la entrada 2 h: la fuente queda `caido` con `tplink.bloqueado`, **no reintenta** en esas 2 h y Salud lo dice (`tplink_bloqueado`).
  - «login failed»: `tplink.contrasena`, `caido`, no reintenta hasta que cambien los secretos, y Salud lo dice (`tplink_contrasena`).
  - No da la señal por cliente: `ClienteTplink.rssi` es nulo (con `tplink.sin_senal`) y esos clientes no tienen calidad. Gana `cableado` (por cable al TP-Link) e `invitado`.
**Para Release:** el bloque `tplink` en `recolector.json` y los dos secretos; el simulador y su ensayo en `real.sh`; el ensayo supervisado con `recolector -tplink-una-vez`.

## v1.18 (2026-12-03, el login del TP-Link real)
No cambia la API. El AXE75 del estudio contestaba 403 al login: su certificación activa otro esquema en su página.
- **Antes del login** lee, sin cifrar y sin sesión, la certificación del aparato (`POST /cgi-bin/luci/;stok=/device_config?form=config`, `operation=read`, su `data.certification`) y decide por ella. Si la página no está o falla, queda el esquema de 1.17.
  - «IMDA TS RG-SEC», «SG CLS L1 STAGE2» o «EU CE RED» (RG, SG_L1_S2, CE_RED): el hash de usuario y contraseña es SHA-256 (no MD5). Las demás («US FCC», «EU CE»…) no cambian nada.
  - SG_L1_S2 («SG CLS L1 STAGE2», el del estudio), además:
    - la firma del login va en RSA-OAEP (SHA-1, MGF1-SHA1, sin etiqueta), aleatoria;
    - la contraseña sigue en PKCS#1 v1.5;
    - después del login, cada petición cifrada se firma con `h` = SHA-256 de su data cifrada (replace_hash), con HMAC como en 1.17.
  - Sus llaves son de 1024 bits.
- **Un 403 al login** es `tplink.rechazo` («la contraseña o el protocolo»; fuente `caido`, Salud `tplink_rechazo`): no reintenta hasta que cambien los secretos. Así un esquema que no casa nunca bloquea al dueño.
- **«multiple login»** (el aparato vio varios entrar a la vez y se cierra 2 h) es el bloqueo: `tplink.bloqueado`, sin reintentar en 2 h, Salud `tplink_bloqueado`.
- **Si `device_config` falla de paso** (red, plazo, 5xx), esa vuelta no entra y se reintenta en la siguiente: nunca termina en contraseña mala. Solo un 404, o un `success: false`, deja el esquema de 1.17.
- **La huella de la contraseña mala lleva el esquema** con que se intentó (la certificación que dijo el aparato y la versión del esquema; la certificación se guarda en la marca, sin tocar el aparato mientras espera). Si cambia el esquema, se intenta una vez con el nuevo: una marca de 1.17 no aplica a 1.18.
**Para Frontend:** una clave más en Ajustes → Fuentes, `tplink.rechazo`, y la regla de Salud `tplink_rechazo`.
**Para Release:** el modo SG_L1_S2 en su simulador y en `real.sh`; después, el ensayo supervisado con `recolector -tplink-una-vez`.

## v1.19 (2026-12-03, los clientes del TP-Link como los del controlador)
Solo agrega. Lo que se ve en la Pi: el TP-Link ya se lee, pero a sus clientes les faltaban velocidad, «conectado desde», SSID e historia.
- **Velocidad y «conectado desde»** de los clientes del TP-Link salen de su lista de equipos (`loadDevice`):
  - `mbps` = su `txrate` en Mbps, con un decimal (menos de 1 Mb/s no sale como 0). `mbps` de `ClienteWifi` y `EstadoWifi` pasa a ser número con decimales; los del controlador siguen enteros.
  - `desde` / `conectadoDesde` = la hora de la lectura menos su `onlineTime`.
  - Nulos si no los da.
- **SSID:** el TP-Link no lo da por cliente. Se lee de su configuración Wi-Fi al arrancar y luego una vez al día (una banda que falló, a la hora), en la sesión de esa vuelta y solo lectura; en memoria, nunca en disco. Cada banda tiene su propio plazo (10 s), aparte de la lista de clientes (`/admin/wireless?form=wireless_2g`, `wireless_5g` y, si existen, `wireless_5g_2` o `wireless_6g`, cifradas, `operation=read`). A cada cliente le toca el de su banda (su `deviceTag`). Nulo si esa banda está apagada o la lectura falla.
  - **Regla dura:** esas respuestas traen también la contraseña del Wi-Fi (`psk_key`, `wpa_key`, `encryption`). Del JSON descifrado se toman solo `ssid` y `enable`, y lo demás se descarta en el momento. No se guarda, no se registra, no sale en errores, lotes, almacén, pruebas ni fixtures. El simulador da un `psk_key` de mentira y una prueba exige que no aparezca en nada de lo que produce el conector.
- **Ficha (`FichaWifi.ahora`):** de un cliente que solo ve el TP-Link sale del TP-Link: `ap` «TP-Link estudio», banda, `ssid`, `mbps`, `ip` y `conectadoDesde`. Señal, canal, calidad, protocolo, flujos, VLAN y autenticación quedan nulos. La pared, como siempre, sin IP, VLAN, autenticación ni historia.
- **Historia:** las lecturas del TP-Link se guardan en las series como las del controlador: `ap` «TP-Link estudio», banda y velocidad, con RSSI y SNR nulos. Lo cuentan:
  - «Conectado» en horas, la historia de la ficha (señal por tramo, cambios de AP entre el controlador y el TP-Link) y el «Registro» de 7 días del equipo, que deja de decir «sin Wi-Fi»;
  - las cuentas por AP y por banda.
  - **Cada fuente cierra solo lo suyo.**
    - La lectura del TP-Link solo puede dar por idos a los de «TP-Link estudio»; la del controlador, solo a los demás.
    - Lo de la otra fuente no se toca: ni se va, ni se estira, ni se reanota con la hora de ahora. Tampoco al arrancar, llegue primero el lote que llegue.
    - Quien falta en una lectura buena de su fuente se fue en esa vuelta.
  - **Lo no medido es hueco** (regla de 1.16). Mientras una fuente no se lea bien (el TP-Link ocupado, bloqueado o caído; el controlador callado), lo suyo queda en hueco, no en salida. Al volver a leerse, sigue la historia.
  - **Huecos por fuente:** cada cliente usa los huecos de su fuente (los del TP-Link, de la métrica `tplink.medido`, que se anota en cada lectura buena). Un cliente del TP-Link no hereda los huecos del controlador, ni al revés. Quien anduvo por los dos, los de ambos.
  - **Quien ven los dos lo lleva el controlador** si su lectura está vigente (3 min). Si no, lo toma el TP-Link. Sus tramos van a su ritmo: lecturas cada 15 min son un solo tramo.
  - La lista sigue mostrando a los clientes del TP-Link hasta dos vueltas.
  - En «dónde se vio» sale «vía TP-Link estudio» (`lugar.tplink`), no «AP TP-Link estudio».
- **`bloqueable`** (nuevo, obligatorio) en `ClienteWifi` y `FichaWifi`: solo lo que ve el controlador se puede bloquear desde Tonatiuh (`via` ewc; en la ficha, `conexion` wifi). Con `false` no sale el botón «Bloquear».
  - `cambiarBloqueoWifi` con «bloquear» y una MAC que ahora solo ve el TP-Link da **409** `error.bloqueo.solo_cisco` («solo se puede bloquear lo que ve el controlador Cisco»).
  - Un aparato visto solo en el TP-Link no cuenta como «visto en el Wi-Fi» para bloquear.
  - Si el TP-Link lleva rato sin leerse y lo último que lo vio fue el TP-Link, sigue el 409.
  - El 409 `solo_cisco` se revisa primero, antes de ver si los bloqueos están configurados en la Pi: sin ellos también sale el 409, no el 503.
- **Formatos de `loadDevice`** (de cómo los pinta su página; número o cadena, se leen como `parseInt`):
  - `txrate` y `rxrate` vienen en kbps: `mbps` = txrate / 1000, con un decimal. Vacío, 0 o −1 es sin dato.
  - `onlineTime` viene en segundos. 0 o ausente es sin dato.
  - `downloadSpeed` y `uploadSpeed` vienen en bytes por segundo: `bajadaBps` y `subidaBps` son ×8 (bits por segundo; en 1.17 salían sin multiplicar).

**Para Frontend:** el botón «Bloquear» solo con `bloqueable`; velocidad, «conectado desde» y SSID de los clientes del TP-Link; la ficha de uno del TP-Link con `ahora` lleno (sin señal ni calidad).

## v1.20 (2026-12-03, «Dispositivos comunes» y el tope medido de cada conector)
Solo agrega.
- **Grupo automático «Dispositivos comunes»** (en: «Everyday devices») en el diagrama `principal`. Lo llena el núcleo en cada lectura; no se guarda como nodos.
  - En `Diagrama.grupos` con `automatico: true`, id fijo `00000000-0000-4000-8000-00000000c0e5`, `titulo` «Dispositivos comunes» y `textos.titulo` = `diagrama.grupo.comunes`.
  - `equipos`: los ids de equipo que van en él (ids, no nombres), ordenados por el nombre del equipo.
  - Va debajo de los demás grupos: x alineada a la izquierda de ellos, y por debajo del más bajo, y ancho el de la franja de los grupos (al menos 400). Su `alto` va en 0: el frontend acomoda los equipos en rejilla y calcula el alto. Sin grupos, en (0, 0).
  - Entra todo equipo vigente (no retirado) **sin `Nodo`** en el diagrama que sea personal (`telefono`, `tableta`, `computadora` o `laptop`; el catálogo no tiene reloj), o que sea `otro` (sin clasificar) y se haya visto por Wi-Fi (controlador o TP-Link).
  - Lo puesto a mano no se toca. Si el dueño arrastra uno a otro grupo, se guarda como `Nodo` normal y sale del automático.
  - Los equipos del automático también están en el diagrama: sus `enlaces` vienen como los de los demás.
  - Un equipo personal nuevo ya no recibe `Nodo` al darse de alta: va al automático hasta que el dueño lo ponga. Uno aprobado desde «por aprobar» (`otro`) tampoco lo recibía. Los que ya tienen nodo lo conservan.
  - En `guardarDiagrama` el grupo automático se ignora. Un `Nodo` con su id como `grupo` no se guarda, y el equipo vuelve al automático. Si ese equipo no cabe en el automático, la respuesta es **400** `error.diagrama.solo_comunes` y no se guarda nada.
  - **Fuera del diagrama** sigue siendo un estado previsto del editor: un equipo vigente sin nodo que no cabe en el automático (por ejemplo, una tableta que pasa a tv, o un `otro` que lo último que lo vio ya no es el Wi-Fi) queda fuera del diagrama, en la lista de equipos, y nadie le pone un nodo solo. Lo que el dueño quita del diagrama no vuelve. **Leer el diagrama nunca escribe.**
- **`mayorKb` guardado:** la entrega más grande de cada conector se guarda en el almacén del recolector, junto con desde cuándo se mide. Sobrevive a reinicios e instalaciones. `GET /conectores` da `mayorKb` y `mayorKbDesde`.

- **Usuario MQTT de los agentes:** `agente-` y el id entero del equipo en hex, sin guiones (32 cifras; `agentes.yaml` y `AgenteNuevo`/`Agente` con `^agente-[0-9a-f]{32}$`). Antes eran las 12 últimas cifras, que podían chocar con ids escritos a mano. No hay agentes dados de alta en la casa: nada que migrar.

- **Restos del TP-Link:**
  - La línea de presencia de quien anda por el TP-Link usa los huecos del TP-Link (`tplink.medido`), no los del controlador, y su piso es el del estudio.
  - En los tramos del TP-Link, la gracia de la presencia y el mínimo de desconexión de la ficha son su ritmo (17 min), no 10. Cambiar de banda entre dos vueltas no es «fuera» ni «desconectado».
  - `conectores-mayor.json` se escribe de un golpe: temporal, fsync y rename.
  - `recolector -tplink-una-vez` imprime también la certificación que leyó (`certificación: …`, o «ninguna»).
  - Un `txrate` menor de 50 kbps es `mbps` nulo, no «0.0».

**Para Frontend:** el grupo automático con su rejilla y su alto; arrastrar desde él crea un `Nodo` normal; no mandarlo de vuelta como grupo.
**Para Release:** `pi/agentes.py` y sus pruebas con el usuario de 32 cifras.

## v1.21 (2026-12-03, topes medidos y los últimos pendientes)
Solo cambia valores y agrega un hallazgo.
- **Topes:** con lo medido en la Pi (mayorKb: cisco-ewc 9.4 KB, cisco-ios 6.4 KB, sondas 1.4 KB, tplink 1.0 KB, los demás menos de 1 KB), `lecturaKb` es 512 en todos los conectores, salvo syslog y tplink, que van en 1024. Ya no es provisional (16 MB).
- **Hallazgo de Salud `conector_cerca_tope`** (revisar): la entrega más grande de un conector (`mayorKb`) pasa de la mitad de su `lecturaKb`. Dice el conector, el tamaño y el tope (`hallazgo.conector_cerca_tope.que`/`.revisar`). Así se sabe antes de que se descarte una lectura.
- **TP-Link:** con una marca de contraseña mala o de rechazo, cada vuelta lee `device_config` (sin sesión; no es un intento de entrar). Solo si `device_config` contestó bien y su certificación pide otro esquema que el de la marca, se intenta una vez con el nuevo. Un 404, un rechazo o un fallo no cuentan como cambio: si el aparato alterna entre contestar y no, no se gastan intentos.
- **Para cerrar lo de Frontend:**
  - El 400 al soltar en «Dispositivos comunes» un equipo que no cabe lleva `codigo` `solo_comunes`, igual que su texto (`error.diagrama.solo_comunes`).
  - **Series (`Serie.puntos`):** lo no medido sale como hueco, un punto sin `v`. Vale en medio y también al final del rango, en las cuatro formas: tramos crudos, por hora desde tramos, por hora guardada y las tasas de los puertos (crudas y por hora). La hora en curso, que aún no tiene resumen guardado, sale de las crudas, así que el hueco final solo aparece si de verdad falta medición. Con eso la gráfica no necesita adivinar el final.
  - `textos/en.yaml`: comillas inglesas (“ ”), no «», también en los textos de 1.12 (`error.switch.no_existe`, `sin_escritura`, `solo_acciones`).
  - **Prueba de cable (`pares`):** cada par gana `distanciaEs`. Es `largo` si es el largo del par (bien, sin terminar) y `falla` si es la distancia a la falla (abierto, en corto…). Nula sin distancia.
  - **Errores de fuente públicos:** los que no traen nada secreto viajan con su clave también al lector y a la pared, en `/ajustes/fuentes` y en el evento `fuente` (`Fuente.textos.error`). Son los del TP-Link y, desde 1.21, Bambu con la identidad rechazada (`error.bambu.rechazada`, «Vuelve a vincular la impresora»). Los demás siguen tapados con el genérico.
