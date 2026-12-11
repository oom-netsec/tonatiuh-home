# Security policy

[Español](SECURITY.es.md)

## Supported versions

| Version | Supported |
|---|:-:|
| 0.4.x | ✅ |
| < 0.4 | ❌ |

Fixes go into the latest 0.4.x release; 0.3.x gets no more fixes. Update with `sudo tonatiuh update <package>` or by flashing the new SD image; from 0.3, see [Updating from 0.3](docs/installation.md#updating-from-03).

## Reporting a vulnerability

**Please don't open a public issue, discussion or pull request for a vulnerability.**

Report it privately from this repository's **Security** tab with **Report a vulnerability** (GitHub private vulnerability reporting). Only the maintainers can see the report, and the fix and the advisory are worked out there with you.

Please include:

- the Tonatiuh version (`sudo tonatiuh status` shows it) and how it was installed (package or SD image);
- the system: Linux distribution and architecture, or the Raspberry Pi model;
- what an attacker needs (on your home network, on the internet, signed in, with the PIN…) and what they can do;
- the steps to reproduce it, and a proof of concept if you have one;
- whether you plan to publish it, and when.

Please leave out your own network's data: use the documentation addresses (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) and MACs (`00:00:5E:00:53:xx`) in examples.

## What to expect

- An acknowledgement within **7 days**.
- A first assessment (whether we can reproduce it and how severe it is) within **14 days**.
- A fix in a 0.4.x release as soon as it is ready, and a GitHub Security Advisory when it ships, crediting you if you want.

Tonatiuh is maintained by volunteers, so please allow up to **90 days** before disclosing publicly; we'll agree on a date together.

## Scope

In scope: the code in this repository, the release package, the SD image, and the default configuration they install (the web gate, the API, the containers, the installer and the `tonatiuh` command).

Out of scope: vulnerabilities in third-party software that are not caused by how Tonatiuh uses it (report those upstream), and attacks that need root on the machine running Tonatiuh.

## Verifying a release

Every release is signed. The manual explains how to check the signature: [docs/installation.md](docs/installation.md).
