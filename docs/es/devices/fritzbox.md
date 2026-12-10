# AVM FRITZ!Box y routers con TR-064

*English: [devices/fritzbox.md](../../devices/fritzbox.md)*

TR-064 es una interfaz local estándar que algunos routers ofrecen a las apps de la red de la casa. Tonatiuh la leerá con el conector **tr064**.

<a id="fritzbox"></a>
## FRITZ!Box

Routers AVM FRITZ!Box, leídos por TR-064 con el conector **tr064**.

**Estado:** el conector tr064 llega en una actualización próxima. Todavía no hay nada verificado, y «Agregar aparato» lo muestra como no disponible. Se hizo a partir de la especificación pública; aún no se han grabado respuestas reales. Ya puedes preparar el usuario.

### Crea el usuario de solo lectura

1. Activa «Permitir acceso para aplicaciones» (TR-064). En la página de la FRITZ!Box está en los ajustes de red de la red doméstica (**Red doméstica → Red → Configuración de red**, con la vista avanzada encendida) (ruta de menú todavía sin confirmar en un firmware concreto).
2. Crea un usuario de FRITZ!Box sin permisos de ajustes (todavía sin confirmar). En **Sistema → Usuarios de FRITZ!Box**, agrega un usuario `tonatiuh-ro` con `<una contraseña larga y aleatoria>`, deja sin marcar **Configuración de FRITZ!Box** y no le des acceso desde internet (ruta de menú todavía sin confirmar en un firmware concreto).
3. Cuando llegue el conector: en «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar».

### Lo que verás

- Equipos conectados
- La WAN y su tráfico

### Lo que no verás

- Los FRITZ!Repeater y los detalles de la malla

<a id="other-tr064"></a>
## Otros routers con TR-064

Routers de proveedor (de tu compañía de internet) que ofrecen TR-064. Los leerá el mismo conector **tr064**.

**Estado:** el conector tr064 llega en una actualización próxima. Todavía no hay nada verificado, en ningún router.

### Prepáralo

1. Revisa en la página del router si se puede activar TR-064. Puede llamarse TR-064, «acceso para aplicaciones» o «apps de la red doméstica» (todavía sin confirmar). Si no existe esa opción, tu proveedor lo tiene apagado y Tonatiuh no puede leer el router de esta forma (todavía sin confirmar).
2. Si el router deja crear usuarios, crea uno sin permiso para cambiar ajustes; si no, la opción con menos privilegios es la contraseña del propio router, usada solo para leer.
3. Cuando llegue el conector: en «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar».

### Lo que verás

- Equipos conectados
- La WAN y su tráfico

### Lo que no verás

- Si el tuyo responde: muchos proveedores apagan TR-064

Si el tuyo no responde TR-064, la guía de [UPnP](other.md#upnp) quizá todavía muestre el estado y el tráfico de su WAN.

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión del firmware (FRITZ!OS), y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
