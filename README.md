# colordwm

[![Stars](https://img.shields.io/github/stars/sadlywoke/colordwm?style=for-the-badge&color=gold)](https://github.com/sadlywoke/colordwm/stargazers)
[![Release](https://img.shields.io/github/v/release/sadlywoke/colordwm?style=for-the-badge&color=blue)](https://github.com/sadlywoke/colordwm/releases)
[![License](https://img.shields.io/github/license/sadlywoke/colordwm?style=for-the-badge&color=green)](https://github.com/sadlywoke/colordwm/blob/master/LICENSE)

Apply 3D LUT color calibration to your whole Windows desktop - per monitor, on every modern Windows 11 build.

Current Version: v1.0.10

A maintained fork of [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut), kept alive through every DWM change Microsoft ships.

## Why this fork

- **Works on 26H2, 25H2, 24H2 and 23H2** - signatures and hooks are rebuilt per DWM revision, not per marketing name.
- **Multi-monitor and multi-GPU** - every display gets its own LUT, reliably.
- **HDR/SDR aware** - handles switching and primary context matching correctly.
- **Survives fullscreen** - patches `OverlayTestMode` (MPO/DirectFlip) so LUTs don't drop out in games and video.
- **Real `.cube` parser** - handles DisplayCAL and Resolve output, negative values, float data.
- **Crash-safe hooks** - a bad frame is skipped instead of taking down the compositor.

## Quick start

1. Grab the latest build from [Releases](https://github.com/sadlywoke/colordwm/releases).
2. Install the [Visual C++ runtime](https://www.techpowerup.com/download/visual-c-redistributable-runtime-package-all-in-one/) if the app won't start.
3. Run `DwmLutGUI.exe`, assign a `.cube` to each monitor, hit **Apply**. Enable autostart to apply it at logon.

If the app reports *"Failed to load or initialize DLL"*, your Windows build changed DWM again - open an issue with your build number.

## Privacy

colordwm asks once, on first run, whether it may send anonymous usage stats. If
you keep it on, it sends one event when it starts and one per day while it runs:
a random installation id (generated locally), the app version and the Windows
build number. Nothing else - no username, no hardware id, no monitor setup, no
LUT paths, and the server stores no IP addresses. It exists purely to count
installs and active users.

Change your mind any time: **tray menu → Send anonymous usage stats**, or set the
environment variable `COLORDWM_NO_ANALYTICS=1`.

## Found a bug?

Open an issue: **[github.com/sadlywoke/colordwm/issues](https://github.com/sadlywoke/colordwm/issues)**

Please include:

- Windows build number (`winver`, e.g. `10.0.26300.9974`)
- GPU and driver version
- What you were doing when it broke (HDR toggle, fullscreen game, resolution change, monitor unplug...)
- `C:\DWMLOG\dwm.log` if it exists - it records which DWM functions were hooked

Reports without a build number can't be fixed, since every offset is build-specific.

## Build from source

Requires **Visual Studio 2022** (Desktop development with C++) and [vcpkg](https://github.com/microsoft/vcpkg) for `minhook`.

```powershell
git clone https://github.com/sadlywoke/colordwm
cd colordwm
```

Open `lutdwm.sln`, build **x64 / Release**. The GUI project targets .NET Framework 4.8.

## Links

- **Releases**: [sadlywoke/colordwm/releases](https://github.com/sadlywoke/colordwm/releases)
- **Internals**: [DOCUMENTATION.md](DOCUMENTATION.md)
- **Community**: [Discord](https://discord.gg/4NZQwWtdv6)

## Credits

- **Original project**: [ledoge](https://github.com/ledoge/dwm_lut)
- **Maintenance**: [sadlywoke](https://github.com/sadlywoke)
