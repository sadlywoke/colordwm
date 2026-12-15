# colordwm internals

This page explains how the hook works. It covers how it gets into `dwm.exe`, what it
changes there, how a `.cube` file becomes colour on a monitor, and what to do when a
Windows update moves something.

If you only want to install and use the app, the [README](README.md) is enough.

---

## 1. What is in the repository

| Path | What it does |
|---|---|
| `lutdwm/dllmain.cpp` | The hook DLL. It detects the Windows build, scans for byte patterns, installs the MinHook hooks, detours Present, manages the D3D11 device and shader, reads LUT files and writes the log. |
| `lutdwm/noise.h` | Blue-noise data used for SDR dithering. |
| `lutdwm/vcpkg.json` | One dependency: `minhook`. |
| `DwmLutGUI/` | The control app. WPF, .NET Framework 4.8, x64, runs as administrator. It copies files, injects, shows the monitor list, saves `config.xml`, runs the tray icon, sets autostart and asks about the counter. |
| `DwmLutGUI/Injector.cs` | Every part that touches another process: staging paths, permissions, `LoadLibrary` injection, remote calls, unload and cleanup of old versions. |
| `DwmLutGUI/MainViewModel.cs` | The monitor list, saving `config.xml`, the toggle key. |
| `DwmLutGUI/Analytics.cs` | The optional install counter, the consent flag, the environment override. |
| `server/` | A small Go service that counts installs and active users. It writes one JSON line per event and keeps no database. |

Two programs. No installer, no background service, no driver.

---

## 2. Process and rights

DWM is not a normal process:

- `dwm.exe` runs as `DWM-<session>`, SID `S-1-5-90-<session id>`. It does not run as you.
- It loads `dwmcore.dll`. All the structures this project needs are inside that module.
- The app runs elevated (`requireAdministrator` in `app.manifest`). It opens `dwm.exe` with `PROCESS_VM_*` rights and injects into it.

The hook never writes to disk, never starts another program and never uses the network.
It reads the staged LUT files once and then works from memory.

---

## 3. Files on disk

The hook reads from one folder, with permissions set explicitly:

```
%ProgramData%\colordwm\
  dwm_lut.dll            a copy of the hook
  luts\
    <x>_<y>.cube         SDR LUT for the monitor at desktop position x,y
    <x>_<y>_hdr.cube     HDR LUT for that position
```

`SecurePath()` in `Injector.cs` removes inherited permissions and grants:

| Account | Rights |
|---|---|
| SYSTEM | full control |
| Administrators | full control |
| Users | read and execute |
| `DWM-<session>` (`S-1-5-90-<sid>`) | read and execute |

This matters. Up to version 1.0.10 the DLL was staged in `%SystemRoot%\Temp` with no
permissions set at all. Any local user could replace the file that DWM was about to load.
That is code execution inside the compositor. Version 1.0.11 moved the folder and locked it
down. Upgrades remove the old copies on the next Apply.

**LUT conversion.** `.cube` files are copied without changes. Old `.txt` LUTs, which some
tools export as a flat 65x65x65 list of numbers, are converted to `.cube` by
`CopyOrConvertLut()`. The hook only reads the cube format.

---

## 4. How injection works

`Injector.Inject()` does this, in order:

1. **Check the target.** It finds the `dwm.exe` of the current session and checks it can be opened. It also looks for a copy of the hook left from an earlier run.
2. **Copy the DLL and the LUTs** into `%ProgramData%\colordwm` and set the permissions on every file.
3. **Inject.** It calls `VirtualAllocEx` for the path, writes it with `WriteProcessMemory`, then runs `CreateRemoteThread(LoadLibraryA)`. A plain `LoadLibrary` is used on purpose: it gives the DLL a normal module entry, so `GetModuleHandle` inside DWM and the unload path can both find it.
4. **Find the real base address.** On x64 the thread result is cut to 32 bits, so it cannot be trusted. The injector walks the module list in DWM and reads the real base of `dwm_lut.dll`.
5. **Call `DwmLutInitialize`** on a new remote thread and wait for it to return. Zero means the hooks are installed. Anything else means the build was not recognised. The injector shows the error and leaves the DLL loaded, so the log can be read.
6. **On Disable**, it calls `DwmLutShutdown`, then `FreeLibrary`. The function address comes from the export table of the module that is really loaded in DWM, not from a guessed base address. That is what keeps upgrades and older builds working.

`DllMain` does not take part. It calls `DisableThreadLibraryCalls` and returns `TRUE`. No
file access, no allocation, no MinHook, no D3D. See section 9.

---

## 5. How the build is detected

The hook asks the kernel for the build number with `VerifyVersionInfo`. Unlike
`GetVersionEx`, it cannot be fooled by a manifest:

| Check | Build | Sets |
|---|---|---|
| `>= 26200` | 25H2 and 26H2 | `isWindows11_25h2` |
| `>= 26100` | 24H2 | `isWindows11_24h2` |
| `>= 22621` | 23H2 | `isWindows11_23h2`, `isWindows11` |
| `>= 22000` | other Windows 11 builds | `isWindows11` |
| below | Windows 10 | `isWindows11 = false`, so the inherited path is used |

There are three code paths, not two. When every check fails, `isWindows11` stays false and
the scanner uses the **inherited path**. This is the fixed-offset path with exact byte
patterns that the fork took from [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut). That
project shipped it as Windows 10 20H2 / 21H1 support, builds 19042 and 19043.

Windows 11 21H2 (build 22000) is caught by the `>= 22000` check, so in practice the
inherited path means Windows 10.

That path works the old way, with `memcmp` over the full byte sequence and no wildcards.
`COverlayContext_OverlaysEnabled` is taken at `address - 0x7`. The DirectFlip function is
taken from the second match minus `0xa`. `g_pOverlayTestMode` comes from the displacement at
`address - 5`. If the patterns do not match, `RunDwmInit()` returns non-zero and the app
shows *"Failed to load or initialize the LUT hook DLL"*.

What this path does not have is testing. Nobody on the project owns a Windows 10 machine, so
it is *untested* here, not removed. That is why the compatibility table lists those builds
in a separate row. An exact byte pattern only matches the build it was taken from, so a
19045 file may not match a pattern taken from 19042. Only a log from such a machine can
answer that.

---

## 6. Pattern scanning and per-build values

Offsets change between builds, so the hook does what every tool like this has to do. It
scans `dwmcore.dll` for byte patterns, using a mask so some bytes can be wildcards
(`aob_match_inverse`), and takes the first match. It looks for these, in this order:

1. `COverlayContext::Present`, the function that gets hooked.
2. `COverlayContext::OverlaysEnabled`. This gives the function and, from its RIP-relative displacement, the address of `g_pOverlayTestMode`.
3. The promotion functions: `CWindowContext::IsCandidateDirectFlipCompatible`, `CCompSwapChain::IsCandidateDirectFlipCompatible`, `CCompVisual::IsCandidateForPromotion`, and on some builds `CCompSwapChain::IsCandidateIndependentFlipCompatible`.

Setup only succeeds when the required functions were found. Everything else goes to the
log.

Values that cannot be read from a pattern are stored per build:

| Value | Inherited (Win10) | 11 22H2 - 23H2 | 24H2 | 25H2 / 26H2 |
|---|---|---|---|---|
| `COverlayContext_DeviceClipBox_offset` | `-0x120` | `0x466C` | `0x53E8` | `0x7698` |
| `IOverlaySwapChain_HardwareProtected` | `-0xBC` | `-0x144` | `0x64` | `0x4C` |
| `IOverlaySwapChain` to `IDXGISwapChain` | `-0x118` | `0xE0` | `0x108` | `0x108` (vtable slot) |

The inherited column belongs to the path described in section 5. Its offsets are negative
because the structure was walked backwards from the swap chain, while the newer paths use
forward offsets. It also matches exact bytes instead of using wildcards, which makes it the
least forgiving code in the file.

On 25H2 the `0x108` is `IOverlaySwapChain_GetSwapChain_vtable_offset_w11_25h2`, a vtable
slot and not a direct pointer offset. The swap chain itself is found at runtime:
`g_DynamicSwapChainOffset` is read from the context instead of being hard-coded. That is why
this build survives another change to the frame layout.

One comment in the source is worth keeping. An earlier 25H2 build used a rule of "find
`48 8D 05` within 500 bytes" to locate `CCompSwapChain::IsCandidateIndependentFlipCompatible`.
On 26100.9xxx and 26300 that function does not exist, so the rule hooked a random
`lea rax,[rip+x]` in the middle of another function and corrupted the compositor. Today only
functions that were checked by hand get hooked.

---

## 7. OverlayTestMode and promotion

Windows can send a window's image straight to a display plane. This is called MPO or
DirectFlip. When that happens, the pixel shader never runs, so the LUT is skipped without any
error. Users notice it in games and fullscreen video, because that is where it happens most.

Two things stop it:

- **`g_pOverlayTestMode = 5`.** Set when the hook starts, put back to `0` when it stops. It is the same switch NVIDIA and other tools use to keep the composed path alive. On 25H2 this is the main mechanism, because the promotion hooks there are fragile.
- **The promotion functions return `false`** while a context has an active LUT, so DWM keeps the image on the composed path. The `COverlayContext::OverlaysEnabled` hook is only installed on builds where it was checked. On 25H2 it was removed, because it overwrote `rcx` in a small function and made DWM call `GetDeviceClipBox` with a NULL pointer.

Either way, the result is the same: the shader runs.

### What was measured on 26H2

Build 26300 behaves differently, and this is worth knowing before debugging a report from
that branch. On `dwmcore.dll` 10.0.26100.9278 the following signatures do not match:

| Signature | Matches |
|---|---|
| `COverlayContext::IsCandidateDirectFlipCompatible` 25H2 | 1 |
| `COverlayContext::OverlaysEnabled` 25H2 | 1 |
| `CWindowContext::IsCandidateDirectFlipCompatible` | 0 |
| `CCompSwapChain::IsCandidateDirectFlipCompatible` | 0 |
| `CCompVisual::IsCandidateForPromotion` | 0 |

The three that fail are the ones that promote a surface to a display plane, so on this build
only the `COverlayContext` hooks install. Instrumenting a build with counters showed two
things. `COverlayContext::CheckAndRecordOverlayCandidate` is not called while a game is in
fullscreen, and `COverlayContext::Present` drops to about 13 calls in 8 seconds, which means
DWM went to sleep and the game scanned out on its own.

Setting `DISABLEDXMAXIMIZEDWINDOWEDMODE` on the game's process keeps DWM presenting for the
whole session, and the LUT still does not reach the screen. Borderless or windowed remains
the only reliable way to get a LUT into a game on this build.

---

## 8. How a frame is drawn

`COverlayContext::Present` receives the overlay swap chain and the list of rectangles DWM
wants to present. The hook then:

1. Finds the real context object. Some builds pass a wrapper.
2. Skips protected surfaces. DRM content must not be touched.
3. Picks the source by pixel format:

| Format | Index | Meaning |
|---|---|---|
| `B8G8R8A8_UNORM`, `R8G8B8A8_UNORM`, `*_SRGB`, `R10G10B10A2_UNORM` | 0 | SDR |
| `R16G16B16A16_FLOAT` | 1 | HDR, FP16 composition |

4. Works out which monitor the context belongs to, and so which LUT to use. On 25H2 a monitor without a LUT is left alone. Older builds cannot check the position they read, so if there is only one LUT, it is used on every monitor there.
5. Copies the back buffer into an internal texture if it grew. Caches the render target view, 16 entries. Then draws a full-screen quad for each dirty rectangle with the LUT shader.
6. Releases everything it took and calls the original Present.

The shader (`RenderLUT`) reads the LUT with **tetrahedral interpolation**.
`barycentricWeight()` picks one of six tetrahedra around the sample point. Calibration
software makes the same choice, so a LUT looks the same whether DisplayCAL's loader or this
hook applies it.

In SDR the pass also dithers. The sample position is moved by a blue-noise texture, and the
maths happens in linear space with **gamma 2.2** (`DITHER_GAMMA`). Without this, 8-bit
output shows steps on smooth gradients, which is the most common complaint about simple LUT
loaders.

**More than one monitor.** The monitor for a context is found by reading the `DeviceClipBox`
rectangle from the context and comparing it with the size of the swap chain. There are three
layouts across builds: an integer rectangle, a float rectangle, and one that needs an extra
dereference. The reader tries each one and checks the result against the swap chain width and
height before using it. A context that does not match is skipped, never guessed.

**Cache and expiry.** LUT lookup is cached per context (`LutLookupCache`), keyed on the
context, the LUT pointer, the HDR flag, the width and the height. Each active target stores
the time it was last seen and expires after `LUT_TARGET_TTL_MS = 5000`. That way a reused
context pointer is never treated as already calibrated. The primary HDR context uses the same
5 second expiry.

---

## 9. Lifetime and threads

The loader lock is behind most "DWM hangs at logoff" reports in projects like this one, so
here it is kept boring:

```cpp
DLL_PROCESS_ATTACH: DisableThreadLibraryCalls(hModule); return TRUE;
DLL_PROCESS_DETACH: if (lpReserved == NULL) ShutdownHooks(); return TRUE;
```

Setup runs in the exported `DwmLutInitialize`, on a thread the injector creates after
`LoadLibrary` returns. It:

- checks that `dwmcore.dll` is loaded and inside the expected range,
- turns on the optional crash logger,
- detects the build,
- scans for patterns and installs the hooks,
- sets `OverlayTestMode`,
- sets `g_initialized`.

`DwmLutShutdown` can be called twice safely (it uses a `g_shutdownDone` exchange). It sets
`g_shuttingDown`, so every hook body passes straight through to the original function. Then
it restores `OverlayTestMode = 0`, calls `MH_Uninitialize()`, waits 100 ms for frames that are
still running, and releases the D3D objects and LUT memory.

When the process exits (`lpReserved != NULL`), nothing is done. Windows frees everything
anyway. Touching D3D or MinHook from under the loader lock during logoff is what causes
hangs.

Shared data (`LutLookupCache`, the active target list, the HDR context) is protected by a
mutex. Every hook body checks `g_shuttingDown` before it touches any of it.

---

## 10. Log and diagnostics

The log is always on, in release builds too, because every bug report needs it:

```
C:\DWMLOG\dwm.log      capped at 20 MB
```

`LOG_ONLY_ONCE` stops a repeating failure from filling the disk. Each different message is
written once per process.

Two optional files, off by default:

| File | What it does |
|---|---|
| `C:\DWMLOG\crashlog.on` | Adds a crash handler that logs the faulting module and address |
| `C:\DWMLOG\dumpdwmcore.on` | Saves `C:\DWMLOG\dwmcore.loaded.dll`, so offsets can be taken from the exact file that is running |

How to read the log:

| Line | What it means |
|---|---|
| `dwmcore: ... base=... size=...` | The module was found, and its size is the expected one |
| `DWM HOOK DLL INITIALIZATION. START LOGGING` | Every required function was found and the hooks are live |
| `Set OverlayTestMode global to 5 in DWM memory` | Fullscreen protection is active |
| `Present hook: no dirty rects, skipping` | Nothing to draw this frame. Normal. |
| `LUT not found for index N` | The format was recognised, but no LUT was matched to that context |
| `Hardware protected - unsetting LUT active` | Protected content. This is correct behaviour. |
| `DwmLutInitialize: failed` | No pattern branch matched. The build is not supported. |

---

## 11. Security model

What the design assumes:

- The user is an administrator. Injecting into `dwm.exe` needs it.
- The staging folder is the only place the hook reads from. Only SYSTEM and Administrators can write there. Users and the DWM session can read.
- LUT files are untrusted input. `ParseLUT` checks `LUT_3D_SIZE` against `2..128` before it allocates memory, rejects short files, and limits every read loop to that size. A bad LUT must not be able to ask DWM for gigabytes or write past the buffer.
- The reader accepts lines of three numbers and skips comments and blank lines. It does not read `DOMAIN_MIN` or `DOMAIN_MAX`, so values are expected to be normalised to `0..1`. DisplayCAL and Resolve export them that way.
- The hook never elevates itself, never sends data anywhere and never opens a file outside its staging folder.

What it does not protect against: an administrator who replaces the staged DLL before
pressing Apply. That is the same trust boundary as every administrator-level tool, and it is
out of scope.

---

## 12. Counting service

`server/` is a separate Go program. It answers two questions, how many installs and how many
active users, and nothing else.

```
POST /v1/ping
{"id":"<uuid>","e":"launch|heartbeat","v":"1.0.11","o":"26300","a":"x64"}
```

- Checks: method, body size limit, JSON shape, id format, rate limit.
- Storage: an append-only JSON lines file (`events.jsonl`), size capped and rotated by the service. No database.
- No IP addresses are stored. No history per install beyond the launch and heartbeat times used for the active count.
- Deploy: `deploy.sh` builds and installs it on Debian, under a systemd unit that runs as a normal user.

The client side is in `Analytics.cs`. It sends one event at startup and one per day while
running. The id is random and made on the local machine. The app asks for consent on first
run, has a tray toggle, and reads `COLORDWM_NO_ANALYTICS=1`, which overrides everything.

---

## 13. Building

You need Visual Studio 2022 with the C++ and .NET desktop workloads, plus vcpkg.

```powershell
vcpkg integrate install
```

Open `lutdwm.sln`, pick **x64 / Release** and build.

| Output | Path |
|---|---|
| Hook DLL | `lutdwm\x64\Release\dwm_lut.dll` |
| App | `DwmLutGUI\DwmLutGUI\bin\Release\DwmLutGUI.exe` |

The app uses .NET Framework 4.8. Release zips are put together by hand: the app exe, any
files it needs, and `dwm_lut.dll` next to it. The hook is rebuilt for every Windows build
that moves. The version stored in the exe is what the update check compares with the
`Current Version:` line in the README.

---

## 14. Adding a new Windows build

This is the workflow, in order:

1. Turn on the dumps and reproduce:
   ```
   C:\DWMLOG\dumpdwmcore.on
   C:\DWMLOG\crashlog.on
   ```
   Press Apply once. You get `C:\DWMLOG\dwmcore.loaded.dll` and a log that says which functions were found.
2. Open the saved file in IDA or Ghidra. The symbols are stripped, but the shapes are easy to recognise. `Present` jumps to the overlay swap chain. `OverlaysEnabled` returns a bool and is small. The promotion functions return a bool and take two or three arguments.
3. Write a byte pattern for each required function, with wildcards over every displacement and immediate that changes between builds.
4. Add a `versionInfo` check if this is a new branch. If the structures did not move, use the nearest existing branch instead.
5. Recalculate the values in the table in section 6 by reading the context layout.
6. Test: SDR and HDR, one and two monitors, windowed and fullscreen, Apply, apply again, Disable, logoff and logon.
7. Attach the log to the pull request. A pattern change without a log cannot be reviewed.

---

## 15. Compatibility

| Windows | Build | State |
|---|---|---|
| 11 23H2 | 22631 | supported |
| 11 24H2 | 26100 | supported |
| 11 25H2 | 26200 | supported |
| 11 26H2 | 26300 | supported, current test target |
| 11 21H2 - 22H2 | 22000 - 22621 | inherited path, untested |
| 10 20H2 - 22H2 | 19042 - 19045 | inherited path, untested |

The last two rows use the inherited scanner from section 5. It is built into the DLL and it
runs. Upstream shipped it as Windows 10 20H2 / 21H1 support. This fork has not tested it.
Because it matches exact bytes instead of wildcards, a pattern taken from 19042 may not match
19045. Only a log from such a machine can answer that.

A Windows update can also move an offset inside a supported build. The log is what turns "it
broke" into a fix.

---

## 16. Words used on this page

| Term | Meaning here |
|---|---|
| **DWM** | Desktop Window Manager. The part of Windows that builds the image you see on every screen. |
| **`dwmcore.dll`** | The file inside `dwm.exe` that holds the objects this project hooks. |
| **`COverlayContext`** | DWM's structure for one screen output. Its `Present` function is where a frame is finished. |
| **MPO** | Multi-Plane Overlay. A window's image is sent straight to the display hardware, skipping the normal composition step. |
| **DirectFlip / IndependentFlip** | Other paths that skip composition. Both beat a simple LUT loader. |
| **`OverlayTestMode`** | A DWM global that keeps images on the composed path. Set to 5 while the LUT is active. |
| **`.cube`** | A text file format for 3D LUTs, used by Iridas and Resolve. A `LUT_3D_SIZE` line, then rows of RGB values. |
| **Tetrahedral interpolation** | Reading a 3D LUT by splitting each cell into six tetrahedra. More accurate than trilinear. |
| **Blue-noise dither** | Fine noise added before 8-bit output, so smooth gradients do not show steps. |
| **Present** | The call DWM makes when a frame is finished and ready to be shown. The hook sits in front of it. |
| **Back buffer** | The image DWM is building for one output. The LUT is applied here, before it is handed over. |
| **Swap chain** | The set of buffers a program draws into and hands to Windows. An overlay swap chain is the one DWM owns. |
| **Promotion** | Windows moving a surface onto a hardware display plane so the compositor is skipped. The reason a game can lose the LUT. |
| **Staging folder** | `%ProgramData%\colordwm`. Where the app copies the DLL and the LUT files before DWM loads them. |
| **`C:\DWMLOG\dwm.log`** | The only diagnostics this project writes. Read it first when Apply fails. |
