# Your first device

*Español: [../es/tutorials/first-device.md](../es/tutorials/first-device.md)*

Before adding anything, look at **Devices → On your network**: Tonatiuh already lists what it found on its own (address, MAC, maker). That is discovery, and it needs no setup ([what discovery sees](../devices/other.md#anything-else)). «Add device» goes further: it connects to one device with a read-only access and reads its data.

This walk-through uses a network printer, because it needs no user at all. The flow is the same for everything else.

1. Open **Settings → Sources** and press **«Add device»**.
2. In **Search for the brand or model**, type the brand or model (for example `IPP` or your printer's brand). If nothing matches, see "My device isn't listed" below.
3. Pick the entry. Before setting anything up, it shows:
   - **What you'll see** and **What you won't**;
   - **Steps on your device**, and a link to the full guide;
   - the **verification level**: whether it was tested on real hardware, on the vendor's software, against recorded responses, reported by the community, or **Not verified yet**.

   ![«Add device» with a network printer picked: what you will see, the steps and the verification level](../img/tutorials/en/first-device-printer.png)

4. Do the steps on your device. For a printer: make sure IPP is on ([printer guide](../devices/printers.md#ipp)).
5. Press **Set up the connection** and fill in the device's address, for example `192.0.2.30`. Passwords, if the device needs one, are stored encrypted and never shown again.
6. Press **«Test connection»**. Tonatiuh reads the device once, without changing anything, and says what it read or why it couldn't.

   ![The result of «Test connection» for a printer that read fine](../img/tutorials/en/first-device-test.png)

7. Save. Tonatiuh starts reading it in a moment. The printer's state and its ink or toner levels show on its device page.

**If «Test connection» fails**, the message says what went wrong: the address, the user, or something the device must turn on. Check the device guide's steps and test again; nothing is saved until you save.

**My device isn't listed.** It still shows up on your network through discovery. Tell us about it with the «Device report» form ([how](../devices/other.md#report-your-model)).

Next: [your router or modem](your-router.md).
