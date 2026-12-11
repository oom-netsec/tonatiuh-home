# Una PC con el agente

*English: [../../tutorials/pc-agent.md](../../tutorials/pc-agent.md)*

Una PC o un servidor le cuenta a Tonatiuh cómo está por medio de un **agente**: un programa chico en esa computadora que publica su CPU, memoria, discos y tiempo encendido cada minuto. Tonatiuh nunca se conecta a la PC; el agente solo publica. Tonatiuh todavía no trae un agente: tú configuras uno que publique lo que dice el protocolo de agentes. Detalles: [la guía de PC](../devices/pcs.md#agent) y [Agentes](../agentes.md).

El broker ya lo deja listo el instalador: no hay nada que configurar para él.

1. Asegúrate de que la PC esté en tu inventario (apruébala en **Equipos → Por aprobar** si no lo está).
2. En «Agregar aparato», busca `agent`, elige **PCs y servidores con un agente** y enciende el conector «agent». No necesita campos.
3. En la ficha de la PC, presiona **Dar de alta el agente** para crear su credencial. Pide el PIN. Tonatiuh muestra el usuario, la contraseña y el tema del agente, con una configuración de ejemplo. La contraseña se ve **una sola vez**: cópiala ya. El usuario y el tema se pueden volver a ver en la ficha.

   ![Las credenciales del agente; la contraseña se ve una sola vez](../../img/tutorials/es/pc-agent-credentials.png)

4. En la PC, configura un agente con esa credencial y el broker de Tonatiuh (MQTT con TLS, puerto 8883), como explica [Agentes](../agentes.md) (trae un agente mínimo de ejemplo para Linux), y arráncalo.
5. Abre la ficha de la PC en Tonatiuh. En un minuto o dos muestra CPU, memoria, discos y tiempo encendido, y cuándo llegó el último mensaje.

   ![La ficha de una PC con los datos de su agente](../../img/tutorials/es/pc-agent-device.png)

**¿No llega nada?** La ficha de la PC dice si el broker ya tiene el agente y cuántos mensajes se descartaron (muy grandes, ilegibles o antes de tiempo). Revisa el servidor, el puerto 8883, el certificado de la CA, el usuario y la contraseña del agente.

Si pierdes la contraseña, **Rotar** da una nueva; **Revocar** quita el agente. Los dos piden el PIN.
