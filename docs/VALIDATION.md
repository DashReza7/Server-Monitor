# Implementation validation

Validated locally on December 3, 2026. This records observed checks, not a claim that the application has already been deployed to a VPS.

## Automated checks

- Go test suite passes on the Windows development host, including a real read-only query of the Windows Event Log service.
- Tests exercise enrollment, single-use tokens, revocation, role restrictions, origin checks, stale/missing agents, TOTP verification, forecast resets and already-full disks, duplicate suppression, weighted summaries, null/missing metrics, retention, and a SQLite backup/restore round trip.
- Twenty concurrent simulated agents successfully stored 1,200 samples. Observed runs completed this database-ingestion test in approximately 0.11–0.17 seconds. This is a short burst test, not a sustained throughput guarantee.
- Three frontend tests verify gaps, unavailable readings, and real zero values in historical charts.
- TypeScript checking and the production Vite build pass.
- `go vet ./...` passes.
- Windows installer passes PowerShell syntax parsing.

## End-to-end checks

- Ran the native Windows central executable with a separate disposable SQLite database.
- Exercised login, enrollment, HTTP metric ingestion, fleet queries, resource history, check history, and disk forecasting through the real HTTP API.
- Enrolled twenty labeled synthetic servers; stored 1,200 historical samples and verified returned forecasts and historical points.
- Ran a native Windows agent against localhost with real CPU, memory, disk, network, HTTP endpoint, and service collection.
- Used the browser to verify sign-in, the empty dashboard, populated fleet, server details, charts, storage, and service results. Browser checks exposed the service-access and forecast edge cases, which were fixed and covered by tests.
- Restarted using the final packaged server against the existing test database, successfully exercising the schema upgrade. The final packaged agent reported Windows Event Log as healthy, and disks already above 90% displayed the correct threshold state. Account/team screens rendered without browser errors.

## Resource observation

A 20-second local process measurement, after loading the synthetic fleet and while one real Windows agent sampled every 10 seconds, reported:

| Process | Resident working set | Private committed memory | CPU during measurement |
| --- | ---: | ---: | ---: |
| Central server | 27.5 MiB | 60.3 MiB | Rounded to 0% of one core |
| Windows agent | 56.6 MiB | 55.0 MiB | 0.08% of one core |

These figures are a snapshot on this development machine, not resource limits or sizing promises. Working set and private commit measure different things. The test did not continuously ingest from twenty real hosts. Database size, history retention, probe counts, disk speed, and simultaneous chart queries affect resource usage. The Go runtime memory settings are soft GC targets, not hard process caps.

## Release and deployment limits

Windows installer update (2026-12-04): both components now use NSSM. Installer/helper/package syntax checks and helper tests passed under Windows PowerShell 5.1 and PowerShell 7. Tests invoke a small native argument recorder to verify paths with spaces, nested application arguments, empty strings, Unicode, trailing backslashes, and nonzero exit handling. Mocked NSSM calls verify both service configurations, LocalService, automatic startup, restart/shutdown settings, and cleanup after configuration failure. CI runs these tests on Windows with PowerShell 5.1. The Windows archive includes the helper and updated installation/migration instructions; NSSM itself is an external prerequisite. No NSSM service was installed on this development machine, so real SCM startup, reboot, graceful shutdown, and target-host permissions still require a Windows VPS pilot.

Linux update (2026-12-19): the Go tests pass on Linux (Ubuntu 24.04 under WSL 2). The Linux installer was run as root against a real systemd in a disposable sandbox on that system. Checks covered a busy port, a rejected password followed by a retry, service startup and shutdown, sign-in and agent metrics through Caddy with a locally issued certificate, backup, installation on a restored database, and re-enrolling an agent after losing the database. Debian itself, a reboot, public DNS, and a publicly trusted certificate were not tested.

Agent proxy support (2026-12-20): tests on Windows and Linux send metrics to an HTTPS test server through HTTP CONNECT and SOCKS5 proxies, and verify that the proxy receives the host name, that enrollment saves the proxy, and that checks bypass it. It was not tested with a real Xray instance.

- Native executables compile for Windows amd64, Linux amd64, and Linux arm64 without CGO.
- Linux executables are cross-compiled; see the Linux update above for what was run. Windows Server service installation also requires a pilot; collection was exercised as a normal process on Windows 11.
- The installation scripts were prepared and reviewed, but were not executed against the user's operating-system services.
- Caddy deployment, HTTPS certificates, Xray's configured statistics API, and real service permissions must be verified on the target VPSs. Their configuration was not changed during development.
- No external server was contacted for deployment. No production account or credential was created. All local test credentials and synthetic data are isolated under the ignored `.local-test` directory.
- CI includes Windows and Linux test jobs but has not run remotely because the workspace is not yet a published repository.

For the first pilot, enroll one Windows VPS and one Linux VPS; compare CPU/RAM/disk counters with native tools; interrupt and restore connectivity to exercise buffering; verify service permissions; and perform an off-host backup/restore drill. An independent external availability check is recommended for the central host when operational monitoring is introduced.
