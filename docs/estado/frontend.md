# Estado: frontend

## 0.1

| Qué | Estado | Dónde / por qué |
|---|---|---|
| Nada de la casa original en el frontend: plano inventado, MACs y IPs de documentación, zona UTC, sin `es-MX` fijo en pruebas ni herramientas | hecho | `simulador/casa-ejemplo.yaml`; el simulador y las pruebas ya no leen `legado/`; las herramientas toman `TZ` e `IDIOMA` del entorno |
| Fuera la pantalla del proveedor anterior; nuevo informe del proveedor, genérico | hecho | `routes/operacion/proveedor`, con el nombre que puso el usuario como título |
| Fuera GitHub | hecho | sin sección en Aparatos, sin textos y sin manejador en el simulador |
| `pi` → `host` | hecho | Salud lee `/operacion/host`; voltaje y freno solo si `esRaspberry`; métricas `host.*` |
| `routerEstudio` → `routerTplink` y TP-Link sin «del estudio» | hecho | contrato de backend f524dd1 |
| Asistente de primer arranque | hecho | `routes/primer-arranque`: código, idioma, admin, PIN, velocidad con aviso, proveedor y casa, huella de la CA al final. Sin sesión y con el arranque pendiente, la app lleva ahí sola |
| «En tu red» con «Aprobar todos», portada con el inventario vacío | hecho | `routes/equipos/en-tu-red`, `lib/equipos/EnTuRed.svelte` |
| Textos es/en completos | hecho | `pruebas/unidad/idioma.test.ts` revisa claves, datos, plurales, nada suelto y nada sin usar |
| Pruebas de unidad y de navegador de lo nuevo | hecho | `pruebas/unidad/simulador.test.ts` (primer arranque) y `pruebas/navegador/v01.spec.ts` |
| Manual de usuario es/en con capturas del simulador | hecho | `docs/es/usuario.md`, `docs/user.md`, `docs/es/capturas/` y `docs/screenshots/` (se rehacen con `npm run capturas`) |
| Suite real (`npm run real`) | hecho | binarios nativos de este repo en red aislada, contra el contrato real: 36 de 36 (35 en la corrida completa; la que faltaba, `3-flujos`, 14 de 14 tras su ajuste) |
| Suite real contra el compose, en la laptop | no se hará en 0.1 | instalar el compose tocaría el equipo (CLI, unidad, IP y zona reales); el compose de punta a punta lo cubre la matriz en las VMs. Posible mejora: un guion rootless con raíz temporal |
| `REGION` (`es-MX`/`en-US`) para fechas y números | no se hará en 0.1 | no es un idioma fijo: es el formato que corresponde a cada idioma configurado. Pasar a `es` cambia `1,234.5` por `1.234,5` en toda la interfaz; queda a decisión del arquitecto |
| Encabezado `Retry-After` en el 429 del simulador | no se hará | la interfaz no lo usa: muestra el mensaje del servidor, que ya dice cuántos segundos esperar |
| «Agregar aparato» con guías y «Pared» con el plano del usuario | no se hará en 0.1 | son de la 0.2 según la hoja de ruta del diseño |

## 0.2

| Qué | Estado | Dónde / por qué |
|---|---|---|
| «Agregar aparato»: asistente por tipo de conector, campos con su etiqueta (es/en), secretos que solo dicen «puesto», probar conexión y guardar | hecho | `routes/equipos/aparatos/agregar`, `lib/equipos/conectores.ts`; «Configurar» en Ajustes → Fuentes |
| Solo lectura: el ejecutor (escrituras) no se configura en la interfaz | no se hará en 0.2 | lo dice el diseño 0.2: otra superficie de riesgo, con su propio diseño después |
| «Pared» con el plano: pisos desde cero (crear, editar, quitar, hasta 8) con medidas, fondo por piso debajo de los cuartos y estirado a su medida, importar el plano, poner y arrastrar equipos con ratón y teclado, estado vacío | hecho | `routes/ajustes/plano`, `lib/casa/Plano.svelte`, `CasaIso.svelte` |
| Calibrar el fondo con dos puntos | no se hará en 0.2 | decisión del arquitecto: el fondo se estira a las medidas del piso |
| Pruebas | hecho | unidad (`conectores.test.ts`), navegador (`v02-agregar.spec.ts`, `v02-plano.spec.ts`) y real (`5-v02.spec.ts`, contra el núcleo 0.2) |
| El simulador no decodifica las imágenes (solo mira la cabecera) | no se hará | el núcleo sí: la prueba real cubre la imagen ilegible |

## 0.3 — audit (2026-12-08)

| What | Status | Where / why |
|---|---|---|
| F1: the live «since» comes from the live change, not the old reading | done | `vivo.desdeDe`; unit and browser tests |
| F2: charts with no fixed range draw negative series (dBm) | done | `grafica.ts` `ejeAuto`; unit and browser tests |
| F3: «Import plan» confirms which floors it replaces | done | `ajustes/plano`; browser test |
| F4: the wall keeps its key through a network error; only a real 401 forgets it | done | `pared/+page.svelte`; browser test |
| Global dialogs outlive a lost session | done | the layout closes them when the session ends; browser test |
| The camera «cinema» picks by index | done | it follows the camera by id |
| `video.ts`: endless retry on 403/404; unguarded `JSON.parse` | done | 403/404 stop with «no video»; a bad message ends the try; browser test (403) |
| «Pending»: ticked MACs that are no longer pending | done | unticked when the list changes; browser test |
| A server refusal of a new user loses what was typed | done | the form comes back with the data and the reason; browser test |
| The plan editor hides later changes | done | after saving, the server's place stands again; browser test |
| Putting a device with no place needs a pointer | done | with the keyboard it goes to the middle of the floor and its marker takes the focus; browser test |
| Tests: no browser in another time zone | done | scheduling with the browser in Asia/Tokyo still speaks in the house time |
| Tests: branches that depend on a race | done | the common cause (an event sent before the page opens its live connection) is fixed in the simulator: a new connection gets the test events of the last 2 s; browser test with a late connection |
| Lists cut at 500 and 200 without saying so | done | the inventory, the retired list and the palette follow every page (`lib/api/juntar.ts`); unit and browser tests |
| «Give it this MAC» may change the wrong interface | done | with several interfaces the person picks which one, and the confirmation says which MAC it replaces; browser test |
| `{#each}` keys that may repeat | done | lists from the server with no unique field (steps, labels, rooms, times, AP names, discovered cameras…) are keyed by position; browser test with repeated steps |
| Gate (Caddy): `handle_errors` without security headers | Release | it lives in Release's Caddyfile; the architect passed it to Release |
| Gate (Caddy): no HSTS | by design | with a local CA per installation, after a reinstall HSTS would make the browser block the panel with no way to accept the new certificate |
