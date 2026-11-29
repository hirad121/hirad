# Security policy

## Supported versions

Only the latest release of Hirad receives security fixes.

## Reporting a vulnerability

Please report security problems **privately** through GitHub: open this repository's
**Security** tab and choose **Report a vulnerability** (private vulnerability reporting).
Do not open a public issue for a vulnerability.

Include what you found, how to reproduce it, the Hirad version (`hirad version`) and
your operating system. This is a small project maintained by one person: reports are
read and answered on a best-effort basis, with no guaranteed response time.

## Scope and design

- `hirad doctor` is read-only. It never installs, updates or starts anything, sends no
  telemetry, and uploads nothing. It runs a fixed list of tools with fixed arguments and
  fixed timeouts, never builds shell commands from user input, and refuses to run a
  program found only in the current directory.
- A report that `hirad doctor` installs software, changes files, sends data, runs
  anything not in its fixed list, or leaks secrets or user-profile paths in its output
  is in scope.
- Problems in the tools that `doctor` inspects (Git, Python and so on) belong to those
  projects.
