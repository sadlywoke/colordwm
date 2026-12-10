# colordwm internals

This is the engineering side of colordwm: how the hook reaches `dwm.exe`, what it
patches, how a LUT gets from a `.cube` file onto a monitor, and what to do when a
Windows update moves something.

If you only want to install and use the app, the [README](README.md) is enough.

---

## 1. Repository map

| Path | Role |
|---|---|
| `lutdwm/dllmain.cpp` | The hook DLL. Build detection, signature scanning, MinHook installation, Present detour, D3D11 device and shader management, LUT parsing, logging. |
| `lutdwm/noise.h` | Blue-noise texture data used by the SDR dither. |
| `lutdwm/vcpkg.json` | Single dependency: `minhook`. |
| `DwmLutGUI/` | WPF control app (.NET Framework 4.8, x64, `requireAdministrator`). Staging, injection, monitor list, `config.xml`, tray, autostart, analytics consent. |
| `DwmLutGUI/Injector.cs` | Everything that touches another process: staging paths, DACL, `LoadLibrary` injection, remote export calls, unload, legacy cleanup. |
| `DwmLutGUI/MainViewModel.cs` | Monitor model, config persistence, hotkey. |
| `DwmLutGUI/Analytics.cs` | Opt-in install counter, consent flag, environment override. |
| `server/` | Small Go service that receives the counter events and prints install/active numbers. Plain append-only JSONL. |

Two binaries, no installer, no service, no driver.

---

## 2. Process and privilege model

The compositor is not a normal process to touch:

- `dwm.exe` runs as `DWM-<session>`, SID `S-1-5-90-<session id>`, not as the
  interactive user.
- It loads `dwmcore.dll`, which holds every structure this project needs.
- The GUI therefore runs elevated (`requireAdministrator` in `app.manifest`),
  opens `dwm.exe` with `PROCESS_VM_*`, and injects into it. Nothing runs in the
  user's session on the game side.

The hook never writes to disk, never spawns a helper, and never talks to the
network. It reads the staged LUT files once and lives in memory.

---

## 3. Staging on disk

Everything the hook needs lives in one directory with an explicit DACL:

```
%ProgramData%\colordwm\
  dwm_lut.dll            the hook image
  luts\
    <x>_<y>.cube         SDR LUT for the monitor at virtual-desktop position x,y
    <x>_<y>_hdr.cube     HDR LUT for that position
```

`SecurePath()` in `Injector.cs` turns off inherited ACEs and grants:

| Principal | Rights |
|---|---|
| SYSTEM | full control |
| Administrators | full control |
| Users | read and execute |
| `DWM-<session>` (`S-1-5-90-<sid>`) | read and execute |

This matters: versions up to 1.0.10 staged the DLL in `%SystemRoot%\Temp` with a
NULL DACL. Any local user could replace the file that DWM was about to load,
which is local code execution inside the compositor. 1.0.11 moved the staging
directory and restricted it; upgrades delete the old copies on the next Apply.

**LUT conversion.** `.cube` files are copied as-is. Legacy `.txt` LUTs - the
flattened 65x65x65 RGB dumps some tools export - are converted into a proper
`.cube` in `CopyOrConvertLut()`, because the hook's parser only speaks the cube
format.

---

## 4. Injection lifecycle

`Injector.Inject()` runs this sequence:

1. **Verify the target.** `dwm.exe` of the current session must exist and be
   reachable; a previous hook image is looked for first.
2. **Stage the DLL and the LUTs** into `%ProgramData%\colordwm`, applying the DACL
   to every file.
3. **Inject.** `VirtualAllocEx` for the path string, `WriteProcessMemory`, then
   `CreateRemoteThread(LoadLibraryA)`. A stock `LoadLibrary` injection, on
   purpose: it gives the image a normal module entry, so `GetModuleHandle` inside
   DWM and the unload path can both find it.
4. **Find the real base.** The thread result is truncated to 32 bits on x64, so
   the injector enumerates modules in DWM afterwards and takes the actual base of
   `dwm_lut.dll`.
5. **Call `DwmLutInitialize`** on a new remote thread and wait for it. The return
   value is the hook's own status: zero means hooks installed, non-zero means the
   build was not recognised. The injector reports the failure and leaves the
   image loaded so the log can be read.
6. **On Disable**, call `DwmLutShutdown`, then `FreeLibrary`. The export is
   resolved by parsing the export table of the module that is actually mapped in
   DWM, not by assuming an image base, which keeps upgrades and older builds
   working.

`DllMain` does not participate. It calls `DisableThreadLibraryCalls` and returns
`TRUE`. No file I/O, no allocation, no MinHook, no D3D - see section 9.

---

## 5. Build detection

The hook asks the kernel for its build number with `VerifyVersionInfo`, which is
not subject to the manifest-based lies `GetVersionEx` tells:

| Gate | Build | Sets |
|---|---|---|
| `>= 26200` | 25H2, 26H2 enablement | `isWindows11_25h2` |
| `>= 26100` | 24H2 | `isWindows11_24h2` |
| `>= 22621` | 23H2 | `isWindows11_23h2`, `isWindows11` |
| `>= 22000` | any other Windows 11 | `isWindows11` |
| below | Windows 10, and Windows 11 21H2 | `isWindows11 = false` -> legacy branch |

Three branches, not two. When every gate misses, `isWindows11` stays false and the
scanner falls into the **legacy branch**: the fixed-offset, exact-byte-signature path
this fork inherited from [ledoge/dwm_lut](https://github.com/ledoge/dwm_lut), which
shipped it as Windows 10 20H2 / 21H1 support (builds 19042 / 19043). Windows 11 21H2
(build 22000) is caught by the `>= 22000` gate, so in practice the legacy branch means
Windows 10.

That branch still works the old way: `memcmp` against the full byte sequence with no
wildcards, the `COverlayContext_OverlaysEnabled` match taken at `address - 0x7`, the
DirectFlip predicate at the second match minus `0xa`, and `g_pOverlayTestMode` derived
from the displacement at `address - 5`. When the signatures miss, `RunDwmInit()`
returns non-zero and the GUI reports *"Failed to load or initialize LUT hook DLL"*.

What it does not have is testing. The current maintainer has no Windows 10 machine, so
the branch is *unverified* here rather than removed - which is the honest state of it,
and why the compatibility table lists those builds separately from the supported ones.
An exact-byte signature only matches the build it was dumped from, so a 19045 image may
well not match a signature extracted from 19042, and a log is the only way to find out.

---

## 6. Signature scanning and per-build constants

Offsets are not stable across builds, so the hook does what every compositor tool
has to do: it scans `dwmcore.dll` for byte patterns with a wildcard mask
(`aob_match_inverse`) and takes the first match, in this order of preference:

1. `COverlayContext::Present` - the detour target.
2. `COverlayContext::OverlaysEnabled` - yields both the function and, from its
   RIP-relative displacement, the address of `g_pOverlayTestMode`.
3. Promotion predicates: `CWindowContext::IsCandidateDirectFlipCompatible`,
   `CCompSwapChain::IsCandidateDirectFlipCompatible`,
   `CCompVisual::IsCandidateForPromotion`, and on some builds
   `CCompSwapChain::IsCandidateIndependentFlipCompatible`.

Initialisation only succeeds when the required symbols were found. Everything
else is logged.

The values that cannot be derived from the pattern are kept per build:

| Constant | Legacy (Win10 / 11 21H2) | 11 22H2 - 23H2 | 24H2 | 25H2 / 26H2 |
|---|---|---|---|---|
| `COverlayContext_DeviceClipBox_offset` | `-0x120` | `0x466C` | `0x53E8` | `0x7698` |
| `IOverlaySwapChain_HardwareProtected` | `-0xBC` | `-0x144` | `0x64` | `0x4C` |
| `IOverlaySwapChain` -> `IDXGISwapChain` | `-0x118` | `0xE0` | `0x108` | `0x108` (vtable slot) |

The legacy column is the branch section 5 describes, and its offsets are *negative*
because the structure was walked backwards from the swap chain where the newer branches
use forward offsets. It also uses exact `memcmp` signatures instead of wildcard masks,
so it is the least tolerant code in the file.

On 25H2 the `0x108` is `IOverlaySwapChain_GetSwapChain_vtable_offset_w11_25h2`, a vtable
slot rather than a direct pointer offset, and the swap chain itself is found at runtime -
`g_DynamicSwapChainOffset` is resolved from the context instead of hard-coded, which is
why that build tolerates the frame layout changing again.

There is a comment in the source worth keeping: an earlier 25H2 build used a
"`48 8D 05` within 500 bytes" heuristic to find
`CCompSwapChain::IsCandidateIndependentFlipCompatible`. On 26100.9xxx and 26300
that symbol does not exist, so the heuristic hooked a random `lea rax,[rip+x]`
in the middle of a function and corrupted the compositor. Only verified functions
are hooked now.

---

## 7. OverlayTestMode and promotion

A compositor that can hand a window's surface straight to a display plane (MPO,
DirectFlip) does not need to run the pixel shader. If that happens, the LUT is
silently skipped in games and fullscreen video - which is exactly where people
notice it.

Two mechanisms prevent it:

- **`g_pOverlayTestMode = 5`.** Forced at init, restored to `0` at shutdown. This
  is the same switch NVIDIA and friends toggle to keep the composition path
  alive. It is the primary mechanism on 25H2, where the promotion hooks are
  fragile.
- **Promotion predicates return `false`** while a context is LUT-active, so DWM
  keeps the surface on the composed path. The `COverlayContext::OverlaysEnabled`
  hook is only installed on builds where it is verified; on 25H2 it was removed
  because it clobbered `rcx` in a leaf function and made DWM call
  `GetDeviceClipBox` with a NULL pointer.

Either way, the result the user sees is the same: the shader runs.

---

## 8. Rendering

`COverlayContext::Present` receives the overlay swap chain and the list of dirty
rectangles DWM wants to present. The hook:

1. Resolves the real context object (some builds pass a wrapper).
2. Skips hardware-protected surfaces - DRM and protected content must not be
   touched.
3. Picks the source by pixel format:

| Format | Index | Meaning |
|---|---|---|
| `B8G8R8A8_UNORM`, `R8G8B8A8_UNORM`, `*_SRGB`, `R10G10B10A2_UNORM` | 0 | SDR |
| `R16G16B16A16_FLOAT` | 1 | HDR / FP16 composition |

4. Resolves which monitor the context belongs to and therefore which LUT to use.
5. Copies the back buffer into an internal texture if the size grew, caches the
   render target view (16 entries, LRU-ish), and runs a full-screen quad pass per
   dirty rect with the LUT shader bound.
6. Releases everything it took, then calls the original Present.

The shader (`RenderLUT`) samples the LUT texture with **tetrahedral
interpolation** - `barycentricWeight()` picks one of six tetrahedra around the
sample point - which is the same choice calibration software makes, so a LUT
looks identical whether it is applied by DisplayCAL's loader or here.

In SDR the pass also dithers: the sampling position offsets by a blue-noise
texture, computed in linear space with **gamma 2.2** (`DITHER_GAMMA`). Without it,
8-bit output bands on smooth gradients, which is the most common complaint about
naive LUT loaders.

**Multi-monitor.** The monitor for a context is identified by reading the
`DeviceClipBox` rectangle out of the context structure and matching it against the
swap chain dimensions. Three layouts exist across builds (integer rect, float
rect, and one where the context needs one extra dereference), so the reader tries
each and validates the result against the swapchain width and height before
trusting it. A context that cannot be resolved is skipped, not guessed.

**Caches and expiry.** LUT lookup is cached per context
(`LutLookupCache`) keyed on context, LUT pointer, HDR flag, width and height.
Active LUT targets carry a last-seen stamp and expire after
`LUT_TARGET_TTL_MS = 5000`, so a recycled context pointer is never treated as
already calibrated. The primary HDR context has the same 5 second expiry.

---

## 9. Lifetime and threading

The loader lock is the reason for most "DWM hung on logoff" reports in projects
like this one, so this one is deliberately boring there:

```cpp
DLL_PROCESS_ATTACH: DisableThreadLibraryCalls(hModule); return TRUE;
DLL_PROCESS_DETACH: if (lpReserved == NULL) ShutdownHooks(); return TRUE;
```

Initialisation happens through the exported `DwmLutInitialize` on a thread the
injector creates after `LoadLibrary` returns:

- checks `dwmcore.dll` is loaded and inside the expected image range,
- arms the optional crash logger,
- detects the build,
- scans and installs hooks,
- patches `OverlayTestMode`,
- sets `g_initialized`.

`DwmLutShutdown` is idempotent (`g_shutdownDone` exchange), sets
`g_shuttingDown` so every hook body falls through to the original function
immediately, restores `OverlayTestMode = 0`, calls `MH_Uninitialize()`, waits
100 ms for in-flight frames, then releases D3D objects and LUT memory.

On process exit (`lpReserved != NULL`) nothing is done - the kernel reclaims
everything, and touching D3D or MinHook from under the loader lock during logoff
is what causes hangs.

Shared state (`LutLookupCache`, the active target list, the HDR context) is mutex
protected. Hook bodies check `g_shuttingDown` before touching it.

---

## 10. Logging and diagnostics

The log is always on, in release builds too, because every bug report needs it:

```
C:\DWMLOG\dwm.log      capped at 20 MB
```

`LOG_ONLY_ONCE` keeps a repeating failure from filling the disk - each distinct
message is written once per process.

Optional switches, off by default:

| File | Effect |
|---|---|
| `C:\DWMLOG\crashlog.on` | Installs an unhandled exception filter that logs the faulting module and address |
| `C:\DWMLOG\dumpdwmcore.on` | Writes `C:\DWMLOG\dwmcore.loaded.dll` so offsets can be derived from the exact binary that is running |

Reading the log:

| Line | Means |
|---|---|
| `dwmcore: ... base=... size=...` | The module was found and is the expected size |
| `DWM HOOK DLL INITIALIZATION. START LOGGING` | All required symbols were found and hooks are live |
| `Set OverlayTestMode global to 5 in DWM memory` | Fullscreen protection is active |
| `Present hook: no dirty rects, skipping` | Nothing to draw this frame; benign |
| `LUT not found for index N` | Format recognised, but no LUT resolved for that context |
| `Hardware protected - unsetting LUT active` | Protected content; expected behaviour |
| `DwmLutInitialize: failed` | No matching signature branch - unsupported build |

---

## 11. Security model

What the design assumes:

- The user is an administrator. Injecting into `dwm.exe` requires it.
- The staging directory is the only writable surface the hook reads. It is locked
  down to SYSTEM, Administrators, read-only for Users and the DWM session SID.
- LUT files are untrusted input. `ParseLUT` validates `LUT_3D_SIZE` against
  `2..128` before allocating, rejects short files, and bounds the read loops to
  that size. A hostile LUT must not be able to ask DWM for gigabytes or write past
  the buffer.
- The parser accepts numeric triples and skips comments and blanks. It does not
  honour `DOMAIN_MIN` / `DOMAIN_MAX`, so LUT values are expected normalized to
  `0..1`, which is what DisplayCAL and Resolve export.
- The hook never elevates, never calls home, and never opens a file outside its
  staging directory.

What it does not protect against: an administrator who replaces the staged DLL
before Apply. That is the same trust boundary as any administrator-level tool and
is out of scope.

---

## 12. Analytics service

`server/` is a standalone Go binary. It exists to answer two questions - how many
installs, how many active - and nothing else.

```
POST /v1/ping
{"id":"<uuid>","e":"launch|heartbeat","v":"1.0.11","o":"26300","a":"x64"}
```

- Validation: method, body size cap, JSON shape, id format, rate limit.
- Storage: append-only JSONL (`events.jsonl`), size capped, rotated by the
  service, no database.
- No IP addresses are stored. No per-install history beyond launch/heartbeat
  timestamps used for the active counts.
- Deployment: `deploy.sh` builds and installs on Debian behind a systemd unit
  running as an unprivileged user.

The client side lives in `Analytics.cs`: one event at startup, one per day while
running, a random id generated locally and stored under `%ProgramData%\colordwm`,
a consent prompt on first run, a tray toggle, and `COLORDWM_NO_ANALYTICS=1` which
overrides everything.

---

## 13. Building

Requirements: Visual Studio 2022 with the C++ and .NET desktop workloads, plus
vcpkg.

```powershell
vcpkg integrate install
```

Open `lutdwm.sln`, choose **x64 / Release**, build.

| Output | Path |
|---|---|
| Hook DLL | `lutdwm\x64\Release\dwm_lut.dll` |
| GUI | `DwmLutGUI\DwmLutGUI\bin\Release\DwmLutGUI.exe` |

The GUI targets .NET Framework 4.8. Release zips are assembled by hand: GUI exe,
any GUI dependencies, and `dwm_lut.dll` next to it. The hook is rebuilt for every
Windows build that moves, and the version in the assembly is what the in-app
update check compares against `Current Version:` in the README.

---

## 14. Supporting a new Windows build

The workflow that works, in order:

1. Enable dumps and reproduce:
   ```
   C:\DWMLOG\dumpdwmcore.on
   C:\DWMLOG\crashlog.on
   ```
   Apply once. You get `C:\DWMLOG\dwmcore.loaded.dll` and a log that says which
   symbols were found.
2. Open the dump in IDA or Ghidra. The symbols are stripped but the shapes are
   recognisable: `Present` thunks to the overlay swap chain, `OverlaysEnabled`
   returns a bool and is small, the promotion predicates are bool-returning
   methods with two or three arguments.
3. Extract a byte signature for each required symbol, with wildcards over every
   displacement and immediate that changes between builds.
4. Add a `versionInfo` gate if the build is a new branch, or fall into the nearest
   existing one if the structures did not move.
5. Re-derive the constants in the table in section 6 by inspecting the context
   layout.
6. Test the matrix: SDR and HDR, one and two monitors, windowed and fullscreen,
   Apply / re-Apply / Disable, logoff and logon.
7. Attach the log to the PR. A signature change without a log is not reviewable.

---

## 15. Compatibility

| Windows | Build | State |
|---|---|---|
| 11 23H2 | 22631 | supported |
| 11 24H2 | 26100 | supported |
| 11 25H2 | 26200 | supported |
| 11 26H2 | 26300 | supported, current test target |
| 11 21H2 - 22H2 | 22000 - 22621 | legacy branch, unverified |
| 10 20H2 - 22H2 | 19042 - 19045 | legacy branch, unverified |

The last two rows reach the legacy scanner described in section 5. It is compiled in,
it runs, and upstream shipped it as Windows 10 20H2 / 21H1 support. It is not tested by
this fork. Because it matches exact bytes rather than wildcard patterns, whether 19045
still matches a signature extracted from 19042 is an open question that only a log from
such a machine answers.

Cumulative updates can move an offset inside a supported release. The log is what
turns "it broke" into a fix.

---

## 16. Glossary

| Term | Meaning here |
|---|---|
| **DWM** | Desktop Window Manager, the compositor. Owns the final image on every screen. |
| **`dwmcore.dll`** | The module inside `dwm.exe` that holds the compositor objects this project hooks. |
| **`COverlayContext`** | DWM's per-output overlay context. `Present` on it is the frame boundary. |
| **MPO** | Multi-Plane Overlay - a surface handed straight to the display hardware, bypassing composition. |
| **DirectFlip / IndependentFlip** | Promotion paths that skip the composed path; both defeat a naive LUT. |
| **`OverlayTestMode`** | DWM global that keeps content on the composed path. Set to 5 while the LUT is active. |
| **`.cube`** | Iridas/Resolve 3D LUT text format. `LUT_3D_SIZE` followed by RGB triples. |
| **Tetrahedral interpolation** | Sampling a 3D LUT by splitting the cell into six tetrahedra. More accurate than trilinear. |
| **Blue-noise dither** | High-frequency noise used to break up 8-bit banding after the LUT. |
