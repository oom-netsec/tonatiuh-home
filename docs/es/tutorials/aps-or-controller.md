# Puntos de acceso o un controlador Wi-Fi

*English: [../../tutorials/aps-or-controller.md](../../tutorials/aps-or-controller.md)*

Quién está en el Wi-Fi, en qué punto de acceso y qué tan buena es su señal: eso lo saben los puntos de acceso, o el controlador que los maneja.

## 1. Encuentra la guía de tu sistema

| Tu Wi-Fi | Guía | En la 0.4 |
|---|---|---|
| Controlador embebido Cisco Catalyst 9800 (EWC) | [EWC](../devices/cisco.md#ewc) | Disponible |
| UniFi Network (aplicación o consola) | [UniFi](../devices/ubiquiti.md#unifi) | Verificado en el software del fabricante para entrar, el rol y el sitio; clientes, APs y switches todavía no |
| Controlador TP-Link Omada | [Omada](../devices/tp-link.md#omada) | Verificado en el software del fabricante para el token y el sitio; clientes, APs y switches todavía no |
| Un router que también es tu punto de acceso | [Tu router](your-router.md) | Depende del router |
| TP-Link Deco, eero, Google o Nest Wifi | [Deco](../devices/tp-link.md#deco), [Malla en la nube](../devices/other.md#cloud-mesh) | Solo por descubrimiento |

Los sistemas en malla que solo se manejan en la nube no tienen interfaz local que leer: Tonatiuh ve cada unidad en la red, no sus clientes.

## 2. Ejemplo: un controlador

Los controladores piden dos cosas: un usuario de solo lectura y, como usan https, la **huella** del certificado, para que Tonatiuh sepa que habla con tu controlador y con nadie más.

1. En el controlador, crea el usuario de solo lectura como dice su guía (para el EWC: un usuario de privilegio 1 para RESTCONF, [guía del EWC](../devices/cisco.md#ewc)).
2. Copia la huella del certificado del controlador (su guía dice dónde).
3. En «Agregar aparato», elige tu controlador, presiona **Configurar la conexión** y escribe su dirección, la huella y el usuario.
4. Presiona **«Probar conexión»** y guarda.

![Wi-Fi: cuántos clientes tiene cada punto de acceso, y su señal](../../img/tutorials/es/aps-or-controller-wifi.png)

En un minuto aparecen los clientes Wi-Fi con su punto de acceso, su banda y su señal. Lo que entra por cable o por otro router, el controlador no lo ve.

Sigue: [una cámara](camera.md).
