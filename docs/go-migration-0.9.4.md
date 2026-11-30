# Upgrading from the .NET panel 0.9.3 to the Go panel 0.9.4

This document describes how an existing installation of the .NET panel
(`YikaiLocal.exe`, 0.9.3 and earlier) becomes a Go panel 0.9.4 installation, how
that is verified, and how to return to 0.9.3.

## What is migrated and what is reused

Both panels use the same `config/panel.json` (schema 2), the same process
ledger (`temp/panel-processes.json`), the same operation lock and the same
component directories. Nothing has to be converted, so the upgrade reuses data
in place and adds only what is missing.

| Item | Treatment |
| --- | --- |
| `config/panel.json`, custom Nginx / Apache / MySQL / PHP configuration | Reused in place. Copied to the backup first. Every value written by 0.9.3 must be unchanged after the hand-over. |
| Site files (`wwwroot`, and project directories outside the root) | Not touched, not copied. |
| MySQL 5.7 / 8.0 data directories | Reused in place by the same `mysqld` binaries. Cold-copied to the backup after a clean shutdown. |
| SQLite databases of SQLite projects | Reused in place. Found by file header, copied and hashed after the stop. |
| Certificates (`config/ssl`) | Reused in place; part of the configuration backup; hashes checked. |
| Existing `backups` | Not touched. The migration adds one directory. |
| PHP 8.0 / 8.2 / 8.3 and an existing 8.5 | Left byte-identical. Projects keep their configured branch. |
| PHP 8.4 / 8.5 / 8.6, Nginx, Apache, MySQL | Installed only when absent. |
| `soft/panel/YikaiLocal.exe` | Kept where it is for rollback; a copy goes to the backup. |
| Shortcuts that target the old executable | Retargeted to `YikaiPanel-Go.exe` (and back on rollback). |

The default PHP version of an upgraded installation stays what it was. Only a
clean installation defaults to PHP 8.6.

## Commands

All commands belong to `YikaiPanel-Go.exe`. The release executable is a GUI
program without console output; add `--log FILE` to keep the progress lines.

| Command | Effect |
| --- | --- |
| `--migrate-inventory [--out FILE]` | Read-only report: versions, counts, running services, sizes, blockers. Writes nothing to the installation. |
| `--migrate-legacy [--phase all\|prepare\|finish] [--data-backup copy\|none]` | `prepare` backs up and stops; `finish` starts under the Go panel and verifies. The installer runs the two phases around its file copy. |
| `--migrate-rollback [--backup DIR] [--restore-data]` | Returns to the .NET panel. |
| `--shutdown` | Stops services and closes panel windows of this installation (used by the uninstaller). |

`--no-launch` suppresses reopening a panel window and retargeting shortcuts;
`--no-auto-rollback` keeps a failed hand-over stopped for inspection.

Reports and logs contain counts and names of the panel's own files only. They
never contain passwords, project names, domains or site content. Per-project
detail (project id and HTTP status) is stored only in `state.json` inside the
installation's own `backups` directory.

## Sequence

`prepare`

1. Inventory. The migration refuses to start when a project uses a PHP branch,
   MySQL version or web server that is not installed, when `panel.json` cannot
   be loaded, or when a process that is not in the panel's ledger runs from a
   component directory (it would hold file locks and could write to a database
   during the backup), or when a project directory exists but cannot be
   accessed from the migrating process (for example a junction refused by
   Windows RedirectionGuard, which Inno Setup 6.5+ enables on installers by
   default; this installer switches it off).
2. Backup of `config` (with hashes), `YikaiLocal.exe` and the process ledger to
   `backups/migration-0.9.4-<timestamp>`.
3. While everything still runs: the HTTP status of every enabled project.
4. The open panel window is closed. Web server and PHP are stopped. With no
   writer left, table names and exact row counts of every user schema are
   recorded for each running MySQL instance. MySQL is shut down cleanly.
5. The migration waits until no process runs from the panel, PHP, web server or
   MySQL directories.
6. SQLite databases are copied and hashed; MySQL data directories are measured
   and cold-copied (`--data-backup none` skips the copy, not the measurement).

If anything fails after step 4 began, the .NET panel is asked to start the
environment again and nothing is migrated.

`finish`

1. In-place checks before anything starts: `panel.json`, certificates, SQLite
   hashes, MySQL directory size and file count, the old executable, and the
   PHP branches used by projects.
2. MySQL is started by the Go panel; table names and row counts must equal the
   recorded ones.
3. The whole environment is started; every service that ran before must run.
4. Every project that answered before must answer with the same HTTP status.
5. Every value 0.9.3 wrote to `panel.json` must be unchanged. Only pool ports
   and unpinned site ports, which either panel reassigns at start, may differ.

Any failure triggers the rollback automatically.

## Rollback

`YikaiPanel-Go.exe --root <root> --migrate-rollback`

1. Closes the Go panel window and stops its services.
2. Copies the current `config` to `<backup>/rollback-<timestamp>/config`, then
   restores every recorded configuration file that differs.
3. With `--restore-data`: moves the current MySQL data directories and changed
   SQLite files into the same `rollback-<timestamp>` directory and restores the
   cold copies. Nothing is deleted. Without the option the databases stay as
   they are, including rows written after the migration.
4. Starts the environment with `YikaiLocal.exe --start` and compares the HTTP
   status of every project with the recorded one.
5. Retargets shortcuts to `YikaiLocal.exe`.

Projects created under the Go panel disappear from the restored `panel.json`;
their files and databases stay on disk. A rolled-back installation can be
upgraded again; each attempt creates its own backup directory.

## Installer behaviour

`YikaiPanel-0.9.4-setup-x64.exe` continues the product entry of the .NET
package (same AppId), so choosing the existing directory is an upgrade.

- Existing installation found: confirmation prompt, then `prepare`, file copy,
  `finish`. Progress is appended to `logs/panel-migration.log`.
- Silent use: `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /DIR="<root>"`.
  `/DATABACKUP=none` skips the cold database copy, `/NOLAUNCH=1` does not open
  the panel. Exit code 0 means upgraded and verified; 3 means verification
  failed and the installation was rolled back; any other non-zero code means
  preparation was refused and nothing changed.
- Uninstall asks the panel to stop the environment, then removes programs and
  bundled components. `config`, `wwwroot`, `data`, `backups` and PHP branches
  that are not part of the package stay. An interactive uninstall can delete
  everything; a silent one never does.
- Reinstalling over kept data adds the bundled components back and reuses the
  data.

## Not covered

- The in-app updater of 0.9.3 replaces only `YikaiLocal.exe`. Do not point the
  update manifest at 0.9.4; the upgrade is the installer.
- There is one full package; the minimal package and the installer's
  default-site page of 0.9.3 have no 0.9.4 counterpart.
- Row counts are not content hashes. A full content comparison would need a
  logical dump on both sides and is not part of the installer.

## In-place upgrade checklist

Rules learned from the first two attempts:

- Launch the installer from a process that is **not** part of an assistant or
  IDE process group: a PowerShell window opened from the Start menu, or a
  window created through WMI. Processes started from the Claude desktop app
  (tool calls, its Terminal panel, the Run button on a code block) are ended
  when the app ends them or restarts.
- The 0.9.3 environment must be **running** before the installer starts.
  Otherwise there is no HTTP baseline and no row-count comparison, and the
  environment is left stopped.
- Do not run the installer while anything else uses `D:\yikai\soft\php`.

Before:

1. `YikaiPanel-Go.exe --root D:\yikai --migrate-inventory` (console build):
   blockers must be empty, `running` must list the web server and MySQL,
   `inaccessibleDirectories` must be 0.
2. Check the installer against its `.sha256` and `artifact.json`, and that this
   exact file has passed `installer-acceptance.ps1` and both scenarios of
   `upgrade-acceptance.ps1`.
3. Free space on the data drive of at least twice `backupBytesNeeded`.
4. Rollback prerequisites: `soft\panel\YikaiLocal.exe` is 0.9.3 and the PHP
   branches used by projects are present.

Run (standalone window):

```powershell
Start-Process <installer> -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/DIR="D:\yikai"','/LOG="<log file>"' -Wait
```

Exit code 0: upgraded and verified. 3: verification failed and rolled back.
Other: refused, nothing changed.

Verify afterwards, read-only: `logs\panel-migration.log` ends with "Migration
to 0.9.4 completed"; MySQL table count and names identical; all projects
answer with the recorded status; `config\migration.json` says `completed`;
listeners belong to the installation; service processes are not inside a job
object of the launching tool.

If the installer or migration is killed part-way:

| Last line in `panel-migration.log` | State | Recovery |
| --- | --- | --- |
| before "Environment stopped" | 0.9.3 still running, nothing changed | none; discard the partial backup folder |
| "Environment stopped" up to the last "cold copy" line | 0.9.3 files, environment stopped, nothing installed | start 0.9.3 (`YikaiLocal.exe --root D:\yikai --start`); discard the partial backup |
| after the backup lines, no "Verified in place" | files may be partly installed, marker `prepared`, environment stopped | `YikaiPanel-Go.exe --root D:\yikai --migrate-rollback`, or `--migrate-legacy --phase finish` to continue |
| "Environment started by the Go panel" without "completed" | running under Go, unverified, marker still `prepared` | `--migrate-legacy --phase finish` to verify and complete, or `--migrate-rollback` |

A backup folder whose `state.json` says `preparing` is incomplete and is not a
restore source.
