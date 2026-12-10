# PC y servidores

*English: [../../devices/pcs.md](../../devices/pcs.md)*

<a id="agent"></a>
## Agente

Una PC o un servidor de la casa le cuenta a Tonatiuh cómo está por medio de un **agente**: un programa chico en ese equipo que publica su estado cada minuto. Tonatiuh lo lee con el conector **agent**. El protocolo completo, el mensaje y un agente mínimo que puedes copiar están en [Agentes](../agentes.md).

**Verificado:** todavía no.

**Tonatiuh nunca se conecta a la PC.** El agente solo publica, en su propio tema, en el broker MQTT de Tonatiuh (puerto 8883, con TLS). No recibe órdenes, no corre nada que venga de Tonatiuh y no abre puertos. El broker deja que el usuario de cada agente escriba solo en su tema. Esa es la configuración de solo lectura: no hay nada que cerrar en la PC.

**Nada que configurar para el broker.** El conector de agentes lee por omisión el broker que pone el instalador (`mosquitto:1883`). Solo lo cambias si usas tu propio broker.

1. En «Agregar aparato», crea un agente para la PC. Pide el PIN.
2. Tonatiuh muestra **una sola vez** el usuario, la contraseña y el tema del agente, con una configuración de ejemplo. Cópialos ya: Tonatiuh solo guarda una huella de la contraseña.
3. En la PC, configura un agente con esos datos y el certificado de la CA del broker, como explica [Agentes](../agentes.md), y arráncalo.
4. En un minuto o dos la ficha de la PC muestra sus datos.

**Rotar** da una contraseña nueva y la anterior deja de servir; **Revocar** quita el agente. Los dos piden el PIN. Tonatiuh acepta hasta 24 agentes.

| Lo que verás | Lo que no |
|---|---|
| CPU, memoria, discos y tiempo encendido; también los servicios que elegiste vigilar, el sistema operativo y las actualizaciones pendientes, si el agente los publica | Nada fuera de lo que dice el protocolo de agentes: no ejecuta comandos |
| | Lo que el agente no publica; si deja de publicar, desde cuándo |
| | Por qué un servicio vigilado no está corriendo: solo que no lo está |

Sin noticias en 10 minutos, la PC aparece apagada, o caída si no se apagó a propósito.

## Reporta tu modelo

Si te funciona una configuración de agente (o no), cuéntanos con el formulario **«Reporte de equipo»** en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di el sistema operativo y qué agente usaste. **Nunca pegues direcciones IP, MAC, números de serie, usuarios de agente ni contraseñas.**
