# A PC with the agent

*Español: [../es/tutorials/pc-agent.md](../es/tutorials/pc-agent.md)*

A PC or server tells Tonatiuh how it's doing through an **agent**: a small program on that computer that publishes its CPU, memory, disks and uptime every minute. Tonatiuh never connects to the PC; the agent only publishes. Tonatiuh ships no agent yet: you set up one that publishes what the agent protocol says. Details: [the PC guide](../devices/pcs.md#agent) and [Agents](../agents.md).

The broker is already set up by the installer: there is nothing to configure for it.

1. Make sure the PC is in your inventory (approve it under **Devices → Pending** if it isn't).
2. In «Add device», search for `agent`, pick **PCs and servers with an agent** and turn on the «agent» connector. It needs no fields.
3. On the PC's page, press **Add the agent** to create its credential. It asks for the PIN. Tonatiuh shows the agent's username, password and topic, with an example configuration. The password is shown **only once**: copy it now. The username and topic can be seen again on the PC's page.

   ![The agent's credentials; the password is shown only once](../img/tutorials/en/pc-agent-credentials.png)

4. On the PC, set up an agent with that credential and Tonatiuh's broker (MQTT over TLS, port 8883), as [Agents](../agents.md) explains (it includes a minimal example agent for Linux), and start it.
5. Open the PC's page in Tonatiuh. Within a minute or two it shows CPU, memory, disks and uptime, and when the last message arrived.

   ![A PC's page with its agent's data](../img/tutorials/en/pc-agent-device.png)

**Nothing arrives?** The PC's page says whether the broker already has the agent and how many messages were discarded (too big, unreadable or too early). Check the agent's server, port 8883, CA certificate, username and password.

If you lose the password, **Rotate** gives a new one; **Revoke** removes the agent. Both ask for the PIN.
