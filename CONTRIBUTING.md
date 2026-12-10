# Contributing to colordwm

Thanks for looking at the source. This project hooks the Windows compositor, so the bar
for a patch is a little different from a normal app: a change that compiles and looks
correct can still hang the desktop on logoff, or silently stop applying the LUT in
fullscreen games. This document is what a usable contribution looks like here.

Read [DOCUMENTATION.md](DOCUMENTATION.md) first if you have not. It describes the
architecture, the per-build constants, the injection lifecycle and the logging. Almost
every question about *how* something works is answered there, and a patch that contradicts
it needs a documentation change in the same pull request.

---

## What is wanted

**Very welcome**

- Support for a new Windows 11 build, or a fix for one that moved under a cumulative update.
- Fixes that make the hook survive a case it currently fails: a monitor layout, a pixel
  format, an HDR transition, a DWM restart, a fast user switch, a resolution change.
- Crash reports with a log that actually shows where it gave up.
- **A log from Windows 10 (1904x) or Windows 11 21H2.** Nobody on the project owns one,
  which is the entire reason those builds say "unverified" in the compatibility table.
  Press Apply once, keep `C:\DWMLOG\dwm.log`, open an issue. Works or fails, both outcomes
  are worth having.
- Performance work in the Present path. It runs on every composed frame, on every monitor.
- README and DOCUMENTATION corrections where the text no longer matches the code.
- Translation of the user-facing strings in the GUI, if you also maintain it.

**Not wanted**

- Rewrites of the hooking strategy without a failing case behind them. "MinHook is old"
  is not a case. "This crashes on 26200.7xxx after a resolution change, here is the log"
  is a case.
- A dependency added for something the Win32 API or ten lines of C already do.
- Formatting-only pull requests. The diff noise costs more than the tidiness gains.
- Anything that phones home, adds telemetry, or touches the network from inside the hook
  DLL. The hook is offline by design and stays that way.
- Changing the legacy branch without a log from a machine that reaches it. That code path
  is inherited, exact-byte, and untested here; it does not need tidying, it needs evidence.

---

## Prerequisites

| Tool | Version | Why |
|---|---|---|
| Visual Studio 2022 | 17.x | The C++ project uses toolset `v143` and `stdcpplatest`. |
| VS workload | *Desktop development with C++* | Builds `lutdwm.dll`. |
| VS workload | *.NET desktop development* | Builds the WPF GUI. |
| [vcpkg](https://vcpkg.io) | current | Provides `minhook`, the only C++ dependency. |
| Windows 11 | 23H2 or newer, x64 | The thing under test. |

`lutdwm/vcpkg.json` declares the manifest; there is no baseline pinned, so vcpkg resolves
`minhook` from its current registry. If a vcpkg update ever breaks the build, that is a
bug worth reporting with the vcpkg commit hash in the report.

---

## Build

```powershell
git clone https://github.com/sadlywoke/colordwm
cd colordwm
vcpkg integrate install
```

Open `lutdwm.sln`, select **x64 / Release**, build. Or from a developer prompt:

```powershell
msbuild lutdwm.sln /p:Configuration=Release /p:Platform=x64
```

| Output | Path |
|---|---|
| Hook DLL | `lutdwm\x64\Release\dwm_lut.dll` |
| GUI | `DwmLutGUI\DwmLutGUI\bin\Release\DwmLutGUI.exe` |

To run a local build, copy `dwm_lut.dll` next to `DwmLutGUI.exe` and launch the GUI. The
injector stages the DLL from the GUI's own directory into `%ProgramData%\colordwm`, so it
picks up whatever you just built. No registration, no installer.

**Debug builds work**, and they are the right way to step through the hook: attach the
debugger to `dwm.exe` *before* pressing Apply, set a breakpoint in
`COverlayContext_Present_hook`, then inject. Do not leave a debug build applied while you
work - a breakpoint hit inside Present freezes the entire desktop, which is survivable but
annoying, and on a laptop it will look like a hang.

Rebuilding the hook while it is loaded in DWM does **not** reload it. Press **Disable**,
copy the new DLL, press **Apply**.

---

## Where things live

| Path | What changes there |
|---|---|
| `lutdwm/dllmain.cpp` | Everything in-process: build detection, AOB scanning, hook bodies, D3D device and shader, LUT parsing, log lines. |
| `lutdwm/noise.h` | Blue-noise table for the SDR dither. Generated data - do not hand-edit. |
| `DwmLutGUI/Injector.cs` | Staging, DACL, `LoadLibrary` injection, remote export calls, unload, legacy cleanup. |
| `DwmLutGUI/MainViewModel.cs` | Monitor model, `config.xml`, toggle key. |
| `DwmLutGUI/Analytics.cs` | Consent, the counter, `COLORDWM_NO_ANALYTICS`. |
| `server/` | Go collector for the install counter. Separate binary, separate deploy. |

Two binaries and one optional service. If a patch needs a third process, it needs a reason.

---

## Coding standards

Match the file you are editing. The hook is `dllmain.cpp` - one large translation unit,
tabs for indentation, Win32 types, C-style casts, `NULL` rather than `nullptr`, brace on
its own line. The GUI is C# 7.3 on .NET Framework 4.8 - no records, no nullable reference
types, no `switch` expressions.

Rules that matter more than style:

**Validate before you trust.** The hook runs inside `dwm.exe`. A wild pointer does not
throw, it takes the desktop down with it. Every read from a structure whose layout is
inferred from a signature scan gets validated against something known - a swapchain width,
a module range, a format enum - before it is used. A context that cannot be resolved is
skipped, never guessed.

**Nothing in `DllMain`.** It calls `DisableThreadLibraryCalls` and returns `TRUE`. No file
I/O, no allocation, no MinHook, no D3D. Anything that needs to happen at load time goes in
`DwmLutInitialize`, which the injector calls on its own thread after `LoadLibrary` returns.
The loader lock is the single most common cause of "DWM hangs at logoff" in compositor
tools; do not hand it new work.

**Bounds on everything that comes from outside.** `ParseLUT` reads a file the user drops
in. `LUT_3D_SIZE` is validated to `2..128` before allocation, short files are rejected, and
the read loops are bounded by that size. New parsers follow the same shape: size check,
allocation check, every loop bounded, every early return closes what it opened.

**Teams with a shared lifetime get a mutex and a shutdown flag.** The lookup cache, the
active-target list and the primary HDR context are mutex protected, and every hook body
checks `g_shuttingDown` before touching them. A new shared object either joins that pattern
or does not get added.

**Restore what you patch.** If a change writes to DWM memory, `DwmLutShutdown` must put the
original value back, and it must be safe to call twice.

**One log line per failure, via `LOG_ONLY_ONCE`.** A repeating failure inside Present fires
thousands of times a second. Every distinct message is written once per process so a log is
readable and a disk does not fill.

**No quiet behaviour changes to the LUT pipeline.** If the output colour moves, say so in
the pull request and include before/after screenshots or a measured delta.

---

## Testing before you open a pull request

There is no automated test suite - it would need a live compositor, which is the hard part.
The matrix below is what a maintainer runs, and what you should run on the change you can
reach. Say in the pull request which rows you actually covered.

| | Case | Why it breaks |
|---|---|---|
| 1 | SDR, single monitor, windowed | Baseline |
| 2 | SDR, single monitor, borderless fullscreen game | `OverlayTestMode` / promotion |
| 3 | SDR, two monitors, different LUTs | context to monitor resolution |
| 4 | HDR on, HDR LUT assigned | FP16 path, `isWindows11_25h2` branches |
| 5 | Toggle HDR off and on with the app running | LUT switching, context expiry |
| 6 | Apply, re-Apply, Apply again | idempotency, hook reinstallation |
| 7 | Disable, then Apply | full teardown and reload |
| 8 | Change resolution while applied | buffer resize path |
| 9 | Hot-plug a monitor while applied | context recycling |
| 10 | Sign out and back in | loader lock, `DllMain` detach |
| 11 | DRM content in a protected app | hardware-protected surfaces must be skipped |
| 12 | Fast user switch | second DWM session, second injection |

Rows 1-12 are the Windows 11 matrix. The legacy branch that Windows 10 and 21H2 fall into
has no row because there is no machine here to run it on - if you have one, a single Apply
plus the log is a valid contribution on its own, and it is the only way that branch goes
from "compiled in" to "supported".

Plus, for anything that touches parsing: a valid 17-point cube, a valid 65-point cube, a
2-point cube, a 128-point cube, a truncated file, a file with a 100000-point header and a
file with garbage instead of numbers. None of them may crash DWM.

The log after each run is part of the test. `C:\DWMLOG\dwm.log` should show the module,
the detected build, `DWM HOOK DLL INITIALIZATION. START LOGGING`, and the
`OverlayTestMode` line. Anything else in it is either your bug or something to mention.

---

## Adding support for a new Windows build

This is the most useful kind of patch and the one with the clearest recipe. The full
version is section 14 of [DOCUMENTATION.md](DOCUMENTATION.md). Short form:

1. **Get the binary.** Create `C:\DWMLOG\dumpdwmcore.on` and `C:\DWMLOG\crashlog.on`, then
   press Apply once. You now have `C:\DWMLOG\dwmcore.loaded.dll`, the exact module that is
   running on your machine.
2. **Find the symbols** in IDA or Ghidra. They are stripped but the shapes are
   recognisable: `COverlayContext::Present` thunks to the overlay swap chain,
   `OverlaysEnabled` is a small bool-returning function, the promotion predicates return
   bool and take two or three arguments.
3. **Extract signatures** with wildcards over every displacement and immediate that changes
   between builds. `aob_match_inverse` treats bytes as literal; anything you are unsure
   about belongs in a wildcard, and the pattern belongs next to the existing ones for that
   family.
4. **Gate the build.** Add a `versionInfo` entry with the build number in `RunDwmInit`, and
   fall through to the nearest existing branch when the structures did not move. Read the
   existing gates before adding one; 25H2 and 26H2 share a branch on purpose.
5. **Re-derive the constants** - clip-box offset, `IOverlaySwapChain_HardwareProtected`,
   the `IDXGISwapChain` vtable slot - by inspecting the context layout in the dump. Put
   them in the table in section 6 of the documentation, not just in the source.
6. **Only hook a function you verified.** There is a comment in `dllmain.cpp` about a
   25H2 build where a "`48 8D 05` within 500 bytes" heuristic hooked a random `lea` in the
   middle of a function and corrupted the compositor. Heuristics that guess at a symbol
   are how that happened.
7. **Run the matrix** as far as your hardware allows, and attach the log. A signature change
   without a log is not reviewable - there is no way to tell whether you found `Present` or
   something that looks like it.

If you get as far as a dump and a log but cannot finish the signature work, open an issue
with both attached. That is a useful contribution on its own.

---

## Commits and pull requests

Commit subjects are imperative and specific, no prefix convention:

```
Fix clip box resolution on 25H2 after a resolution change
Serve analytics on loopback behind Cloudflare Tunnel
Release v1.0.11
```

Body text is optional but expected for anything non-obvious: what was wrong, what the
failure looked like, what the fix assumes. Wrap at about 80 columns. Version bumps are
their own commit and must update the `Current Version:` line in `README.md` - the in-app
update check parses that exact string, and forgetting it means nobody is told about the
release.

A pull request should contain:

- [ ] What breaks without the change, and on which build.
- [ ] The log lines that show it, before and after.
- [ ] Which rows of the test matrix you ran.
- [ ] Any behaviour change the user can see, stated plainly.
- [ ] A documentation update if a constant, path, or supported build changed.
- [ ] One commit, or a small series where each commit stands on its own.

Keep pull requests to one concern. A new build signature plus a README rewrite cannot be
reviewed together because there is no way to tell which half broke the test that failed.

Branch from `master`, target `master`. Force-push your own branch as much as you like
before review; after review starts, add commits instead so the reviewer can see what
changed.

---

## Reporting a bug

Good reports get fixed. The difference is almost always the log.

Include:

1. **`winver` output** - the full build number, e.g. `26300.9974`. "Windows 11 latest" is
   not a build number, and every DWM revision is its own target.
2. **`C:\DWMLOG\dwm.log`**, from an Apply that reproduced the problem. If the app said
   "Failed to load or initialize the LUT hook DLL", this file is the only thing that says where it gave
   up.
3. **The monitor layout** - how many displays, their resolutions and scaling, SDR or HDR
   per display.
4. **What you did** - Apply, re-Apply, resolution change, hot-plug, sign out, game launch.
5. **What happened** - the exact message, the screen going black, the desktop restarting,
   the LUT applying to the wrong monitor.
6. **`C:\DWMLOG\crashlog.on`** in place if `dwm.exe` crashed. That produces
   `C:\DWMLOG\dwm.log` entries with the faulting module and address, which is what
   identifies whether the crash is in the hook, in DWM, or in a driver.

If DWM crashed and restarted, the desktop comes back uncalibrated - that is expected, the
hook does not survive a compositor restart. Press Apply again after you have the log.

Do not attach a full memory dump of `dwm.exe` to a public issue. It contains the contents
of your screen. If a dump is needed, the maintainer will ask for it and give you a private
channel.

---

## Security

colordwm injects code into a SYSTEM-adjacent process and stages a DLL that DWM loads. That
makes a few classes of report sensitive rather than ordinary bugs:

- Anything that lets a non-administrator write to the staging directory or influence what
  gets loaded.
- Anything that lets a LUT file cause memory corruption instead of a rejected load.
- Anything reachable in the hook from a network surface. There should be nothing; report
  it if you find otherwise.
- Anything in the analytics service - validation gaps, rate-limit bypass, log injection.

Report those through **GitHub Security Advisories** on this repository rather than a public
issue. Everything else belongs in the public issue tracker where the log can be discussed
openly.

---

## Licensing

colordwm is GPL-3.0. By opening a pull request you agree that your contribution is licensed
under the same terms. Third-party code keeps its own licence and goes in
[LICENSE-THIRD-PARTY](LICENSE-THIRD-PARTY), not silently into `dllmain.cpp`. If you are
porting a fix from another compositor project, say where it came from in the commit body -
several of the ideas here came from [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut) and
crediting that lineage is part of keeping the fork honest.

---

## Getting unstuck

- **The GUI says "Failed to load or initialize the LUT hook DLL."** The build is not recognised. The log
  says which signatures were found; an issue with that log and your `winver` is the fastest
  path to a fix.
- **The hook loads but nothing changes colour.** Check the log for
  `LUT not found for index N` - the format was recognised but no LUT resolved for that
  context, usually a monitor assignment or an HDR/SDR mismatch.
- **It works windowed, not in a game.** The frame is being promoted to an MPO plane. The log
  should show `OverlayTestMode` patched; if it does, the promotion path changed and that is
  a real bug.
- **DWM restarts on Apply.** Something in the new code path faulted inside the compositor.
  A debug build with a breakpoint in the Present hook tells you which line in about a
  minute.

Questions that are not bugs are fine in Discussions or on the [Discord](https://discord.gg/4NZQwWtdv6).
