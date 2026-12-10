# colordwm

[![Release](https://img.shields.io/github/v/release/sadlywoke/colordwm?style=flat-square&color=3f7cff)](https://github.com/sadlywoke/colordwm/releases)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue?style=flat-square)](LICENSE)
[![Platform](https://img.shields.io/badge/platform-Windows%2011%20x64-0078d4?style=flat-square)](#requirements)
[![Stars](https://img.shields.io/github/stars/sadlywoke/colordwm?style=flat-square&color=gold)](https://github.com/sadlywoke/colordwm/stargazers)
[![Discord](https://img.shields.io/badge/discord-join-5865f2?style=flat-square)](https://discord.gg/4NZQwWtdv6)

**3D LUT color calibration for the whole Windows desktop.** One `.cube` per monitor, applied inside the DWM compositor, in SDR and HDR, on current Windows 11 builds.

A maintained fork of [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut), rebuilt for every DWM revision Microsoft ships.

<!-- The in-app update check parses the next line. Keep the exact format. -->
Current Version: v1.0.11

---

## Why this exists

An ICC profile is only honoured by colour-managed applications. Games, video players, the shell, most browsers and basically everything that renders through DirectX ignore it, so the desktop never actually matches your calibration.

colordwm loads a 3D LUT into the Desktop Window Manager itself. Every frame DWM composites - the desktop, games, video, the taskbar - passes through your LUT before it reaches the display. Nothing needs to support colour management, because the compositor already does the work.

## Features

| Feature | What it gives you |
|---|---|
| **Per-monitor LUTs** | A different `.cube` for each display, matched by position, not by a single global profile. |
| **SDR and HDR separated** | Each monitor has its own SDR LUT and HDR LUT. Switching HDR on or off picks the right one instead of double-applying or dropping the calibration. |
| **Survives fullscreen** | Patches `OverlayTestMode` so MPO and DirectFlip promotion cannot bypass the LUT in games and fullscreen video. |
| **Tetrahedral interpolation** | LUT sampling in a DWM pixel shader, with blue-noise dithering in SDR so 8-bit output does not band. |
| **Real `.cube` parser** | `LUT_3D_SIZE` from 2 to 128, float values, negative and out-of-range data, DisplayCAL and Resolve exports. |
| **Crash-safe hooks** | A frame that fails to resolve is skipped, not forced. Hook bodies stop the moment shutdown begins. |
| **Portable config** | `config.xml` sits next to the exe. No registry state, no installer, no services. |
| **Tray resident** | Runs minimized, applies at logon, and toggles on a hotkey when you need to compare against the uncalibrated image. |

## Requirements

| Requirement | Detail |
|---|---|
| OS | Windows 11 23H2, 24H2, 25H2, 26H2 (x64). Windows 10 and older Windows 11 builds take the legacy path - see below. |
| Display | Any GPU DWM can composite; HDR LUTs need HDR enabled on that monitor |
| Runtime | [Visual C++ Redistributable](https://learn.microsoft.com/cpp/windows/latest-supported-vc-redist) for the hook, .NET Framework 4.8 for the GUI |
| Privileges | Administrator. The GUI is manifested `requireAdministrator` because it injects into `dwm.exe`. |

> [!NOTE]
> **Windows 10.** The legacy signature branch inherited from [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut) is still compiled in and still attempted: below build 22000 the hook falls back to the exact-byte-signature and fixed-offset path that upstream shipped as Windows 10 20H2 / 21H1 support. Nothing rejects it. What it does not have is a maintainer with a Windows 10 machine, so the current status is *untested*, not *removed*. If you run 1904x, press Apply and send the log either way - it either works and the docs get a supported row, or the log says which signature did not match.

## Install

1. Download `colordwm-vX.Y.Z.zip` from [Releases](https://github.com/sadlywoke/colordwm/releases).
2. Extract it anywhere you can write - a folder in `Documents` is fine.
3. Run `DwmLutGUI.exe` and accept the UAC prompt.
4. Pick a `.cube` for each monitor, in the **SDR LUT** or **HDR LUT** column depending on that display's current mode.
5. Press **Apply**. The screen may flicker once while DWM rebuilds its targets.

The app minimizes to the tray. **Disable** removes the hook and restores the untouched desktop without restarting DWM.

If you want it applied automatically, enable **Autostart** in the app. It registers the scheduled task `DwmLutGUI_Autostart` (`schtasks /sc onlogon /rl highest`) that runs `DwmLutGUI.exe -apply -minimize` at logon - the highest-privilege context a plain `Run` key cannot give the injection.

## Using it

**Toggle.** `Pause` by default - press it to compare calibrated and uncalibrated output instantly. Change it in the app if you need the key for something else.

**Per-monitor assignment.** Every row in the monitor list is one display, keyed by its position in the virtual desktop. Moving a monitor in Windows display settings changes that key, so re-check the assignment after rearranging your layout.

**HDR.** Run the monitor in HDR, then assign the HDR LUT for that row. It is stored separately, so your SDR calibration stays intact for the next time you turn HDR off.

## Command line

The GUI takes a few switches, which is also how the autostart task drives it:

| Switch | Effect |
|---|---|
| `-apply` | Apply the saved configuration on launch |
| `-minimize` | Start hidden, in the tray |
| `-disable` | Unhook and restore the desktop, then stay open |
| `-exit` | Quit after doing whatever else was asked |

`DwmLutGUI.exe -disable -exit` is the fastest way to get your uncalibrated desktop back from a script or a shortcut, without touching the UI.

## Files it writes

| Path | What |
|---|---|
| `config.xml` next to `DwmLutGUI.exe` | Monitor assignments, toggle key, autostart state. Delete it to reset to defaults. |
| `%ProgramData%\colordwm` | Staged `dwm_lut.dll` and the per-monitor copies of your `.cube` files. Protected DACL: SYSTEM and Administrators write, Users read. |
| `C:\DWMLOG\dwm.log` | Which DWM functions the hook found and which path it took. Attach it to bug reports. |

Optional debug aids, only if you are asked for them: create `C:\DWMLOG\crashlog.on` to log unhandled exceptions in DWM, or `C:\DWMLOG\dumpdwmcore.on` to drop a copy of `dwmcore.dll` for offset work.

## How it works

The GUI writes your LUTs to `%ProgramData%\colordwm`, injects `dwm_lut.dll` into `dwm.exe`, and calls the exported `DwmLutInitialize`. From there the hook finds `COverlayContext::Present` and the swap chain behind it, resolves which monitor each context belongs to, and binds the matching LUT as a pixel shader stage. When the image is promoted to an MPO plane, `OverlayTestMode` is forced to `5` so the compositor keeps rendering through the shader instead of handing the surface straight to the display.

`DllMain` does no work beyond returning `TRUE`: initialisation and teardown happen on their own thread through `DwmLutInitialize` and `DwmLutShutdown`, so a failed load can never leave `dwm.exe` mid-initialisation.

The offsets, byte signatures and swap-chain discovery for each Windows build are in **[DOCUMENTATION.md](DOCUMENTATION.md)**.

## Compatibility

| Windows | Build | State |
|---|---|---|
| 11 23H2 | 22631 | supported |
| 11 24H2 | 26100 | supported |
| 11 25H2 | 26200 | supported |
| 11 26H2 | 26300 | supported, current test target |
| 11 21H2 - 22H2 | 22000 - 22621 | legacy branch, unverified |
| 10 20H2 - 22H2 | 19042 - 19045 | legacy branch, unverified |

The last two rows are the exact-byte-signature path this fork inherited from upstream, which shipped it as Windows 10 20H2 / 21H1 support. It is compiled in and attempted on those builds; it is simply not tested here. A log from either row is more useful than an issue saying it does not work.

DWM changes between cumulative updates can move an offset even inside a supported release. If a build stops working, the log says where the hook gave up - that is what makes it fixable.

## Known limitations

- **3D `.cube` only.** 1D LUTs and gamma ramps are not part of the pipeline; export a 3D LUT from DisplayCAL, Resolve, or your calibration tool.
- **True exclusive fullscreen bypasses DWM entirely**, so the LUT cannot reach a frame that never enters the compositor. Borderless and windowed fullscreen are fine - that is where the `OverlayTestMode` patch matters.
- **The LUT applies to the whole desktop.** Colour-managed apps that already apply your ICC profile will get both corrections stacked. Assign an identity LUT for those sessions or use the toggle key.
- **Per-monitor keys are positions, not hardware ids.** Rearranging displays in Windows settings requires re-checking assignments.

## Troubleshooting

| Symptom | What to do |
|---|---|
| **"Failed to load or initialize the LUT hook DLL"** | The DWM build is newer than the offsets. Open an issue with `winver` output and `C:\DWMLOG\dwm.log`. |
| **LUT has no effect in games or fullscreen video** | The frame is being promoted to an MPO plane. Check that the log reports `OverlayTestMode` patched; if it does, send the log - the promotion path changed. |
| **Wrong LUT on the wrong monitor** | Monitor positions changed. Reassign in the app and press **Apply**. |
| **Colors look doubled or oversaturated** | The monitor is in HDR while an SDR LUT is loaded (or the reverse). Assign both columns for that display. |
| **App will not start** | Install the Visual C++ Redistributable and .NET Framework 4.8. |
| **Desktop stays tinted after closing the app** | Press **Disable** first, then close. If the GUI is gone, run `DwmLutGUI.exe -disable -exit`, or sign out and back in - DWM drops the hook with the session. |

## Privacy

colordwm asks once, on first run, whether it may send anonymous usage stats. With consent it sends two events: one at startup, one per day while running. Each event carries a random installation id generated locally, the app version, and the Windows build number. No username, no hardware id, no monitor layout, no LUT paths, no IP addresses stored server-side.

Turn it off at any time from the tray menu, or permanently with the environment variable `COLORDWM_NO_ANALYTICS=1`, which overrides the stored choice. The consent flag lives in `%ProgramData%\colordwm`.

## Build from source

**Prerequisites:** Visual Studio 2022 with *Desktop development with C++* and *.NET desktop development*, plus [vcpkg](https://vcpkg.io).

```powershell
git clone https://github.com/sadlywoke/colordwm
cd colordwm
vcpkg integrate install
```

Open `lutdwm.sln`, select **x64 / Release**, build. The hook depends on `minhook` through vcpkg (see `lutdwm/vcpkg.json`); the GUI targets .NET Framework 4.8. Nothing else is fetched at build time.

Output lands in `lutdwm\x64\Release\` and `DwmLutGUI\DwmLutGUI\bin\Release\`. Copy the DLL next to the GUI to test a local build.

## Project layout

```
lutdwm/            C++ hook DLL injected into dwm.exe
  dllmain.cpp      entry points, DWM hooking, shader, LUT binding
  noise.h          blue-noise texture for SDR dithering
DwmLutGUI/         WPF control app (.NET Framework 4.8)
  Injector.cs      process discovery, injection, unload
  MainViewModel.cs monitor list, config.xml, toggle key
server/            small Go service for the anonymous install counter
```

## Credits

- **Original project:** [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut)
- **Maintenance and Windows 11 support:** [sadlywoke](https://github.com/sadlywoke)
- **MinHook:** Tsuda Kageyu, via vcpkg

Licensed under the GNU General Public License v3.0 - see [LICENSE](LICENSE) and [LICENSE-THIRD-PARTY](LICENSE-THIRD-PARTY).
