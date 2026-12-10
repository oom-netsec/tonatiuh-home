# A PC with the agent

*Español: [../es/tutorials/pc-agent.md](../es/tutorials/pc-agent.md)*

A PC or server tells Tonatiuh how it's doing through an **agent**: a small program on that computer that publishes its CPU, memory, disks and uptime every minute. Tonatiuh never connects to the PC; the agent only publishes. Details: [the PC guide](../devices/pcs.md#agent) and [Agents](../agents.md).

The broker is already set up by the installer: there is nothing to configure for it.

1. Make sure the PC is in your inventory (approve it under **Devices → Pending** if it isn't).
2. In «Add device», search for `agent`, pick **PCs and servers with the Tonatiuh agent** and create an agent for that PC (or, on the PC's page, press **Add the agent**). It asks for the PIN.
3. Tonatiuh shows the agent's username, password and topic **only once**, with an example configuration. Copy them now.

   <!-- screenshot: the agent's credentials shown once, with the example configuration, demo data only -->

4. On the PC, set up an agent with those details, as [Agents](../agents.md) explains (it includes a minimal agent for Linux), and start it.
5. Open the PC's page in Tonatiuh. Within a minute or two it shows CPU, memory, disks and uptime, and when the last message arrived.

   <!-- screenshot: a PC's page with its agent data, demo data only -->

**Nothing arrives?** The PC's page says whether the broker already has the agent and how many messages were discarded (too big, unreadable or too early). Check the agent's server, port 8883, CA certificate, username and password.

If you lose the password, **Rotate** gives a new one; **Revoke** removes the agent. Both ask for the PIN.
