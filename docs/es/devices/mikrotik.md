# MikroTik

*English: [devices/mikrotik.md](../../devices/mikrotik.md)*

<a id="routeros"></a>
## RouterOS

RouterOS 7: routers, CHR y switches CRS en modo router. Los lee el conector **mikrotik** por la API REST de RouterOS (https).

**Verificado:** en el software del fabricante: RouterOS 7.25.3 (CHR, en una VM), Tonatiuh 0.4. El conector lo leyó en vivo en el laboratorio con el grupo de solo lectura de abajo, por http simple en el servicio `www`. https en `www-ssl` (paso 2) es la configuración recomendada, pero no es lo que corrió el laboratorio. Todavía no en un equipo real, y el Wi-Fi no está verificado (la VM no tiene radios).

### Crea el usuario de solo lectura

1. Crea un grupo solo con read, api y rest-api, y un usuario en él. En una terminal del router (WinBox, WebFig o SSH), con Tonatiuh en 192.0.2.10 como ejemplo:

   ```text
   /user group add name=tonatiuh-read policy=read,api,rest-api
   /user add name=tonatiuh-ro group=tonatiuh-read address=192.0.2.10/32 password="<una contraseña larga y aleatoria>"
   ```

   La política `read` deja ver la configuración y el estado, pero no cambiarlos. `address` deja entrar al usuario solo desde la dirección de Tonatiuh (según la documentación de MikroTik para RouterOS 7.26).
2. Activa el servicio www-ssl (https) y fija su huella: por www (http) la contraseña viaja sin cifrar. www-ssl necesita un certificado; si el router no tiene, basta uno firmado por una autoridad de certificación que crees en el mismo router, como abajo (según la documentación de MikroTik para RouterOS 7.26):

   ```text
   /certificate add name=tonatiuh-ca common-name=tonatiuh-ca key-usage=key-cert-sign,crl-sign
   /certificate sign tonatiuh-ca
   /certificate add name=router-https common-name=router.example
   /certificate sign router-https ca=tonatiuh-ca
   /ip service set www-ssl certificate=router-https disabled=no
   ```

3. En «Agregar aparato», escribe la dirección del router (por ejemplo `https://192.0.2.1`), el usuario de solo lectura `tonatiuh-ro` y su contraseña, y presiona «Probar conexión». «Probar conexión» muestra la huella del certificado que vio para que la fijes; sin una huella fijada no se lee nada por https.

### Lo que verás

- Arrendamientos DHCP e interfaces
- Clientes Wi-Fi y de CAPsMAN
- Su nombre, modelo, versión y tiempo encendido

### Lo que no verás

- RouterOS 6: no tiene API REST
- CPU y memoria: no se leen
- Clientes y radios Wi-Fi: aún sin verificar en el software del fabricante (las VMs del laboratorio no tienen radios)

### Lo que encontró el laboratorio

Con RouterOS 7.25.3 CHR (la imagen oficial de MikroTik) en una VM, un usuario en un grupo de solo lectura leyó `system/resource`, las interfaces y el arrendamiento DHCP de un cliente simulado por REST, por http simple (el servicio `www`, no `www-ssl`). Una escritura (agregar una dirección) fue rechazada con "not enough permissions", y una contraseña equivocada fue rechazada. El grupo necesita las tres políticas, `read,api,rest-api`: sin `api`, RouterOS 7.25.3 contesta 500 a todo el REST. CHR no tiene radios Wi-Fi en una VM, así que no se pudieron mostrar clientes Wi-Fi ni de CAPsMAN.

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión de RouterOS, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
