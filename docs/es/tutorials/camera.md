# Una cámara

*English: [../../tutorials/camera.md](../../tutorials/camera.md)*

Tonatiuh muestra el video en vivo de tus cámaras en **Cámaras**. Solo mira: nunca mueve una cámara, ni le cambia ajustes, ni le crea usuarios ([lo que nunca hace](../devices/cameras.md)).

## 1. Encuentra la guía de tu cámara

| Tu cámara | Guía |
|---|---|
| TP-Link Tapo | [Tapo](../devices/cameras.md#tapo) |
| DVR o NVR Dahua | [Dahua](../devices/cameras.md#dahua) |
| Hikvision | [Hikvision](../devices/cameras.md#hikvision) |
| Cualquier cámara ONVIF | [ONVIF](../devices/cameras.md#onvif) |
| Cualquiera con dirección RTSP | [RTSP](../devices/cameras.md#rtsp) |

Las cámaras ONVIF muchas veces aparecen solas: el descubrimiento las propone, y tú decides si las agregas.

## 2. Crea un usuario para ver en la cámara

Sigue tu guía. La idea siempre es la misma: un usuario que pueda ver el video en vivo y nada más (una cuenta de cámara Tapo, un usuario Dahua con vista en vivo, un usuario ONVIF «Media user» en Hikvision).

## 3. Agrégala en Tonatiuh

1. En «Agregar aparato», busca la marca de tu cámara o `ONVIF` y elígela.
2. Escribe la dirección de la cámara (por ejemplo `192.0.2.20`), o su dirección RTSP si es una cámara RTSP simple.
3. Presiona **«Probar»** con el usuario y la contraseña de la cámara. Tonatiuh lee la cámara una vez; esta contraseña es solo para la prueba y no se guarda. Solo las cámaras ONVIF (Hikvision incluida) y las cámaras RTSP simples se pueden probar antes de agregarlas; las cámaras Tapo y los DVR Dahua no.
4. Guarda, abre la ficha de la cámara y escribe ahí su contraseña, una vez. Se guarda cifrada y no se vuelve a mostrar.

![La pantalla Cámaras con las cámaras de demostración](../../img/tutorials/es/camera-cameras.png)

La cámara ya aparece en **Cámaras**, con su lugar en la casa y si está en línea. El video está apagado hasta que la tocas o presionas **Encender todas**.

Ninguna cámara del catálogo está verificada todavía con una cámara real; si la tuya funciona, un «Reporte de equipo» ayuda ([cómo](../devices/cameras.md#reporta-tu-modelo)).

Sigue: [una PC con el agente](pc-agent.md).
