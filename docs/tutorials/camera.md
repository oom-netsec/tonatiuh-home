# A camera

*Español: [../es/tutorials/camera.md](../es/tutorials/camera.md)*

Tonatiuh shows your cameras' live video under **Cameras**. It only watches: it never moves a camera, changes its settings or creates users on it ([what it never does](../devices/cameras.md)).

## 1. Find your camera's guide

| Your camera | Guide |
|---|---|
| TP-Link Tapo | [Tapo](../devices/cameras.md#tapo) |
| Dahua DVR or NVR | [Dahua](../devices/cameras.md#dahua) |
| Hikvision | [Hikvision](../devices/cameras.md#hikvision) |
| Any ONVIF camera | [ONVIF](../devices/cameras.md#onvif) |
| Anything with an RTSP address | [RTSP](../devices/cameras.md#rtsp) |

ONVIF cameras are often found on their own: discovery proposes them, and you still decide whether to add them.

## 2. Create a viewing user on the camera

Follow your guide. The idea is always the same: a user that can watch live video and nothing else (a Tapo camera account, a Dahua live-view user, a Hikvision ONVIF "Media user").

## 3. Add it in Tonatiuh

1. In «Add device», search for your camera's brand or `ONVIF` and pick it.
2. Fill in the camera's address (for example `192.0.2.20`), or its RTSP address for a plain RTSP camera.
3. Press **«Test»** with the camera's user and password. Tonatiuh reads the camera once; this password is only for the test and is not saved. Only ONVIF cameras (Hikvision included) and plain RTSP cameras can be tested before adding; Tapo cameras and Dahua DVRs cannot.
4. Save, then open the camera's page and type its password there, once. It is stored encrypted and never shown again.

![The Cameras screen with the demo cameras](../img/tutorials/en/camera-cameras.png)

The camera now shows under **Cameras**, with its place in the house and whether it's online. Video stays off until you tap it or press **Turn them all on**.

None of the camera entries is verified on a real camera yet; if yours works, a «Device report» helps ([how](../devices/cameras.md#report-your-model)).

Next: [a PC with the agent](pc-agent.md).
