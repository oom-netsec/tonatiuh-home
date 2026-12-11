# Printers

*Español: [../es/devices/printers.md](../es/devices/printers.md)*

Tonatiuh shows your printers' state on their device page. It never reads print jobs or their content.

## IPP

Almost any network printer speaks **IPP** (the Internet Printing Protocol, RFC 8011) (per PWG docs for IPP/2.0: nearly all printers sold today support it). Tonatiuh reads it with the **ipp** connector, every 5 minutes at most.

**Verified:** on hardware, a network printer, with Tonatiuh 0.2.

IPP's status questions need no user, so there is no read-only user to create.

1. Make sure IPP is on (it usually is). In the printer's web page it may be listed as IPP, IPP Everywhere or AirPrint (menu path not yet confirmed against a specific firmware).
2. In «Add device», search for the IPP printer and fill in its address (for example `192.0.2.30`, or its full IPP address if you know it). Press «Test connection», then save.

| What you see | What you don't |
|---|---|
| State, and ink or toner levels | Print jobs and their content: not read |
| | Whatever the printer does not publish over IPP |

## Bambu

Bambu Lab 3D printers (X1, P1 and A1 series) linked to a Bambu account. Tonatiuh reads them with the **bambu** connector.

**Verified:** not yet.

**It goes through Bambu's cloud, not LAN mode.** The bambu connector reads the printer through **Bambu's cloud MQTT service**, not straight from the printer on your network, so it reaches the internet. It talks only to Bambu's servers (`<something>.mqtt.bambulab.com:8883`): the token is never sent anywhere else and never shown in errors or logs.

1. You need three things: your Bambu cloud account's UID (digits only), the printer's serial number and an access token.
2. Tonatiuh does not get the token for you. One known source is a Home Assistant Bambu Lab integration you are already logged in to.
3. In «Add device», fill them in. The required **server** field is the Bambu cloud MQTT server of your account, written as host and port with no `mqtts://`: `<something>.mqtt.bambulab.com:8883`. Tonatiuh refuses any other address. Which name fits your account's region (for example `us` for most accounts, `cn` for accounts in China) is not yet confirmed; the same integration that gave you the token usually shows it. Then press «Test connection».
4. If the cloud later rejects the token, the panel says to link the printer again: repeat these steps with a new token.

**There is no read-only access.** Bambu's token does not separate reading from writing: whoever holds it can control the printer. Tonatiuh keeps it encrypted and only reads. The one thing it can change is the printer's **light**, and only if you set that up apart, in its files; each change asks for the PIN and goes to the audit log.

| What you see | What you don't |
|---|---|
| Print progress, temperatures and the preview of the job | It goes through the Bambu cloud's MQTT, not LAN mode: it reaches the internet |
| | Bambu's token does not separate reading from writing: Tonatiuh only reads with it, and the light is its one write, through the executor |
| | The version (it would need a command sent) |

## Report your model

If your printer works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version and what Tonatiuh showed. **Never paste IP addresses, MACs, serial numbers, user IDs, tokens or passwords.**
