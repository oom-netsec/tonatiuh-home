# Una PC con el agente

*English: [../../tutorials/pc-agent.md](../../tutorials/pc-agent.md)*

Una PC o un servidor le cuenta a Tonatiuh cómo está por medio de un **agente**: un programa chico en esa computadora que publica su CPU, memoria, discos y tiempo encendido cada minuto. Tonatiuh nunca se conecta a la PC; el agente solo publica. Detalles: [la guía de PC](../devices/pcs.md#agent) y [Agentes](../agentes.md).

El broker ya lo deja listo el instalador: no hay nada que configurar para él.

1. Asegúrate de que la PC esté en tu inventario (apruébala en **Equipos → Por aprobar** si no lo está).
2. En «Agregar aparato», busca `agent`, elige la entrada de PC y servidores con el agente de Tonatiuh y crea un agente para esa PC (o, en la ficha de la PC, presiona **Dar de alta el agente**). Pide el PIN.
3. Tonatiuh muestra el usuario, la contraseña y el tema del agente **una sola vez**, con una configuración de ejemplo. Cópialos ya.

   <!-- screenshot: las credenciales del agente mostradas una vez, con la configuración de ejemplo, demo data only -->

4. En la PC, configura un agente con esos datos, como explica [Agentes](../agentes.md) (trae un agente mínimo para Linux), y arráncalo.
5. Abre la ficha de la PC en Tonatiuh. En un minuto o dos muestra CPU, memoria, discos y tiempo encendido, y cuándo llegó el último mensaje.

   <!-- screenshot: la ficha de una PC con los datos de su agente, demo data only -->

**¿No llega nada?** La ficha de la PC dice si el broker ya tiene el agente y cuántos mensajes se descartaron (muy grandes, ilegibles o antes de tiempo). Revisa el servidor, el puerto 8883, el certificado de la CA, el usuario y la contraseña del agente.

Si pierdes la contraseña, **Rotar** da una nueva; **Revocar** quita el agente. Los dos piden el PIN.
