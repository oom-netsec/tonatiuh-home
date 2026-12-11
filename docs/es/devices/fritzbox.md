# AVM FRITZ!Box y routers con TR-064

*English: [devices/fritzbox.md](../../devices/fritzbox.md)*

TR-064 es una interfaz local estándar que algunos routers ofrecen a las apps de la red de la casa. Tonatiuh la lee con el conector **tr064**.

<a id="fritzbox"></a>
## FRITZ!Box

Routers AVM FRITZ!Box, leídos por TR-064 con el conector **tr064**.

**Estado:** el conector tr064 ya está disponible en «Agregar aparato». Se hizo solo a partir de la especificación pública, sin respuestas grabadas, así que todavía no está verificado.

### Crea el usuario de solo lectura

1. Activa «Permitir acceso para aplicaciones» (TR-064). En la página de la FRITZ!Box, ve a **Red local → Red → Configuración de red**, haz clic en **Cambiar la configuración avanzada de red**, marca **Permitir siempre a las aplicaciones** en la sección **Compartir red local** y pulsa **Aplicar** (según la documentación de AVM para FRITZ!OS 8.51 en la FRITZ!Box 7590).
2. Crea un usuario de FRITZ!Box para Tonatiuh. En **Sistema → Usuarios de FRITZ!Box**, agrega un usuario `tonatiuh-ro` con `<una contraseña larga y aleatoria>`, deja apagada **También se permite el acceso desde Internet** y prueba primero con **Configuración de FRITZ!Box** sin marcar (según la documentación de AVM para FRITZ!OS 8.51 en la FRITZ!Box 7590).
   Aún sin confirmar: TR-064 puede necesitar el permiso «Ajustes de FRITZ!Box» (**Configuración de FRITZ!Box** en el menú), y con él la cuenta ya no es de solo lectura. Con ese permiso el usuario puede cambiar los ajustes de la FRITZ!Box; Tonatiuh igual solo lee, pero la cuenta en sí no es de solo lectura. Márcalo solo si «Probar conexión» falla sin él, y solo si lo aceptas.
3. En «Agregar aparato», escribe su dirección y ese usuario y presiona «Probar conexión».

### Lo que verás

- Equipos conectados
- La WAN y su tráfico

### Lo que no verás

- Los FRITZ!Repeater y los detalles de la malla

<a id="other-tr064"></a>
## Otros routers con TR-064

Routers de proveedor (de tu compañía de internet) que ofrecen TR-064. Los lee el mismo conector **tr064**.

**Estado:** el conector tr064 ya está disponible en «Agregar aparato». Se hizo solo a partir de la especificación pública, sin respuestas grabadas, así que todavía no está verificado en ningún router.

### Prepáralo

1. Revisa en la página del router si se puede activar TR-064. Puede llamarse TR-064, «acceso para aplicaciones» o «apps de la red doméstica» (todavía sin confirmar). Si no existe esa opción, tu proveedor lo tiene apagado y Tonatiuh no puede leer el router de esta forma (todavía sin confirmar).
2. Si el router deja crear usuarios, crea uno sin permiso para cambiar ajustes; si no, la opción con menos privilegios es la contraseña del propio router, usada solo para leer. Como en la FRITZ!Box, TR-064 puede necesitar un permiso de ajustes (aún sin confirmar), y con él la cuenta ya no es de solo lectura.
3. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar conexión».

### Lo que verás

- Equipos conectados
- La WAN y su tráfico

### Lo que no verás

- Si el tuyo responde: muchos proveedores apagan TR-064

Si el tuyo no responde TR-064, la guía de [UPnP](other.md#upnp) quizá todavía muestre el estado y el tráfico de su WAN.

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión del firmware (FRITZ!OS), y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
