# Tu primer aparato

*English: [../../tutorials/first-device.md](../../tutorials/first-device.md)*

Antes de agregar nada, mira **Equipos → En tu red**: Tonatiuh ya lista lo que encontró por su cuenta (dirección, MAC, fabricante). Eso es el descubrimiento, y no pide configuración ([lo que ve el descubrimiento](../devices/other.md#anything-else)). «Agregar aparato» va más allá: se conecta a un equipo con un acceso de solo lectura y lee sus datos.

Este recorrido usa una impresora de red, porque no pide ningún usuario. El camino es el mismo para todo lo demás.

1. Abre **Ajustes → Fuentes** y presiona **«Agregar aparato»**.
2. En **Busca la marca o el modelo**, escribe la marca o el modelo (por ejemplo `IPP` o la marca de tu impresora). Si nada coincide, mira «Mi equipo no está» abajo.
3. Elige la entrada. Antes de configurar nada, muestra:
   - **Lo que verás** y **Lo que no**;
   - **Pasos en tu equipo**, y un enlace a la guía completa;
   - el **nivel de verificación**: si se probó en el equipo real, en el software del fabricante, con respuestas grabadas, si lo reportó la comunidad, o **Sin verificar todavía**.

   ![«Agregar aparato» con una impresora de red elegida: lo que verás, los pasos y el nivel de verificación](../../img/tutorials/es/first-device-printer.png)

4. Haz los pasos en tu equipo. Para una impresora: asegúrate de que IPP esté activo ([guía de impresoras](../devices/printers.md#ipp)).
5. Presiona **Configurar la conexión** y escribe la dirección del equipo, por ejemplo `192.0.2.30`. Las contraseñas, si el equipo pide una, se guardan cifradas y no se vuelven a mostrar.
6. Presiona **«Probar»**. Tonatiuh lee el equipo una vez, sin cambiarle nada, y dice qué leyó o por qué no pudo.

   ![El resultado de «Probar» con una impresora que leyó bien](../../img/tutorials/es/first-device-test.png)

7. Guarda. Tonatiuh lo empieza a leer en un momento. El estado de la impresora, la tinta o el tóner y el papel aparecen en su ficha.

**Si «Probar» falla**, el mensaje dice qué salió mal: la dirección, el usuario o algo que hay que activar en el equipo. Revisa los pasos de la guía del equipo y prueba otra vez; nada se guarda hasta que guardas.

**Las entradas marcadas «Llega en la 0.4»** muestran su guía, pero todavía no se pueden configurar. Ya puedes preparar el usuario de solo lectura.

**Mi equipo no está.** Igual aparece en tu red por descubrimiento. Cuéntanos de él con el formulario «Reporte de equipo» ([cómo](../devices/other.md#reporta-tu-modelo)).

Sigue: [tu router o módem](your-router.md).
