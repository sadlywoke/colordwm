# colordwm

[![Release](https://img.shields.io/github/v/release/suborned/colordwm?style=flat-square&color=3f7cff)](https://github.com/suborned/colordwm/releases)
[![Build](https://github.com/suborned/colordwm/actions/workflows/build.yml/badge.svg)](https://github.com/suborned/colordwm/actions/workflows/build.yml)
[![License](https://img.shields.io/badge/license-GPL--3.0-blue?style=flat-square)](LICENSE)
[![Platform](https://img.shields.io/badge/platform-Windows%2011%20x64-0078d4?style=flat-square)](#compatibility)
[![Discord](https://img.shields.io/badge/discord-join-5865f2?style=flat-square)](https://discord.gg/4NZQwWtdv6)

Applies a 3D LUT colour correction to the whole Windows desktop, through DWM.

<!-- The in-app update check parses the next line. Keep the exact format. -->
Current Version: v1.0.12

Windows ignores your colour profile unless a program asks for it. Games, video players and
the desktop mostly do not, so the calibration you paid for never reaches the screen.

colordwm puts the LUT inside DWM, the part of Windows that draws every frame. Games, video,
the taskbar and the desktop all pass through it. Nothing needs colour management support,
because DWM does the work.

A fixed, maintained fork of the DWM LUT GUI by [ledoge](https://github.com/ledoge/dwm_lut).

## Requirements

- Windows 11 x64, 23H2 or newer. See [Compatibility](#compatibility) for the older
  builds.
- Administrator rights. Injecting into `dwm.exe` is the whole mechanism, and that is
  what the prompt is for.
- A 3D `.cube` LUT made for the monitor it is assigned to. Files from DisplayCAL,
  Resolve, or a monitor maker's own tool all work: the app reads `LUT_3D_SIZE` and the
  rows under it.

## Install

1. Download `colordwm-vX.Y.Z.zip` from [Releases](https://github.com/suborned/colordwm/releases).
2. Unpack it anywhere you can write to, and run `DwmLutGUI.exe`.
3. Pick a `.cube` per monitor in the **SDR LUT** or **HDR LUT** column, then press **Apply**.

Accept the UAC prompt. Injecting into `dwm.exe` needs administrator rights, and the screen
may flicker once while DWM rebuilds.

**Disable** removes the hook and gives you the normal desktop back without restarting DWM.

## Usage

- **Toggle key.** `Pause` by default. Switches the LUT on and off so you can compare.
- **HDR.** Turn HDR on for that monitor, then assign the HDR LUT. It is stored apart from the SDR one.
- **Autostart.** Creates the scheduled task `DwmLutGUI_Autostart`, which applies your setup at logon.
- **Command line.** `-apply`, `-minimize`, `-disable`, `-exit`. For example, `DwmLutGUI.exe -disable -exit` restores the normal desktop from a shortcut.

Files: `config.xml` next to the exe (your setup), `%ProgramData%\colordwm` (staged DLL and
LUT copies), `C:\DWMLOG\dwm.log` (diagnostics). Delete `config.xml` to reset.

## Privacy

The app asks once, at first start, whether it may send a usage ping. Nothing is sent
unless you agree.

- **What is sent.** A random install id generated on your machine, and the version.
- **What is not sent.** No IP is stored, no monitor names, no LUT paths, no screen
  content, no per-user history beyond that one id.
- **Where.** `analytics.bblab.lol`, a small collector. Its source is in
  [`server/`](server/README.md), so you can read what it stores.
- **Off for good.** Set `COLORDWM_NO_ANALYTICS=1`. That wins over a previous yes, so a
  machine that already agreed can be silenced without finding the consent file.
- **Where the answer lives.** `analytics.cfg` in `%ProgramData%\colordwm`.

The counter answers two questions: how many installs, and how many are still in use.
That is the whole of it.

## Compatibility

| Windows | Build | State |
|---|---|---|
| 11 23H2 | 22631 | supported |
| 11 24H2 | 26100 | supported |
| 11 25H2 | 26200 | supported |
| 11 26H2 | 26300 | supported, test target |
| 11 21H2 - 22H2 | 22000 - 22621 | inherited path, untested |
| 10 20H2 - 22H2 | 19042 - 19045 | inherited path, untested |

The last two rows use the older code path from upstream, which shipped it as Windows 10
support. It is built in and it runs, but nobody here has such a machine to test on. If you
do, press Apply and open an issue with `C:\DWMLOG\dwm.log`, working or not.

## Troubleshooting

| Problem | Fix |
|---|---|
| **"Failed to load or initialize the LUT hook DLL"** | Your Windows build is newer than the offsets. Open an issue with your `winver` output and the log. |
| **No effect in games or fullscreen video** | True exclusive fullscreen skips DWM, so nothing can be applied. Use borderless instead. On 26H2 this can also happen while the game window is composed, because the surface still goes to a display plane. |
| **Wrong LUT, or colours too strong** | Monitor order changed, or HDR and SDR are mixed up. Assign both columns and press **Apply** again. |
| **Desktop stays tinted after closing** | Run `DwmLutGUI.exe -disable -exit`, or sign out and back in. |

## Uninstall

1. Press **Disable** in the app, or run `DwmLutGUI.exe -disable -exit`. The hook comes
   out of `dwm.exe` and the desktop goes back to normal. No sign-out, no restart.
2. Turn off **Autostart** if it was on. That deletes the scheduled task
   `DwmLutGUI_Autostart`.
3. Delete the folder you unpacked. `config.xml` lives there, so your setup goes with it.
4. Optional: delete `%ProgramData%\colordwm` (the staged DLL, the LUT copies and the
   analytics answer) and `C:\DWMLOG` (the logs).

Do the first step before the third. Deleting the folder while the hook is installed
leaves `dwm.exe` holding a DLL that is no longer on disk, and the next Apply will tell
you so.

## Build

Visual Studio 2022 with *Desktop development with C++* and *.NET desktop development*, plus
[vcpkg](https://vcpkg.io).

```powershell
git clone https://github.com/suborned/colordwm
cd colordwm
vcpkg integrate install
```

Open `lutdwm.sln`, pick **x64 / Release** and build. If the app project complains
about a missing `WindowsDisplayAPI` reference, restore the NuGet package first:
`nuget restore DwmLutGUI\DwmLutGUI\packages.config -PackagesDirectory DwmLutGUI\packages`.

The hook is written to `x64\Release\`, the app to `DwmLutGUI\DwmLutGUI\bin\Release\`.

## Documentation

| File | Answers |
|---|---|
| [docs/FAQ.md](docs/FAQ.md) | The questions that keep arriving: games, HDR, two monitors, uninstalling. |
| [DOCUMENTATION.md](DOCUMENTATION.md) | How the hook works, what was measured on each build, and why. |
| [CHANGELOG.md](CHANGELOG.md) | What changed in each release. |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to build it, test it, and report a bug that can be fixed. |
| [SECURITY.md](SECURITY.md) | What to report privately instead of in the tracker. |
| [server/README.md](server/README.md) | The usage counter, and what it stores. |

## Contributing

Bug reports need a log and a build number. Read [CONTRIBUTING.md](CONTRIBUTING.md) before
sending a patch, and [DOCUMENTATION.md](DOCUMENTATION.md) for how the hook works.

## License

GPL-3.0. See [LICENSE](LICENSE) and [LICENSE-THIRD-PARTY](LICENSE-THIRD-PARTY).
MinHook by Tsuda Kageyu.
