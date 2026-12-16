**English** | [Türkçe](docs/i18n/README.tr.md) | [Français](docs/i18n/README.fr.md) | [Español](docs/i18n/README.es.md) | [Português](docs/i18n/README.pt.md)

# 42-cli

`42-cli` brings **42 School Intra** to your terminal through the `intra` command. Inspired by `gh`, it pairs fast CLI workflows with a full-screen ASCII/TUI dashboard so you can check your profile, browse campus projects, manage evaluation slots, clone Vogsphere repositories, and join events without waiting on the browser.

> **Note:** `42-cli` is an unofficial, student-made community tool and is not affiliated with, endorsed by, or maintained by 42 School.

## Features

- **Full-Screen TUI Dashboard (`intra` / `intra dashboard`):** 4-tab terminal interface with transparent-background-safe adaptive colors, ASCII `42` profile banner, **ASCII logtime heatmap**, project browser, evaluations & slots view, and live campus event registration.
- **Global Campus & Holy Graph Ring Awareness (`intra project`):** Lists your projects, resolves `42next` and classic `42cursus` curriculum tracks across any 42 campus, filters available registrations to your current Holy Graph ring, opens interactive arrow-key pickers when no argument is given, clones Vogsphere repos safely, and explains registration locks cleanly.
- **Visual Slot Scheduler & Fast Shortcuts (`intra slot`):** Interactive 7-day 15-minute slot grid (`1` to toggle 1h, `2` to toggle 2h, `Space` for 15m) plus concise commands such as `intra slot open 14:00-16:00`, `intra slot open +1h 2h`, and `intra slot close --all`.
- **Peer Evaluations (`intra eval`):** List upcoming or past evaluations with scores, flags, and comments, and clone peer Vogsphere repositories with one command.
- **Campus Events (`intra event`):** Browse cursus-filtered campus events, check capacity, and register or unregister directly from the terminal.
- **Interactive Campus Cluster Map (`intra cluster`):** Responsive auto-fit desk grid showing active students in your campus clusters with desk IDs, logins, display names, session durations, live refresh (`r`), zoom modes (`z`), student detail cards (`Enter`), browser profile links (`o`), and `--plain` static output.
- **Group Project Peer Finder (`intra peers`):** Finds teammates in your campus who are registered for a group project and still searching or have an unlocked open team, sorts students currently seated in the cluster first, and lets you inspect profiles (`Enter`) or open them in Intra (`o`).
- **Student Search & 42 Norm (`intra search`, `intra user`, `intra norm`):** Look up peers by login prefix (globally or within your campus) and download/cache official 42 Norm PDFs and project subjects.
- **42 Cluster Friendly (No `sudo` Required):** Builds a static `CGO_ENABLED=0` binary installed into `~/.local/bin/intra`, enforces `1.5 req/s` rate limiting below Intra's `2 req/s` cap, caches responses in `~/.cache/42-cli/`, and stores OAuth2 tokens at `~/.config/42-cli/` with `0600` permissions.

## Installation (No `sudo` Required)

### Prebuilt Binary Installer (Recommended for 42 Clusters)

No Go toolchain or `sudo` required — downloads a small (~10 MB) static binary for Linux/macOS (`amd64`/`arm64`) with SHA256 verification and installs it to `~/.local/bin/intra`:

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Ensure `~/.local/bin` is in your `PATH` (for `~/.zshrc` or `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

### From Source

```bash
git clone https://github.com/emreakdik/42-cli.git
cd 42-cli
make install
```

This compiles a static binary and installs it to `~/.local/bin/intra` (override with `INSTALL_DIR=/custom/path make install`). If Go is not installed on your machine, `make install` automatically falls back to downloading the prebuilt release binary.

### With Go

```bash
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

Make sure `$(go env GOPATH)/bin` is in your `PATH`.

## Quick Start (42 Intra OAuth2 Setup)

1. Open [42 Intra OAuth Applications](https://profile.intra.42.fr/oauth/applications) and create an application.
2. Set the **Redirect URI** to `http://localhost:8080/callback`.
3. Log in from your terminal:

```bash
intra auth login
```

Enter your Client UID and Client Secret when prompted (they are saved locally with `0600` permissions). Your browser opens to authorize `public`, `projects`, and `profile` scopes.

> **Tip:** 42 Intra automatically rotates your application's **Client Secret** every month for security. If authentication or token refresh fails after a rotation, copy the new Client Secret from [42 Intra OAuth Applications](https://profile.intra.42.fr/oauth/applications) and re-run `intra auth login`.

Other auth commands:

```bash
intra auth status --verify   # Check saved config and verify active token
intra auth logout            # Remove saved tokens (--all also removes client config)
```

## Command Reference

### TUI Dashboard

```bash
intra                        # Launch full-screen TUI dashboard (in interactive TTY)
intra dashboard              # Explicit subcommand (aliases: ui, tui)
```

### Profile & Student Lookup

```bash
intra me                     # Show your profile, logtime, level bar, evals, and skills
intra user <login>           # Inspect another 42 student's profile
intra search <query>         # Search students by login prefix (-c campus, -l static list)
intra peers [project]        # Interactive teammate finder for campus group projects (--online, --solo-only, --plain)
```

### Projects & 42 Norm

```bash
intra project list           # List enrolled projects (--status active|finished, --all)
intra project next           # List projects available for your campus & Holy Graph ring
intra project info [slug]    # Show project description, XP, and Vogsphere repo details
intra project clone [slug]   # Clone your Vogsphere repo (-p prints URL only)
intra project register [slug]   # Register for a project in your ring (--open fallback)
intra project unregister [slug] # Unregister from an active project (-y skips prompt)
intra project retry [slug]   # Retry a finished project
intra project subject [slug] # Open or download the project subject PDF
intra project open [slug]    # Open the project page on 42 Intra
intra norm                   # Download and open the official 42 Norm PDF (--lang fr)
```

### Evaluations

```bash
intra eval list              # List upcoming peer evaluations
intra eval list --history    # List past evaluations with marks, flags, and comments
intra eval clone [id|name]   # Clone an upcoming evaluation's Vogsphere repository
```

### Evaluation Slots

```bash
intra slot                   # Launch interactive 7-day Visual Slot Scheduler
intra slot list              # List upcoming slots merged into blocks (--raw for 15m IDs)
intra slot available [proj]  # Check open evaluation slots for an active project
intra slot open 14:00-16:00  # Open a time window (auto-rolls to tomorrow if time passed)
intra slot open +1h 2h       # Open 2h starting 1h from now (aligned to 15m)
intra slot open tom 15:00-17:00 # Open slots tomorrow
intra slot close             # Open Visual Slot Scheduler focused on your existing slots
intra slot close 14:00-16:00 # Close free slots in a time range
intra slot close --all -y    # Close all unbooked future slots
```

### Campus Events

```bash
intra event list             # List upcoming events for your campus & cursus (--mine, --all)
intra event info [event]     # View event schedule, seats, location, and description
intra event register [event] # Register for an upcoming campus event
intra event unregister [event] # Cancel your event registration (-y skips prompt)
```

### Campus Cluster Map

```bash
intra cluster                # Launch interactive auto-fit cluster map (aliases: clusters, cl, map)
intra cluster <login>        # Highlight and jump directly to a seated student (--find)
intra cluster -c k1          # Focus or filter a specific cluster (e.g. k1, c2)
intra cluster --plain        # Print static terminal-fitted cluster boxes (--no-tui)
```

### Cache & Global Flags

```bash
intra cache clear            # Clear locally cached API responses (~/.cache/42-cli)
```

Global flags available on every command:
- `--no-cache` — Bypass local response cache
- `--json` — Output raw JSON where supported
- `--debug` — Include technical error details

## TUI Keyboard Shortcuts

| Key | Action |
| --- | --- |
| `1`–`4` / `Tab` / `←` `→` | Switch between Profile, Projects, Evals & Slots, Events |
| `↑` `↓` / `j` `k` | Move selection or scroll |
| `/` | Live search (Projects & Events tabs) |
| `f` | Cycle project filter (`All` / `Active` / `Finished`) |
| `h` | Toggle upcoming / past evaluations |
| `Enter` / `Space` | Register or unregister for selected event |
| `o` | Open active profile, project, or event in browser |
| `r` | Refresh current tab |
| `?` | Toggle keyboard shortcut help |
| `q` / `Ctrl+C` | Quit |

Inside the `intra slot` visual scheduler: `Space` toggles 15m, `1` toggles 1h, `2` toggles 2h, `←`/`→` switches days, `Enter`/`s` applies changes, `Esc`/`q` cancels.

## Related Projects

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — A practice shell designed to help you prepare better for 42 exams.

## Contributing

Contributions, bug reports, and translations are welcome. Feel free to open an issue or submit a pull request.

## Author

Created by **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## License

Copyright (c) 2026 Emre Akdik — All rights reserved. Personal, non-commercial use and Pull Requests to this repository are permitted; redistribution, rebranding, and commercial use are prohibited without written permission. See [LICENSE](LICENSE) for full details.
