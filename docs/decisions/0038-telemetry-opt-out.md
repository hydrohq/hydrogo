# 0038. Installation telemetry is on by default and opt-out

Date: 2026-12-09
Status: Accepted

## Context

Telemetry (`internal/telemetry`, receiver `modules/update-gateway`) shipped with a
`pending` state: nothing was sent until an admin opened **System → System
Updates** and clicked "Enable", or the operator set `HYDRO_TELEMETRY=1`. In
practice that made it opt-in.

The result is visible in the D1 table: two rows, both created within one minute
of each other on 2026-12-01, both from the project's own servers. Meanwhile the
release counters for v0.7.8 showed 11 `install.sh` and 16 `install.ps1`
downloads, and the repository saw no stars, forks or external issues. We cannot
tell whether that is one user, ten users, or CI and mirror bots, because the
opt-in path was never taken. A metric nobody enables is not a privacy win, it is
just an unmeasured product.

## Decision

1. **Default to enabled.** `telemetry.PreferenceState` returns `enabled` when no
   preference file exists. `HYDRO_TELEMETRY=0/false/off/no` and `DO_NOT_TRACK=1`
   still force it off and lock the admin toggle; the admin switch and the
   optional "disable & delete past data" stay as they were. The `pending` state
   is removed from the Go API, the admin badge and the i18n strings.

2. **Keep the payload minimal and boring.** `install_id` (random UUID),
   version, edition, OS/arch, runtime, DB dialect, three coarse buckets and a
   two-letter edge country code. No hostnames, domains, paths, content or user
   data; the receiver never stores the IP. One heartbeat per 24 hours from
   `hydro serve` only, first one after about 15 seconds.

3. **Say it where people look.** README, `docs/telemetry.md`, the admin card and
   this record describe the exact JSON body and both opt-out paths.

## Consequences

- Install counts become real, but small numbers will be dominated by our own
  servers and by mirror traffic; treat a delta, not an absolute, as the signal.
- Default-on telemetry in a source-available product is a trust decision. It is
  only defensible while the payload stays this narrow and opt-out is one env
  var or one click, so any future field addition needs a new decision record.
- Existing installs that had already chosen disabled keep their preference file;
  installs that never chose anything start pinging after the upgrade, which is
  the intended meaning of opt-out.
