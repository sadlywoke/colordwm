# Contributing to colordwm

Thanks for reading the source. This project hooks the Windows compositor, so a patch is
judged a little differently here than in a normal app. Code can compile and look correct,
and still hang the desktop at logoff or stop applying the LUT in games. This page
describes the kind of change that gets merged.

Read [DOCUMENTATION.md](DOCUMENTATION.md) first. It explains the architecture, the
per-build constants, the injection path and the log. Most questions about *how* something
works are answered there. If your patch makes that page wrong, update it in the same pull
request.

---

## What we want

**Very welcome**

- Support for a new Windows 11 build, or a fix for one that moved after a Windows update.
- Fixes for cases that fail today: a monitor layout, a pixel format, an HDR switch, a DWM restart, a fast user switch, a resolution change.
- Crash reports that come with a log. Without the log there is nothing to look at.
- **A log from Windows 10 (1904x) or Windows 11 21H2.** Nobody on the project owns such a machine. That is why those builds say "untested" in the compatibility table. Press Apply once, keep `C:\DWMLOG\dwm.log` and open an issue. Working or not, the log is useful.
- Speed work in the Present path. That code runs for every frame, on every monitor.
- Corrections to README or DOCUMENTATION where the text no longer matches the code.
- Translations of the text in the app, if you can also keep them updated.

**Not wanted**

- A new hooking strategy with no failing case behind it. "MinHook is old" is not a case. "This crashes on 26200.7xxx after a resolution change, log attached" is a case.
- A new dependency for something Win32 or ten lines of C already do.
- Pull requests that only change formatting. The diff noise costs more than the gain.
- Anything that sends data out, adds telemetry, or uses the network from inside the hook DLL. The hook works offline and stays that way.
- Changes to the inherited Windows 10 path with no log from a machine that reaches it. That code does not need cleaning up. It needs evidence.

---

## Prerequisites

| Tool | Version | Why you need it |
|---|---|---|
| Visual Studio 2022 | 17.x | The C++ project uses toolset `v143` and `stdcpplatest`. |
| VS workload | *Desktop development with C++* | Builds `lutdwm.dll`. |
| VS workload | *.NET desktop development* | Builds the app. |
| [vcpkg](https://vcpkg.io) | current | Provides `minhook`, the only C++ dependency. |
| Windows 11 | 23H2 or newer, x64 | What you are testing on. |

`lutdwm/vcpkg.json` declares the dependency. No baseline is pinned, so vcpkg takes
`minhook` from its current registry. If a vcpkg update breaks the build, report it and
include the vcpkg commit hash.

---

## Build

```powershell
git clone https://github.com/sadlywoke/colordwm
cd colordwm
vcpkg integrate install
```

Open `lutdwm.sln`, pick **x64 / Release** and build. Or run this in a developer prompt:

```powershell
msbuild lutdwm.sln /p:Configuration=Release /p:Platform=x64
```

| Output | Path |
|---|---|
| Hook DLL | `x64\Release\dwm_lut.dll` |
| App | `DwmLutGUI\DwmLutGUI\bin\Release\DwmLutGUI.exe` |

The app uses `packages.config`, and its `HintPath` points at `DwmLutGUI\packages`. Restore
the package before the first build, or the C# side fails with a missing
`WindowsDisplayAPI` reference:

```powershell
nuget restore DwmLutGUI\DwmLutGUI\packages.config -PackagesDirectory DwmLutGUI\packages
```

To test your build, copy `dwm_lut.dll` next to `DwmLutGUI.exe` and start the app. The app
copies the DLL from its own folder into `%ProgramData%\colordwm`, so it always uses the one
you just built. Nothing is registered and nothing is installed.

**Debug builds work.** They are the right way to follow the hook: attach the debugger to
`dwm.exe` *before* you press Apply, set a breakpoint in `COverlayContext_Present_hook`, then
inject. Do not leave a debug build applied while you work. A breakpoint inside Present
freezes the whole desktop. That does not break anything, but it looks like a hang.

Rebuilding the DLL does **not** reload it. Press **Disable**, copy the new DLL, press
**Apply**.

Releases are built by the workflow in `.github/workflows/build.yml` and uploaded as the
`colordwm-x64` artifact. A published zip is that artifact, repackaged without changes. A
local build that comes out a different size is expected: the workflow uses the standard
runner toolchain, so do not treat a size difference as a bad build.

---

## Where things live

| Path | What you change there |
|---|---|
| `lutdwm/dllmain.cpp` | Everything inside DWM: build detection, pattern scanning, hook bodies, the D3D device and shader, LUT reading, log lines. |
| `lutdwm/noise.h` | The blue-noise table used for SDR dithering. It is generated data. Do not edit it by hand. |
| `DwmLutGUI/Injector.cs` | Copying files, setting permissions, `LoadLibrary` injection, remote calls, unload, cleanup of old versions. |
| `DwmLutGUI/MainViewModel.cs` | The monitor list, `config.xml`, the toggle key. |
| `DwmLutGUI/Analytics.cs` | The consent prompt, the counter, `COLORDWM_NO_ANALYTICS`. |
| `server/` | The Go service that counts installs. It is a separate program with its own deploy. |

Two programs and one optional service. If a patch needs a third program, it needs a good
reason.

---

## Coding rules

Follow the file you are editing. The hook is `dllmain.cpp`: one large file, tab
indentation, Win32 types, C-style casts, `NULL` instead of `nullptr`, and the brace on its
own line. The app is C# 7.3 on .NET Framework 4.8: no records, no nullable reference types,
no `switch` expressions.

These rules matter more than style:

**Check a value before you use it.** The hook runs inside `dwm.exe`. A bad pointer does not
throw an error. It takes the desktop down. When you read a structure whose layout you found
by pattern scanning, compare it with something you know first: a swapchain width, a module
range, a format value. If it does not match, skip that frame. Never guess.

**Do nothing in `DllMain`.** It calls `DisableThreadLibraryCalls` and returns `TRUE`. No
file access, no allocation, no MinHook, no D3D. Anything that must run at load time goes in
`DwmLutInitialize`, which the injector calls on its own thread after `LoadLibrary` returns.
The loader lock is the most common cause of "DWM hangs at logoff" in projects like this
one. Do not give it more work.

**Put a limit on everything that comes from outside.** `ParseLUT` reads a file the user
drops in. `LUT_3D_SIZE` is checked against `2..128` before memory is allocated. Short files
are rejected. Every read loop is limited by that size. New readers follow the same shape:
check the size, check the allocation, limit every loop, and close what you opened on every
early return.

**Shared data gets a mutex and a shutdown flag.** The lookup cache, the active target list
and the primary HDR context are mutex protected. Every hook body checks `g_shuttingDown`
before it touches them. A new shared object joins that pattern or does not get added.

**Undo what you patch.** If your code writes to DWM memory, `DwmLutShutdown` must put the
old value back. It must also be safe to call twice.

**One log line per failure, through `LOG_ONLY_ONCE`.** A failure inside Present can happen
thousands of times per second. Each message is written once per process, so the log stays
readable and the disk does not fill.

**Do not change the LUT output by accident.** If colours look different after your change,
say so in the pull request and add before/after screenshots or a measured difference.

---

## Test before you open a pull request

There is no automated test suite. Testing this needs a live compositor, and that is the
hard part. The list below is what a maintainer runs. Run the rows your hardware allows, and
say in the pull request which ones you did.

| | Case | Why it can break |
|---|---|---|
| 1 | SDR, one monitor, windowed | The normal case |
| 2 | SDR, one monitor, borderless fullscreen game | `OverlayTestMode` and promotion |
| 3 | SDR, two monitors, different LUTs | Matching a frame to the right monitor |
| 4 | HDR on, HDR LUT assigned | The FP16 path and the `isWindows11_25h2` branches |
| 5 | Turn HDR off and on while the app runs | LUT switching and context expiry |
| 6 | Apply, apply again, apply once more | Repeating Apply must be safe |
| 7 | Disable, then Apply | Full teardown and reload |
| 8 | Change resolution while applied | Buffer resize |
| 9 | Plug in a monitor while applied | Reused contexts |
| 10 | Sign out and back in | The loader lock and `DllMain` detach |
| 11 | DRM video in a protected program | Protected surfaces must be skipped |
| 12 | Fast user switch | A second DWM session and a second injection |

Rows 1 to 12 are the Windows 11 list. The inherited path used by Windows 10 and 21H2 has no
row, because there is no machine here to run it. If you have one, a single Apply plus the
log is a valid contribution. It is the only way that path moves from "built in" to
"supported".

If your change touches reading files, also try: a valid 17-point cube, a valid 65-point
cube, a 2-point cube, a 128-point cube, a truncated file, a file that claims 100000 points,
and a file full of text instead of numbers. None of them may crash DWM.

The log is part of the test. After a normal run, `C:\DWMLOG\dwm.log` should show the module,
the detected build, `DWM HOOK DLL INITIALIZATION. START LOGGING`, and the `OverlayTestMode`
line. Anything else is either your bug or something worth mentioning.

---

## Add support for a new Windows build

This is the most useful patch you can send, and the steps are always the same. The long
version is section 14 of [DOCUMENTATION.md](DOCUMENTATION.md). Short version:

1. **Get the file.** Create `C:\DWMLOG\dumpdwmcore.on` and `C:\DWMLOG\crashlog.on`, then
   press Apply once. You now have `C:\DWMLOG\dwmcore.loaded.dll`, a copy of the exact module
   running on your machine.
2. **Find the functions** in IDA or Ghidra. The symbols are stripped, but the shapes are
   easy to spot. `COverlayContext::Present` jumps to the overlay swap chain.
   `OverlaysEnabled` is a small function that returns a bool. The promotion functions also
   return a bool and take two or three arguments.
3. **Write the pattern** with wildcards over every displacement and immediate that changes
   between builds. `aob_match_inverse` matches bytes literally, so anything you are not sure
   about must be a wildcard. Put the pattern next to the existing ones for that family.
4. **Gate the build.** Add a `versionInfo` entry with the build number in `RunDwmInit`. If
   the structures did not move, use the nearest existing branch instead. Read the existing
   gates before you add one: 25H2 and 26H2 share a branch on purpose.
5. **Recalculate the constants**: clip-box offset, `IOverlaySwapChain_HardwareProtected`,
   and the `IDXGISwapChain` slot. Do it by reading the context layout in the dump. Add them
   to the table in section 6 of the documentation, not only to the source.
6. **Only hook a function you have checked.** There is a comment in `dllmain.cpp` about a
   25H2 build where a "`48 8D 05` within 500 bytes" guess hooked a random instruction in the
   middle of a function and corrupted the compositor. Guessing at a symbol is how that
   happened.
7. **Run the list** as far as your hardware allows, and attach the log. A pattern change
   without a log cannot be reviewed, because nobody can tell whether you found `Present` or
   something that only looks like it.

If you get the dump and the log but cannot finish the pattern work, open an issue with both
files attached. That is a useful contribution by itself.

---

## Commits and pull requests

Write the subject like an order, and be specific. No prefix convention:

```
Fix clip box resolution on 25H2 after a resolution change
Serve analytics on loopback behind Cloudflare Tunnel
Release v1.0.11
```

A body is optional, but expected for anything that is not obvious: what was wrong, what the
failure looked like, what your fix assumes. Wrap lines at about 80 columns. A version bump
is its own commit, and it must update the `Current Version:` line in `README.md`. The app's
update check reads that exact string. If you forget it, nobody is told about the release.

A pull request should have:

- [ ] What breaks without the change, and on which build.
- [ ] The log lines that show it, before and after.
- [ ] Which rows of the test list you ran.
- [ ] Any change the user can see, in plain words.
- [ ] A documentation update if a constant, a path or a supported build changed.
- [ ] One commit, or a short series where each commit makes sense alone.

Keep a pull request to one subject. A new build pattern plus a README rewrite cannot be
reviewed together, because nobody can tell which half broke the test that failed.

Branch from `master` and target `master`. Force-push your own branch as much as you like
before review. Once review starts, add commits instead, so the reviewer can see what
changed.

---

## Report a bug

Good reports get fixed. The difference is almost always the log.

Include:

1. **`winver` output.** Give the full build number, for example `26300.9974`. "Latest Windows 11" is not a build number, and every DWM revision is a separate target.
2. **`C:\DWMLOG\dwm.log`**, from an Apply that showed the problem. If the app said "Failed to load or initialize the LUT hook DLL", this file is the only thing that says where it stopped.
3. **Your monitor layout.** How many displays, their resolutions and scaling, and whether each one is in SDR or HDR.
4. **What you did.** Apply, apply again, change resolution, plug in a monitor, sign out, start a game.
5. **What happened.** The exact message, a black screen, the desktop restarting, or the LUT landing on the wrong monitor.
6. **`C:\DWMLOG\crashlog.on`** if `dwm.exe` crashed. This adds lines to `C:\DWMLOG\dwm.log` with the faulting module and address, which tells us whether the crash is in the hook, in DWM, or in a driver.

If DWM crashed and restarted, the desktop comes back without the LUT. That is expected: the
hook does not survive a compositor restart. Press Apply again after you have saved the log.

Do not attach a full memory dump of `dwm.exe` to a public issue. It contains what was on
your screen. If a dump is needed, the maintainer will ask for it and give you a private
place to send it.

---

## Security

colordwm puts code inside a process that runs with high rights, and it stages a DLL that
DWM loads. That makes some reports sensitive instead of ordinary bugs:

- Anything that lets a user without administrator rights write to the staging folder, or change what gets loaded.
- Anything that lets a LUT file corrupt memory instead of being rejected.
- Anything in the hook that can be reached over the network. There should be nothing. Report it if you find something.
- Anything in the counting service: a validation gap, a way past the rate limit, or log injection.

Report those through **GitHub Security Advisories** on this repository, not in a public
issue. Everything else belongs in the public tracker, where the log can be discussed.

---

## License

colordwm uses GPL-3.0. By opening a pull request you agree that your work is licensed the
same way. Third-party code keeps its own licence and goes into
[LICENSE-THIRD-PARTY](LICENSE-THIRD-PARTY), not quietly into `dllmain.cpp`. If you port a fix
from another project, say where it came from in the commit body. Several ideas here came
from [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut), and naming that source is part of
keeping the fork honest.

---

## If you are stuck

- **The app says "Failed to load or initialize the LUT hook DLL."** The build is not recognised. The log shows which patterns were found. Open an issue with that log and your `winver` output. That is the fastest path to a fix.
- **The hook loads but colours do not change.** Look in the log for `LUT not found for index N`. The format was recognised, but no LUT was matched to that frame. This is usually a monitor assignment or an SDR/HDR mismatch.
- **It works in a window, not in a game.** Windows is sending the frame straight to the monitor. The log should show that `OverlayTestMode` was set. If it does, the promotion path changed and this is a real bug.
- **DWM restarts when you press Apply.** Your new code hit a fault inside the compositor. A debug build with a breakpoint in the Present hook will show you the line in about a minute.

Questions that are not bugs are welcome in Discussions or on the
[Discord](https://discord.gg/4NZQwWtdv6).
