# Security policy

colordwm puts code inside `dwm.exe`, which runs with high rights, and it stages a
DLL that DWM then loads. That makes a class of reports sensitive rather than
ordinary bugs.

## Report privately

Use **GitHub Security Advisories** on this repository:
<https://github.com/sadlywoke/colordwm/security/advisories/new>

Do not open a public issue for anything on the list below. A public issue is the
right place for everything else, including crashes: the log can be discussed
there.

## In scope

- Anything that lets a user without administrator rights write to the staging
  folder `%ProgramData%\colordwm`, or change which DLL or LUT gets loaded.
- Anything that lets a `.cube` file corrupt memory instead of being rejected, or
  read or write outside the buffer the parser allocated.
- Anything in the hook that can be reached over the network. There should be
  nothing; report it if you find something.
- Anything in the counting service under `server/`: a validation gap, a way past
  the rate limit, log injection, or a path that lets one client write records for
  another install id.
- Anything in the injection path that lets a non-elevated process make the app
  inject into `dwm.exe`.

## Out of scope

- The application needs administrator rights, and it injects into a system
  process. That is the design, not a finding.
- A LUT that produces wrong colours. That is a LUT problem; open an issue.
- The analytics ping. It is opt-in, it can be refused, and
  `COLORDWM_NO_ANALYTICS=1` turns it off. What it sends is documented in the
  README.

## What to include

1. The affected version, from the `Current Version:` line in the README of the
   release you installed.
2. Your Windows build number.
3. The smallest set of steps that shows the problem.
4. Why it crosses a boundary above, in one or two sentences.

If the report needs a memory dump, say so in the advisory and a private place to
send it will be arranged. Do not attach a `dwm.exe` dump publicly: it contains
what was on the screen.

## What happens next

- Acknowledgement within a few days.
- A fix goes out in the next release, with the report credited unless asked
  otherwise.
- If the issue is already public, it is still worth reporting. A public bug with a
  working fix is better than a public bug without one.
