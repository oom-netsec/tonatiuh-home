# Firewalls OPNsense

*English: [devices/opnsense.md](../../devices/opnsense.md)*

<a id="opnsense"></a>
## OPNsense

Firewalls OPNsense. Los lee el conector **opnsense** por la API REST de OPNsense, con una llave de API de un usuario que solo tiene dos privilegios.

**Verificado:** en el software del fabricante: OPNsense 26.7 (imagen nano, en una VM), Tonatiuh 0.4. El conector lo leyó en vivo en el laboratorio con los dos privilegios de la llave de abajo. Todavía no en un equipo real.

### Crea el usuario de solo lectura

OPNsense no tiene un interruptor de «solo lectura»: sus privilegios son por página y por ruta de la API. El ajuste con menos privilegios es un usuario con solo los dos privilegios de abajo.

1. Crea un usuario solo con los privilegios que dice la guía, y una llave de API para él. En **System → Access → Users**, agrega un usuario `tonatiuh-ro`. Marca la opción de generar una contraseña revuelta (nadie necesita entrar con ella a la página web) y no le pongas grupo (ruta de menú todavía sin confirmar en un firmware concreto).
2. En los **Privileges** del usuario, agrega solo estos dos:
   - **Status: Interfaces** (`page-status-interfaces`): las interfaces y su estado;
   - el privilegio de DNS/DHCP de **Dnsmasq** (`page-services-dnsforwarder`): los arrendamientos DHCP.
3. Guarda y, en el mismo usuario, en **API keys**, crea una llave. OPNsense baja un archivo chico con la llave y su secreto; guárdalo como una contraseña y borra el archivo cuando Tonatiuh ya los tenga (ruta de menú todavía sin confirmar en un firmware concreto).
4. En «Agregar aparato», escribe su dirección y el usuario de solo lectura (la llave y su secreto) y presiona «Probar conexión». Por https, con la huella fijada lee; sin ella no lee nada y «Probar conexión» muestra la huella del certificado que vio para que la fijes.

**Sábelo antes de hacerlo:** no hay privilegio solo de arrendamientos. El de Dnsmasq es el único que cubre los arrendamientos DHCP, y también deja a esa llave cambiar los ajustes de Dnsmasq. Tonatiuh solo lee con ella, pero quien tenga la llave podría cambiar Dnsmasq. Todo lo demás se le niega a esta llave.

### Lo que verás

- Arrendamientos DHCP (Dnsmasq)
- Interfaces (LAN y WAN) con su estado y velocidad (de «media»)
- La WAN

### Lo que no verás

- No hay privilegio solo de arrendamientos: el de Dnsmasq también permite a ese usuario cambiar Dnsmasq
- Gateways: el estado de los gateways no se lee con estos privilegios (OPNsense responde 403; pide otro privilegio que el conector no solicita)
- Tasas de tráfico: las estadísticas de las interfaces también responden 403, así que las tasas quedan desconocidas

### Lo que encontró el laboratorio

Con OPNsense 26.7 (la imagen oficial nano) en una VM, una llave de API cuyo usuario solo tenía «Status: Interfaces» y el privilegio de Dnsmasq leyó el resumen de interfaces y el arrendamiento DHCP de un cliente simulado (`dnsmasq/leases/search`). Una escritura en el firewall y una lectura de la información del sistema fueron rechazadas (403), y un secreto equivocado fue rechazado (401). En el laboratorio las direcciones las repartía Dnsmasq; los arrendamientos de otro servidor DHCP en OPNsense no se comprobaron.

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la versión de OPNsense y el hardware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie, llaves de API ni contraseñas.
