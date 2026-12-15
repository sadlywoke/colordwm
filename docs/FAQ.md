# Frequently asked questions

Answers that keep coming up in issues and on Discord. If the answer here is
wrong for your machine, open an issue with `C:\DWMLOG\dwm.log` and the build
number.

## Why is nothing happening in my game?

Two different reasons, and the log tells them apart.

**Exclusive fullscreen.** A real exclusive-fullscreen swapchain never goes
through DWM, so there is no frame for the LUT to be applied to. Nothing can fix
that from inside the compositor. Switch the game to borderless or windowed
fullscreen.

**The frame still leaves through a display plane.** On 26H2 build 26300 this
happens even when the game window stays composed. `DOCUMENTATION.md` section 7
has the measurement: the candidate hook is never called while a game is
fullscreen, and DWM drops to about 13 presents in 8 seconds. Borderless remains
the reliable option.

## Does this work in HDR?

Yes, with a separate LUT. Turn HDR on for the monitor in Windows first, then
assign a LUT in the **HDR LUT** column. It is stored apart from the SDR one, so
switching HDR off uses the other file without pressing Apply again.

## Do I need to keep the app open?

The hook lives in `dwm.exe`, not in the app. Once **Apply** has run, you can
close the window; the tray icon and the toggle key stay. If `dwm.exe` restarts,
the hook is gone and you press Apply again.

## Why is the desktop still tinted after I closed everything?

The hook is still installed. Run `DwmLutGUI.exe -disable -exit`, or sign out and
back in. Closing the app window does not remove it, which is deliberate: people
close the window and expect the calibration to stay.

## Why does a local build come out a different size than the release?

The release zip is the artifact the CI workflow built on `windows-latest`,
packaged unchanged. Different toolchain versions, different linker flags, and
different strings produce a different size. Size is not a correctness signal.
Compare the `FileVersion` in the exe properties instead.

## What does the app send home?

An opt-in ping: one install id, generated locally, and a version. No IP is
stored, no screen content, no monitor names. The prompt appears once, the
answer is remembered in `analytics.cfg`, and `COLORDWM_NO_ANALYTICS=1` turns it
off regardless of what was answered before. Details in `server/README.md`.

## Can I use it on two monitors with different calibrations?

Yes. Each monitor gets its own row, with its own SDR and HDR LUT. The LUT is
matched to a monitor by position, which comes from the `.cube` file name for the
upstream path: a file called `0_0.cube` belongs to the display whose origin is
0,0.

## I changed the resolution and the LUT landed in the wrong place.

DWM reports a different clip box after a mode change, so the position no longer
matches until the app re-reads it. Press **Apply** again, or run
`DwmLutGUI.exe -apply -exit` from a shortcut.

## Can I automate it at logon?

Use the **Autostart** button. It creates the scheduled task
`DwmLutGUI_Autostart`, which applies your saved setup. To remove it, delete that
task in Task Scheduler, or untick Autostart first.

## Will this get me banned in a game with anti-cheat?

The hook is inside `dwm.exe`, not inside the game, and it does not read or write
game memory. That said, this project cannot make a promise about a third party's
detection logic. If you play something with a kernel anti-cheat and want to be
careful, use `-disable -exit` before you launch it.
