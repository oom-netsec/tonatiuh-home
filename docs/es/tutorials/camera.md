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

Las cámaras se agregan una por una, como equipos.

1. En **Equipos**, presiona «Agregar aparato», busca la marca de tu cámara (o `ONVIF`, `RTSP`) y abre su ficha. El buscador no tiene un campo de dirección para cámaras: su ficha dice que se agregan como equipos y ofrece **«Agregar la cámara»**.
2. **«Agregar la cámara»** abre **«Dar de alta»** con el tipo ya puesto en Cámara, el tipo de video elegido (ONVIF, RTSP, Tapo o Dahua) y la marca en Modelo. Sigue sus pasos:
   - **«Qué apareció»**: la MAC de la cámara, si la sabes (opcional).
   - **«Quién es»**: un nombre y el tipo de video. Ahí puedes probar la cámara con **«Probar antes de dar de alta»**: escribe **«IP de la cámara»** (por ejemplo `192.0.2.20`), **«Usuario»** y **«Contraseña»** con el usuario de solo ver del paso 2 y presiona **«Probar»**; lee la cámara una vez, en todos los tipos de video (ONVIF, RTSP, Tapo y Dahua). Ese usuario y esa contraseña son solo para la prueba y no se guardan.
   - **«Dónde está»**, **«Cómo se vigila»** y **«Revisar»**, y guarda.
3. Abre la ficha de la cámara nueva. Junto a **«Video»** dice «falta contraseña»: presiona **«Poner»** y escribe el usuario de solo ver del paso 2 en **«Usuario»** y **«Contraseña»**. Sin este paso la cámara no tiene video.

![La pantalla Cámaras con las cámaras de demostración](../../img/tutorials/es/camera-cameras.png)

La cámara ya aparece en **Cámaras**, con su lugar en la casa y si está en línea. El video está apagado hasta que la tocas o presionas **Encender todas**.

Ninguna cámara del catálogo está verificada todavía con una cámara real; si la tuya funciona, un «Reporte de equipo» ayuda ([cómo](../devices/cameras.md#reporta-tu-modelo)).

Sigue: [una PC con el agente](pc-agent.md).
