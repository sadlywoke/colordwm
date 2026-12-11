# colordwm

[![Release](https://img.shields.io/github/v/release/sadlywoke/colordwm?style=flat-square&color=3f7cff)](https://github.com/sadlywoke/colordwm/releases)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue?style=flat-square)](LICENSE)
[![Platform](https://img.shields.io/badge/platform-Windows%2011%20x64-0078d4?style=flat-square)](#requirements)
[![Stars](https://img.shields.io/github/stars/sadlywoke/colordwm?style=flat-square&color=gold)](https://github.com/sadlywoke/colordwm/stargazers)
[![Discord](https://img.shields.io/badge/discord-join-5865f2?style=flat-square)](https://discord.gg/4NZQwWtdv6)

**Colour calibration for your whole Windows desktop.** One `.cube` file per monitor.
Works in SDR and HDR. Runs on current Windows 11 builds.

This is a maintained fork of [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut). It is
updated every time Microsoft changes DWM.

<!-- The in-app update check parses the next line. Keep the exact format. -->
Current Version: v1.0.11

---

## What it does

A 3D LUT is a table that changes colours. Your calibration software writes it, and it
corrects your monitor's colour errors.

The problem: Windows only uses colour profiles in programs that ask for them. Games,
video players, most browsers and the desktop itself ignore them. So your calibrated
monitor still shows wrong colours.

colordwm loads your LUT into DWM, the part of Windows that draws the screen. Every image
DWM builds passes through your LUT before it goes to the monitor. That includes games,
video, the desktop and the taskbar. Programs do not need to support colour management,
because DWM does the work for them.

## Features

| Feature | What it means |
|---|---|
| **One LUT per monitor** | Each display gets its own `.cube` file. Assignments are matched by screen position. |
| **SDR and HDR kept apart** | Every monitor has an SDR LUT and an HDR LUT. When you turn HDR on or off, the right one is used. |
| **Works in fullscreen** | Patches `OverlayTestMode` so games and fullscreen video cannot skip the LUT. |
| **Good quality output** | LUT reading uses tetrahedral interpolation. In SDR it adds blue-noise dithering, so smooth gradients do not show steps. |
| **Reads real `.cube` files** | Supports `LUT_3D_SIZE` from 2 to 128, decimal values, negative values, and files from DisplayCAL and Resolve. |
| **Safe with bad frames** | If a frame cannot be handled, it is skipped. The hook never forces it. |
| **No installer** | `config.xml` sits next to the exe. Nothing is written to the registry. |
| **Lives in the tray** | Starts minimised, can apply at logon, and has a hotkey to compare with and without calibration. |

## Requirements

| Item | Detail |
|---|---|
| OS | Windows 11 23H2, 24H2, 25H2 or 26H2, 64-bit. Older builds use an inherited code path, see below. |
| Display | Any GPU that DWM can use. HDR LUTs need HDR turned on for that monitor. |
| Runtime | [Visual C++ Redistributable](https://learn.microsoft.com/cpp/windows/latest-supported-vc-redist) for the hook. .NET Framework 4.8 for the app. |
| Rights | Administrator. The app needs it to reach `dwm.exe`. |

> [!NOTE]
> **Windows 10 and Windows 11 21H2.** Builds below 22000 use an older code path that this
> fork inherited from upstream. That code looks for exact byte patterns and fixed offsets
> instead of wildcard patterns. Nothing blocks it from running.
>
> It is not tested here, because nobody on the project owns a Windows 10 machine. So the
> status is *untested*, not *removed*.
>
> If you run a 1904x build, press Apply and send the log. If it works, the docs get a
> supported row. If it fails, the log shows which pattern did not match.

## Install

1. Download `colordwm-vX.Y.Z.zip` from [Releases](https://github.com/sadlywoke/colordwm/releases).
2. Unpack it in any folder you can write to. `Documents` is fine.
3. Run `DwmLutGUI.exe` and accept the UAC prompt.
4. For each monitor, pick a `.cube` file in the **SDR LUT** or **HDR LUT** column, depending on the mode that monitor is in.
5. Press **Apply**. The screen may flicker once while DWM rebuilds.

The app goes to the tray. **Disable** removes the hook and gives you the normal desktop
back, without restarting DWM.

To apply it automatically at logon, turn on **Autostart**. The app creates a scheduled
task called `DwmLutGUI_Autostart`, which runs `DwmLutGUI.exe -apply -minimize`. A task is
used instead of a normal startup entry because only a task can start the app with the
rights it needs.

## Using it

**Toggle key.** `Pause` by default. Press it to switch the LUT on and off, so you can
compare with the uncalibrated image. You can change the key in the app.

**Monitor list.** Each row is one display. A monitor is identified by its position in your
layout, so if you move a monitor in Windows display settings, check the assignment again.

**HDR.** Turn HDR on for that monitor, then assign the HDR LUT. It is stored apart from the
SDR LUT, so your SDR calibration is still there when you turn HDR off.

## Command line

The app accepts these switches. Autostart uses them too:

| Switch | What it does |
|---|---|
| `-apply` | Applies the saved setup on start |
| `-minimize` | Starts hidden, in the tray |
| `-disable` | Removes the hook, then stays open |
| `-exit` | Quits when the other switches are done |

`DwmLutGUI.exe -disable -exit` is the fastest way to get your normal desktop back from a
script or a shortcut, without opening the window.

## Files it writes

| Path | What it is |
|---|---|
| `config.xml`, next to `DwmLutGUI.exe` | Monitor assignments, toggle key, autostart state. Delete it to reset everything. |
| `%ProgramData%\colordwm` | A copy of `dwm_lut.dll` and one `.cube` per monitor. Only SYSTEM and Administrators can write here. Users can read. |
| `C:\DWMLOG\dwm.log` | Which DWM functions the hook found, and which path it took. Attach it to bug reports. |

Two optional debug files, used only when someone asks for them: create
`C:\DWMLOG\crashlog.on` to log crashes inside DWM, or `C:\DWMLOG\dumpdwmcore.on` to save a
copy of `dwmcore.dll` so offsets can be rebuilt.

## How it works

The app copies your LUTs to `%ProgramData%\colordwm` and injects `dwm_lut.dll` into
`dwm.exe`. It then calls the exported function `DwmLutInitialize`.

The hook finds `COverlayContext::Present`, the point where DWM finishes a frame. It works
out which monitor that frame belongs to, and draws the frame through the matching LUT
shader. When Windows tries to send a frame straight to the monitor, the hook sets
`OverlayTestMode` to `5`, which keeps the frame inside DWM where the LUT can be applied.

`DllMain` does nothing except return `TRUE`. Setup and cleanup run on their own thread
through `DwmLutInitialize` and `DwmLutShutdown`. So a failed load cannot leave `dwm.exe`
half started.

Offsets, byte patterns and swap-chain discovery for each Windows build are in
**[DOCUMENTATION.md](DOCUMENTATION.md)**.

## Compatibility

| Windows | Build | State |
|---|---|---|
| 11 23H2 | 22631 | supported |
| 11 24H2 | 26100 | supported |
| 11 25H2 | 26200 | supported |
| 11 26H2 | 26300 | supported, current test target |
| 11 21H2 - 22H2 | 22000 - 22621 | inherited code path, untested |
| 10 20H2 - 22H2 | 19042 - 19045 | inherited code path, untested |

The last two rows are the older code path described in the note above. It is built into
the DLL and it is tried on those builds. It is just not tested. A log from one of those
machines helps more than a report that says it does not work.

A Windows update can move an offset even on a supported build. When that happens, the log
shows where the hook gave up. That is what makes it fixable.

## Known limitations

- **3D `.cube` files only.** 1D LUTs and gamma ramps are not used by the pipeline. Export a 3D LUT from DisplayCAL, Resolve or your calibration tool.
- **True exclusive fullscreen is out of reach.** That mode skips DWM, so the image never passes through the hook. Borderless and windowed fullscreen work fine.
- **The LUT covers the whole desktop.** If a program already applies your ICC profile, the correction happens twice. Use the toggle key, or assign an identity LUT for that session.
- **Monitors are tracked by position, not by hardware ID.** If you rearrange your displays in Windows settings, check the assignments again.

## Troubleshooting

| What you see | What to do |
|---|---|
| **"Failed to load or initialize the LUT hook DLL"** | Your DWM build is newer than the offsets. Open an issue with your `winver` output and `C:\DWMLOG\dwm.log`. |
| **No change in games or fullscreen video** | Windows is sending the frame straight to the monitor. Check the log for the `OverlayTestMode` line. If it is there, send the log, because the path changed. |
| **Wrong LUT on the wrong monitor** | Monitor positions changed. Assign them again and press **Apply**. |
| **Colours look doubled or too strong** | The monitor is in HDR but an SDR LUT is loaded, or the other way around. Assign both columns for that display. |
| **The app does not start** | Install the Visual C++ Redistributable and .NET Framework 4.8. |
| **Desktop stays tinted after closing the app** | Press **Disable** before closing. If the window is already gone, run `DwmLutGUI.exe -disable -exit`, or sign out and back in. |

## Privacy

On first run, the app asks if it may send anonymous usage numbers. If you agree, it sends
two events: one at startup, and one per day while it runs. Each event holds a random
install ID made on your machine, the app version and your Windows build number.

It does not send your name, hardware IDs, monitor layout or LUT paths. The server does not
store IP addresses.

You can turn it off in the tray menu at any time. To turn it off permanently, set the
environment variable `COLORDWM_NO_ANALYTICS=1`. That overrides the saved answer. The
answer itself is stored in `%ProgramData%\colordwm`.

## Build from source

You need Visual Studio 2022 with *Desktop development with C++* and *.NET desktop
development*, plus [vcpkg](https://vcpkg.io).

```powershell
git clone https://github.com/sadlywoke/colordwm
cd colordwm
vcpkg integrate install
```

Open `lutdwm.sln`, pick **x64 / Release** and build. The hook gets `minhook` from vcpkg
(see `lutdwm/vcpkg.json`). The app uses .NET Framework 4.8. Nothing else is downloaded
during the build.

The build writes to `lutdwm\x64\Release\` and `DwmLutGUI\DwmLutGUI\bin\Release\`. To test
your own build, copy the DLL next to the app.

## Project layout

```
lutdwm/            C++ hook DLL, injected into dwm.exe
  dllmain.cpp      entry points, DWM hooking, shader, LUT binding
  noise.h          blue-noise texture for SDR dithering
DwmLutGUI/         control app (WPF, .NET Framework 4.8)
  Injector.cs      finds dwm.exe, injects, unloads
  MainViewModel.cs monitor list, config.xml, toggle key
server/            small Go service for the anonymous install counter
```

## Credits

- **Original project:** [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut)
- **Maintenance and Windows 11 support:** [sadlywoke](https://github.com/sadlywoke)
- **MinHook:** Tsuda Kageyu, via vcpkg

Licensed under the GNU General Public License v3.0. See [LICENSE](LICENSE) and
[LICENSE-THIRD-PARTY](LICENSE-THIRD-PARTY).
