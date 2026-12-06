# dwm_lut_fixed

[![Stars](https://img.shields.io/github/stars/sadlywoke/dwm_lut_fixed?style=for-the-badge&color=gold)](https://github.com/sadlywoke/dwm_lut_fixed/stargazers)
[![Release](https://img.shields.io/github/v/release/sadlywoke/dwm_lut_fixed?style=for-the-badge&color=blue)](https://github.com/sadlywoke/dwm_lut_fixed/releases)
[![License](https://img.shields.io/github/license/sadlywoke/dwm_lut_fixed?style=for-the-badge&color=green)](https://github.com/sadlywoke/dwm_lut_fixed/blob/master/LICENSE)

Apply 3D LUT color calibration to your whole Windows desktop — per monitor, on every modern Windows 11 build.

A maintained fork of [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut), kept working after Microsoft kept changing DWM.

## Why this fork

- **Works on 25H2, 24H2 and 23H2** — offsets and hook logic updated per build.
- **Multi-monitor and multi-GPU** — every display gets its own LUT, reliably.
- **HDR/SDR aware** — handles switching and primary context matching correctly.
- **Survives fullscreen** — patches `OverlayTestMode` (MPO/DirectFlip) so LUTs don't drop out in games and video.
- **Real `.cube` parser** — handles DisplayCAL output, negative values and float data.

## Quick start

1. Grab the latest build from [Releases](https://github.com/sadlywoke/dwm_lut_fixed/releases).
2. Install the [Visual C++ runtime](https://www.techpowerup.com/download/visual-c-redistributable-runtime-package-all-in-one/) if the app won't start.
3. Run `DwmLutGUI.exe`, assign a `.cube` file to each monitor, enable autostart if you want it applied at logon.

## Build from source

```powershell
git clone https://github.com/sadlywoke/dwm_lut_fixed
cd dwm_lut_fixed
.\vcpkg\vcpkg.exe integrate install
```

Then open `lutdwm.sln` in **Visual Studio 2022** (Desktop development with C++) and build **x64 / Release**.

## Links

- **Releases**: [sadlywoke/dwm_lut_fixed/releases](https://github.com/sadlywoke/dwm_lut_fixed/releases)
- **Internals**: [DOCUMENTATION.md](DOCUMENTATION.md)
- **Community**: [Discord]([https://discord.gg/Y9Zcf8jGAN](https://discord.gg/4NZQwWtdv6))

## Credits

- **Original project**: [ledoge](https://github.com/ledoge/dwm_lut)
- **Maintenance**: [sadlywoke](https://github.com/sadlywoke)
