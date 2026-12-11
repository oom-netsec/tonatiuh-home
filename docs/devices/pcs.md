# PCs and servers

*Español: [../es/devices/pcs.md](../es/devices/pcs.md)*

## Agent

A PC or server at home tells Tonatiuh how it is doing through an **agent**: a small program on that machine that publishes its state every minute. Tonatiuh reads it with the **agent** connector. **Tonatiuh ships no agent yet:** the PC needs one that publishes what the agent protocol ([contract/agents.yaml](../../contract/agents.yaml)) says. The full protocol, the message and a minimal example agent are in [Agents](../agents.md).

**Verified:** not yet.

**Tonatiuh never connects to the PC.** The agent only publishes, to its own topic, on Tonatiuh's MQTT broker (port 8883, with TLS). It receives no commands, runs nothing coming from Tonatiuh and opens no ports. The broker lets each agent's user write only to its own topic. That is the read-only setup: there is nothing to lock down on the PC.

**Nothing to set up for the broker.** The agents connector reads the broker the installer sets up (`mosquitto:1883`) by default. You only change it if you run your own broker.

1. Turn on the «agent» connector. It needs no fields.
2. On the PC's page, create its agent credential (**Add the agent**). It asks for the PIN. Tonatiuh shows the agent's username, password and topic, with an example configuration. The password is shown **only once**: copy it now, Tonatiuh keeps only a fingerprint of it. The username and topic can be seen again on the PC's page.
3. On the PC, set up an agent with that credential and Tonatiuh's broker (MQTT over TLS, port 8883, with the broker's CA certificate), as [Agents](../agents.md) explains, and start it.
4. Within a minute or two the PC's page shows its data.

**Rotate** gives a new password and the old one stops working; **Revoke** removes the agent. Both ask for the PIN. Tonatiuh accepts up to 24 agents.

| What you see | What you don't |
|---|---|
| CPU, memory, disks, uptime, the services you chose and pending patches, if the agent publishes them | Tonatiuh ships no agent yet: the PC needs one that publishes what agents.yaml says |
| | Nothing beyond agents.yaml: it runs no commands |
| | What the agent does not publish; if it stops publishing, since when |
| | Why a watched service is not running: only that it is not |

With no news for 10 minutes, the PC shows as off, or down if it was not turned off on purpose.

## Report your model

If an agent setup works for you (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the operating system and which agent you used. **Never paste IP addresses, MACs, serial numbers, agent usernames or passwords.**
