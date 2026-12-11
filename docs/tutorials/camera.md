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

Cameras are added one by one, as devices.

1. In **Devices**, press «Add device», search for your camera's brand (or `ONVIF`, `RTSP`) and open its entry. The finder has no address field for cameras: its entry says they are added as devices and offers **«Add the camera»**.
2. **«Add the camera»** opens **«Add device»** with the type already set to Camera, the video kind chosen (ONVIF, RTSP, Tapo or Dahua) and the brand in Model. Go through its steps:
   - **«What showed up»**: the camera's MAC, if you know it (optional).
   - **«What it is»**: a name and the video kind. You can try the camera there with **«Test before adding»**: type **«Camera IP»** (for example `192.0.2.20`), **«User»** and **«Password»** with the viewing user from step 2 and press **«Test»**; it reads the camera once, for every video kind (ONVIF, RTSP, Tapo and Dahua). That user and password are only for the test and are not saved.
   - **«Where it is»**, **«How it's monitored»** and **«Review»**, then save.
3. Open the new camera's page. Next to **«Video»** it says «password missing»: press **«Set it»** and type the viewing user from step 2 in **«User»** and **«Password»**. Without this step the camera has no video.

![The Cameras screen with the demo cameras](../img/tutorials/en/camera-cameras.png)

The camera now shows under **Cameras**, with its place in the house and whether it's online. Video stays off until you tap it or press **Turn them all on**.

None of the camera entries is verified on a real camera yet; if yours works, a «Device report» helps ([how](../devices/cameras.md#report-your-model)).

Next: [a PC with the agent](pc-agent.md).
