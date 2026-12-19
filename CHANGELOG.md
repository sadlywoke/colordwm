# Changelog

Notable changes, newest first. A release only gets an entry here once it is
published; the section headings are the tag names, so they link to the same
page the in-app update check opens.

Older releases than the ones listed below predate this file. Their notes are on
the [releases page](https://github.com/suborned/colordwm/releases).

## v1.0.13 — 2026-12-15

Moved to the `suborned` account, and findable by name.

**Account**

- The repository moved from `sadlywoke/colordwm` to `suborned/colordwm`. Every
  address in the code and the documents was rewritten: the update check, the
  release link, the About window, the badges, the security advisories link and
  the clone command.
- The old addresses still redirect, but they are not relied on any more. A
  released binary should point at the name that owns the repository, not at a
  former one.
- Anyone who installed before this release keeps working: the update check
  follows the redirect and still reads the current version.

**Discoverability**

- The description and topics now name the project the way people search for it:
  `DWM LUT GUI`, `dwm-lut`, `dwm-lut-gui`.
- The README describes it as a fixed, maintained fork of the DWM LUT GUI.

Tested on Windows 11 26H2 build 26300.10251, single 1920x1080 SDR display.

## v1.0.12 — 2026-12-15

Monitors without a LUT, and a build that comes from CI.

**Monitors**

- On 25H2, a monitor with no LUT no longer borrows the calibration of another
  monitor. The single-LUT fallback is dropped on that path, because the position
  is already validated against the back buffer there: a mismatch means "this
  monitor has no LUT", not "the coordinates are unreliable". The fallback stays
  on the older paths, where the position is read without that check.
- Single-monitor systems were tested on this build before release.

**Documentation**

- `DOCUMENTATION.md` section 7 records what a 26H2 machine does with a fullscreen
  game: three of the promotion signatures do not match on build 26300, the
  candidate hook is never called while a game is fullscreen, and DWM stops
  presenting.
- The README troubleshooting row for games now says this can happen on 26H2 even
  when the game window stays composed.

**Build**

- The binaries in this release are the ones the workflow built on
  `windows-latest`, uploaded as an artifact and packaged unchanged.
- The workflow uploads that artifact, so a release no longer depends on a local
  toolchain.

Tested on Windows 11 26H2 build 26300.10251, single 1920x1080 SDR display.
