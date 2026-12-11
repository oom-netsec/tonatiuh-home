# Cameras

*Español: [../es/devices/cameras.md](../es/devices/cameras.md)*

Tonatiuh shows your cameras' live video under **Cameras**. It only watches:

- It never moves a camera, changes its settings, creates or changes users on it, restarts it or updates it.
- It only talks to the camera's private address on your home network, on its video ports.
- The camera's password is typed once, on the camera's page in Tonatiuh. It is stored encrypted, sent nowhere else and never shown again.
- Before adding an ONVIF camera (Hikvision included) or a plain RTSP camera you can test it: Tonatiuh reads it once with a password typed only for the test, which is not saved. Tapo cameras and Dahua DVRs cannot be tested before adding in the app yet; that is coming in the app.
- Video stays off until you tap a camera or **Turn them all on**, to spare the network and the server.

Today Tonatiuh picks each camera's lowest-resolution stream (for example Tapo's `stream2` or Dahua's subtype 1). Which stream is best by default has not been checked on a camera in a real home yet.

**Verified:** none of the camera entries is verified yet. «Add device» shows them as «Not verified yet».

## Tapo

TP-Link Tapo cameras (models Tapo C100 to C599, with or without letters after the number). Tonatiuh reads them with the **tapo** connector, over RTSP.

**Create the camera account.** Tapo cameras have a separate account just for their video; it is not your TP-Link ID.

1. In the Tapo app, tap the camera to open its **Live View**, then tap the icon at the top right to open **Device Settings** (per TP-Link docs for the Tapo app and Tapo cameras, FAQ last updated February 2020).
2. Tap **Advanced Settings**, then **Camera Account**, accept the notice and create a username and a password (`<a long random password>`), each 6 to 32 characters (per TP-Link docs for the Tapo app and Tapo cameras, FAQ last updated February 2020).
3. In Tonatiuh, add the camera with that account.

This account can watch the video. Tapo offers no lower level (not yet confirmed), and Tonatiuh only uses it to watch.

| What you see | What you don't |
|---|---|
| The live video, over RTSP | The version (it would need a session opened) |
| Whether it answers | |

## Dahua

Dahua DVRs and NVRs (models such as DH-…, XVR…, NVR…, HCVR…). Tonatiuh reads them with the **dahua** connector, over RTSP, channels 1 to 32.

**Create a live-view user.**

1. In the DVR's web page (or on its screen), open the user accounts (menu path not yet confirmed against a specific firmware).
2. Create a user, for example `tonatiuh-ro`, with a long random password.
3. Give it only **live view** for the channels you want to see. Leave playback, settings, PTZ and everything else unticked (menu path not yet confirmed against a specific firmware).
4. In Tonatiuh, add the DVR with that user.

| What you see | What you don't |
|---|---|
| The live video of channels 1 to 32, over RTSP | The version (nobody has seen what it answers) |

## Hikvision

Hikvision cameras and NVRs (models DS-…). Tonatiuh reads them with the **onvif** connector, so the [ONVIF](#onvif) section applies too.

**Turn on ONVIF and create an ONVIF user.**

1. In the camera's web page, go to **Configuration → Network → Advanced Settings → Integration Protocol** (menu path not yet confirmed against a specific firmware). Recent web interfaces put it under **Maintenance → System Service → ONVIF** instead (menu path not yet confirmed against a specific firmware). Older firmware may have no separate ONVIF users, with ONVIF using the camera's own user and password (not yet confirmed).
2. Turn on **ONVIF** (Open Network Video Interface).
3. Add an ONVIF user, for example `tonatiuh-ro`, with the **Media user** level. It can watch the live video and read the camera's settings, but not change them (not yet confirmed).
4. In Tonatiuh, add the camera with that user.

| What you see | What you don't |
|---|---|
| The live video, through ONVIF | Motion events (asking for them creates a subscription on the camera) |

## ONVIF

Any camera with **ONVIF Profile S**. Tonatiuh reads it with the **onvif** connector. Discovery finds ONVIF cameras on your network by itself (WS-Discovery, at most one question a minute) and only proposes them: nothing is added until you add it.

**Create an ONVIF user** with the lowest level that still shows video (often called *user*, *viewer* or *media user*) (not yet confirmed), then add the camera in Tonatiuh with that user.

Tonatiuh asks an ONVIF camera only for: its date and time, its maker, model and version, where its media service is, its profiles, and the video address of one profile. It never touches PTZ, image settings, recordings, events or users.

| What you see | What you don't |
|---|---|
| The camera, found by WS-Discovery | Motion events (asking for them creates a subscription on the camera) |
| Its model, version and live video | Moving the camera, audio and settings: not touched |

Not checked on a real camera yet: whether each camera wants the WS-Security digest, HTTP digest or both.

## RTSP

Any camera that gives an RTSP video address. Tonatiuh reads it with the **rtsp** connector. When testing, it only asks the camera what it offers (RTSP `OPTIONS` and `DESCRIBE`); it never records to it.

1. Find the camera's RTSP address in its manual. It looks like `rtsp://192.0.2.20:554/<path from the manual>`.
2. If the camera lets you, create a user that can only watch, and use it.
3. Add the camera in Tonatiuh with that address.

| What you see | What you don't |
|---|---|
| The live video | Model and version (RTSP does not say) |

## Report your model

If your camera works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version and what Tonatiuh showed. **Never paste IP addresses, MACs, serial numbers, passwords or stream addresses.**
