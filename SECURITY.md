# Security policy

## Supported versions

Security updates are maintained for the `main` branch and the latest `v*` tagged release when published:

| Version | Supported |
| :--- | :--- |
| `main` branch | Yes |
| Latest `v*` release | Yes |
| Older releases | No |

## Reporting a vulnerability

If you discover a security vulnerability in `windows-settings` (such as command injection, unsafe path resolution, unintended file overwrites, credential exposure, or Named Pipe and hook execution flaws), report it privately using the following steps:

1. Do not report security vulnerabilities through public GitHub issues, pull requests, or discussions.
2. Submit a report using [GitHub Private Vulnerability Reporting](https://github.com/lock14/windows-settings/security/advisories/new) on this repository.
3. If private vulnerability reporting is unavailable, contact the repository maintainer directly via GitHub.

### What to include in your report

Include the following details to help triage and resolve the issue:

* A clear description of the vulnerability and affected component (such as `setup.ps1`, `bootstrap.ps1`, `module/WindowsSettings.psm1`, `config/cmd/autorun.cmd`, `bin/ide.ps1`, `bin/theme.ps1`, or GitHub Actions workflows).
* Numbered steps or a minimal PowerShell or `cmd.exe` command sequence to reproduce the issue.
* An impact assessment (such as arbitrary command execution, configuration clobbering, or environment and token exposure).
* Any suggested fixes or mitigations.

### Response timeline

* Receipt of a vulnerability report is acknowledged within 48 hours.
* A status update and remediation timeline are provided within 7 days.
* Once a fix is verified on `main`, a security advisory is published crediting the reporter unless anonymity is requested.

## Provisioner security boundaries

`windows-settings` executes PowerShell, Batch, and Go tooling on developer workstations and enforces three defensive
boundaries:

- **Inspect before execution**: Review `bootstrap.ps1` and `setup.ps1` before running the remote one-liner, or clone
  the repository locally and run `.\setup.ps1 -DryRun` to preview every planned change before modifying files.
- **Minimal privilege scope**: `.\setup.ps1 -User` runs in user space without admin elevation. WinGet or DSC package
  installation runs only in full, `-SystemOnly`, or `-UseDSC` modes, and modified user files receive
  `.bak_<timestamp>` backups before overwriting.
- **Untracked local secrets and hooks**: Keep private hostnames, credentials, and machine-local rules outside tracked
  files using `$HOME\.config\ide\links.ps1`, `$HOME\.config\windows-settings\env.d\*.ps1`,
  `$HOME\.config\windows-settings\aliases.d\*.ps1`, `$HOME\.config\windows-settings\functions.d\*.ps1`, and
  `$HOME\.config\windows-settings\cmd.d\*.cmd`.
