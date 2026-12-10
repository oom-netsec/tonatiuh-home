# Printers

*Español: [../es/devices/printers.md](../es/devices/printers.md)*

Tonatiuh shows your printers' state on their device page. It never reads print jobs or their content.

## IPP

Almost any network printer speaks **IPP** (the Internet Printing Protocol, RFC 8011). Tonatiuh reads it with the **ipp** connector, every 5 minutes at most.

**Verified:** on hardware, a network printer, with Tonatiuh 0.2.

IPP's status questions need no user, so there is no read-only user to create.

1. Make sure IPP is on (it usually is). In the printer's web page it may be listed as IPP, IPP Everywhere or AirPrint.
2. In «Add device», search for the IPP printer and fill in its address (for example `192.0.2.30`, or its full IPP address if you know it). Press «Test», then save.

| What you see | What you don't |
|---|---|
| State, ink or toner and paper | Print jobs and their content: not read |
| | Whatever the printer does not publish over IPP |

## Bambu

Bambu Lab 3D printers (X1, P1 and A1 series). Tonatiuh reads them with the **bambu** connector.

**Verified:** not yet.

The catalog's steps are:

1. On the printer, turn on **LAN mode** and copy the **access code**.
2. In «Add device», fill in its address and the read-only user, then press «Test».

**What the 0.4 connector actually connects to.** The bambu connector in 0.4 reads the printer through **Bambu's cloud MQTT service**, not straight from the printer on your network. It needs the server (`<something>.mqtt.bambulab.com:8883`), your Bambu user ID, the printer's serial and a token. So this connector reaches the internet, and only Bambu's servers: the token is never sent anywhere else and never shown in errors or logs.

**There is no read-only access.** Bambu offers no read-only role: whoever holds the access code or the token can control the printer. Tonatiuh keeps it encrypted and only reads. The one thing it can change is the printer's **light**, and only if you set that up apart, in its files; each change asks for the PIN and goes to the audit log.

| What you see | What you don't |
|---|---|
| Print progress, temperatures and the camera cover | The version (it would need a command sent) |

## Report your model

If your printer works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version and what Tonatiuh showed. **Never paste IP addresses, MACs, serial numbers, access codes, tokens or passwords.**
