# Impresoras

*English: [../../devices/printers.md](../../devices/printers.md)*

Tonatiuh muestra el estado de tus impresoras en su ficha. Nunca lee los trabajos de impresión ni su contenido.

<a id="ipp"></a>
## IPP

Casi cualquier impresora de red habla **IPP** (Internet Printing Protocol, RFC 8011) (según la documentación de la PWG para IPP/2.0: casi todas las impresoras que se venden hoy lo soportan). Tonatiuh la lee con el conector **ipp**, a lo más cada 5 minutos.

**Verificado:** en el equipo, una impresora de red, con Tonatiuh 0.2.

Las preguntas de estado de IPP no piden usuario, así que no hay usuario de solo lectura que crear.

1. Asegúrate de que IPP esté activo (casi siempre lo está). En la página web de la impresora puede aparecer como IPP, IPP Everywhere o AirPrint (ruta de menú todavía sin confirmar en un firmware concreto).
2. En «Agregar aparato», busca la impresora IPP y escribe su dirección (por ejemplo `192.0.2.30`, o su dirección IPP completa si la sabes). Presiona «Probar conexión» y guarda.

| Lo que verás | Lo que no |
|---|---|
| Estado, y niveles de tinta o tóner | Los trabajos de impresión y su contenido: no se leen |
| | Lo que la impresora no publica por IPP |

<a id="bambu"></a>
## Bambu

Impresoras 3D Bambu Lab (series X1, P1 y A1) ligadas a una cuenta Bambu. Tonatiuh las lee con el conector **bambu**.

**Verificado:** todavía no.

**Va por la nube de Bambu, no por el modo LAN.** El conector bambu lee la impresora por el **servicio MQTT en la nube de Bambu**, no directo de la impresora en tu red, así que sale a internet. Solo habla con los servidores de Bambu (`<algo>.mqtt.bambulab.com:8883`): el token nunca se manda a otro lado ni aparece en errores o registros.

1. Necesitas tres cosas: el UID de tu cuenta de la nube de Bambu (solo dígitos), el número de serie de la impresora y un token de acceso.
2. Tonatiuh no consigue el token por ti. Una fuente conocida es una integración Bambu Lab de Home Assistant en la que ya iniciaste sesión.
3. En «Agregar aparato», escríbelos. El campo obligatorio **server** es el servidor MQTT en la nube de Bambu de tu cuenta, escrito como host y puerto sin `mqtts://`: `<algo>.mqtt.bambulab.com:8883`. Tonatiuh rechaza cualquier otra dirección. Qué nombre corresponde a la región de tu cuenta (por ejemplo `us` para la mayoría de las cuentas, `cn` para cuentas en China) todavía está sin confirmar; la misma integración que te dio el token suele mostrarlo. Luego presiona «Probar conexión».
4. Si después la nube rechaza el token, el panel te dice que vuelvas a enlazar la impresora: repite estos pasos con un token nuevo.

**No hay acceso de solo lectura.** El token de Bambu no separa leer de escribir: quien lo tiene puede controlar la impresora. Tonatiuh lo guarda cifrado y solo lee. Lo único que puede cambiar es la **luz** de la impresora, y solo si lo configuras aparte, en sus archivos; cada cambio pide el PIN y queda en la bitácora.

| Lo que verás | Lo que no |
|---|---|
| Avance de la impresión, temperaturas y la vista previa del trabajo | Va por el MQTT de la nube de Bambu, no por el modo LAN: sale a internet |
| | El token de Bambu no separa leer de escribir: Tonatiuh solo lee con él, y la luz es su única escritura, por el ejecutor |
| | La versión (habría que mandarle un comando) |

## Reporta tu modelo

Si tu impresora funciona (o no), cuéntanos con el formulario **«Reporte de equipo»** en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo, la versión del firmware y lo que mostró Tonatiuh. **Nunca pegues direcciones IP, MAC, números de serie, IDs de usuario, tokens ni contraseñas.**
