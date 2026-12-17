# Matrix 0.5

The full matrix runs with the closing rehearsal, which adds one row per cell below and pins this file by its sum in its seal.

## Not run in 0.5

`pi-real` and `pi-real-lectura`: not run in 0.5; they need a physical Raspberry Pi booting the image from a card. The image is
tested with `check.sh` and by booting it offline in an arm64 VM, with and without a router; its own boot chain on a real card is
not tested. The image ships as BETA.

## Notes

openSUSE Tumbleweed: installing podman, the distribution's `passt-selinux` package prints a `semodule` error (its `pasta` module does not load); upstream, and it changes nothing here: the openSUSE cells install, run, reboot and uninstall with it.

## Cells

| Cell | Package | Result | Duration | Evidence |
|---|---|---|---|---|
