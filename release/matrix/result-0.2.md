# Matriz 0.2

La matriz completa (23 VMs, `pi-real` y `pi-real-lectura`) va con el ensayo de cierre. Hasta entonces, lo probado en el camino.

## Limpieza de red al desinstalar (Docker real)

Paquete de 0a79cad: debian13-amd64, debian12-amd64, ubuntu24.04-amd64, arch-amd64 y alpine3.25-amd64 en verde; en las cinco, tras
desinstalar y sin reiniciar: sin `docker0`, sin reglas de Docker y FORWARD en ACCEPT, como antes de instalar.

## Raspberry Pi de verdad, solo lectura

En la LAN real de la casa, con permiso del dueño solo para leer y sin credenciales: aquí van verde o rojo, la duración y conteos;
los registros se borraron y la Pi quedó limpia.

| Celda | Paquete | Resultado | Duración | Detalle |
|---|---|---|---|---|
| pi-real-lectura-trixie | 0a79cad20c | verde | 7 min 55 s | Raspberry Pi 4, Raspberry Pi OS trixie; 10 de 10 pasos; cuenta por `tonatiuh crear-admin`, sin PIN; ejecutor inerte (sin PIN ni bloques) antes de leer y antes de desinstalar; «En tu red»: 26 equipos; ONVIF (WS-Discovery): 4 cámaras; upnp, ipp, internet y sondas leyeron (estado y entrega guardada); conector host: esRaspberry y temperatura; desinstalado: 74 cosas del manifiesto, ninguna queda, sin `docker0` ni reglas de Docker, FORWARD como antes |
