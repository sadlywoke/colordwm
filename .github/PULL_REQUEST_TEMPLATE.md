<!-- One subject per pull request. A new build pattern plus a README rewrite cannot
     be reviewed together, because nobody can tell which half broke the test. -->

## What this changes

<!-- One or two sentences. What behaviour is different after this merges? -->

## Why

<!-- The problem it solves, or the log line it fixes. Link the issue if there is one. -->

## Tested on

| | |
|---|---|
| Windows build (`winver`) | |
| colordwm version | |
| Monitors | |
| Build | `Debug` / `Release` |

<!-- If you changed the hook, say which path you followed: which function you set
     a breakpoint in, and whether it was reached. "It compiles" is not a test for
     anything that touches dwm.exe. -->

## Checklist

- [ ] Builds as `x64 / Release` with no new warnings.
- [ ] The one subject is this pull request; unrelated tidying is a separate one.
- [ ] Any `.cube` parsing change was tried against a malformed file, not only a good one.
- [ ] Ported code says where it came from in the commit body, and its licence is in `LICENSE-THIRD-PARTY`.
