**English** | [Türkçe](docs/i18n/README.tr.md) | [Français](docs/i18n/README.fr.md) | [Español](docs/i18n/README.es.md) | [Português](docs/i18n/README.pt.md)

# 42-cli

`42-cli` brings **42 School Intra** right into your terminal with the `intra` command. Whether you want to glance at your campus clusters, find teammates for your next group project, manage evaluation slots, or clone a Vogsphere repo, everything is a short command away — no browser tab juggling needed.

> *`42-cli` is an unofficial, student-made community project and is not affiliated with or maintained by 42 School.*

---

## Quick Start

### 1. Install (No `sudo` required)

Works out of the box on 42 cluster machines (Linux & macOS, `amd64`/`arm64`):

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Make sure `~/.local/bin` is in your `PATH` (in `~/.zshrc` or `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

<details>
<summary>Other install options (from source or with Go)</summary>

```bash
# From source
git clone https://github.com/emreakdik/42-cli.git && cd 42-cli && make install

# Or with Go
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

</details>

### 2. Sign In (One Click)

```bash
intra auth login
```

Your browser opens 42 Intra to approve access — no manual OAuth app setup needed. Your tokens stay safely on your machine (`0600` permissions).

> Prefer using your own 42 OAuth application? Run `intra auth login --custom` anytime.

---

## Highlights

- **Full-Screen TUI Dashboard (`intra`):** A clean 5-tab terminal workspace with your profile & ASCII logtime heatmap, projects, evaluations & slots, campus events, and a live cluster map.
- **Live Campus Cluster Map (`intra cluster`):** See who is seated where across your campus clusters. Automatically adapts to your terminal size, highlights your desk and searched peers, shows detail cards on `Enter`, and opens Intra profiles with `o`.
- **Campus Chat & Direct Messages (`intra chat`):** One opt-in room per campus, plus one-to-one messages and rooms for projects you are registered for, with block and report built in. Press `c` on a student in `intra cluster` or `intra peers` to message them; they receive it if they have joined the chat too. Press `p` in the peer finder to open the project's room. Campus room messages are deleted after 24 hours, project room and direct messages after 7 days. Nothing is end-to-end encrypted. Requires one-click login. If you use your own 42 application, switch with `intra auth login --one-click`.
- **Group Project Peer Finder (`intra peers`):** Looking for a teammate? Lists students in your campus who are registered for the same group project and still searching or have an unlocked open team — with students currently seated in the cluster right at the top. Press `Enter` to inspect a profile or `o` to open it in Intra.
- **Projects, Holy Graph & 42 Norm (`intra project`, `intra norm`):** Browse your active projects, see what is next in your Holy Graph ring (`42next` & `42cursus`), clone Vogsphere repos, read subjects, and open the official 42 Norm PDF.
- **Visual Slot Scheduler & Evaluations (`intra slot`, `intra eval`):** Open or close evaluation slots in an interactive 7-day grid — or use fast shortcuts like `intra slot open +1h 2h` — and clone peer evaluation repos in one step.
- **Campus Events & Student Lookup (`intra event`, `intra search`, `intra me`):** Browse and join campus events, check your profile, or search peers by login prefix.
- **Cluster-Friendly & Self-Updating (`intra update`, `intra lang`):** Single static binary, smart retries with a gentle loading indicator when Intra is slow, built-in SHA256-verified self-updates, and 5 display languages (`en`, `tr`, `fr`, `es`, `pt`).

---

## Command Reference

### Dashboard
```bash
intra                           # Launch the 5-tab interactive TUI dashboard
intra dashboard                 # Explicit command (aliases: ui, tui)
intra chat                      # Open your chats
intra chat <login>              # Message a student on your campus
intra chat -p minishell         # Open the room of a project you are registered for
```

### Campus Cluster Map
```bash
intra cluster                   # Open the responsive live cluster map (aliases: cl, map)
intra cluster <login>           # Highlight and jump directly to a seated student
intra cluster -c k1             # Focus or filter a specific cluster
intra cluster --plain           # Print a static cluster map without TUI
```

### Peer Finder (Group Projects)
```bash
intra peers                     # Auto-detect your active group project and find teammates
intra peers minishell           # Find campus teammates for a specific group project
intra peers minishell --online  # Show only candidates currently seated in the cluster
intra peers --solo-only         # Show only students who haven't created a team yet
intra peers --plain             # Print a static list instead of opening the interactive view
```
*(Also available as `intra project peers [project]` or `intra pf [project]`.)*

### Projects & 42 Norm
```bash
intra project list              # List your active and finished projects
intra project next              # Show projects available in your Holy Graph ring
intra project info [slug]       # View XP, description, objectives, and team repo
intra project clone [slug]      # Clone your Vogsphere repository (-p prints URL only)
intra project register [slug]   # Register for a project (or unregister / retry)
intra project subject [slug]    # Download and open the project subject PDF
intra norm                      # Download and open the official 42 Norm PDF (--lang fr)
```

### Evaluation Slots & Evaluations
```bash
intra slot                      # Open the interactive 7-day Visual Slot Scheduler
intra slot open +1h 2h          # Open 2h of slots starting 1h from now
intra slot open 14:00-16:00     # Open a time window (auto-rolls to tomorrow if passed)
intra slot close --all -y       # Close all unbooked upcoming slots
intra eval list                 # List upcoming evaluations (--history for past evals)
intra eval clone [id|name]      # Clone an upcoming peer evaluation repository
```

### Campus Events
```bash
intra event list                # List upcoming campus events (--mine, --all)
intra event register [event]    # Register for an upcoming campus event
intra event unregister [event]  # Cancel your event registration (-y skips prompt)
```

### Profile & Search
```bash
intra me                        # Show your profile, logtime, level, evals, and skills
intra user <login>              # Inspect another student's profile
intra search <query>            # Search students by login prefix (-c campus)
```

### Settings, Updates & Global Flags
```bash
intra update                    # Check for and install the latest release (--check, -y)
intra lang                      # Choose display language (en, tr, fr, es, pt)
intra auth status --verify      # Check saved session status
intra auth logout               # Sign out (--all also removes saved config)
intra cache clear               # Clear local API cache (~/.cache/42-cli)
```

Global flags available on every command: `--no-cache` · `--json` · `--debug`

---

## TUI Keyboard Shortcuts

| Key | Action |
| :--- | :--- |
| `Tab` / `1`–`5` | Switch between Profile, Projects, Evals & Slots, Events, Cluster |
| `↑` `↓` `←` `→` / `h` `j` `k` `l` | Navigate lists, scroll, or move across the cluster desk grid |
| `PgUp` / `PgDn` / `[` `]` | Switch sub-clusters on the Cluster tab |
| `z` / `+` `-` | Cycle cluster zoom density (`auto`, `normal`, `compact`, `mini`, `micro`) |
| `m` / `Home` | Jump to your own desk on the Cluster tab |
| `/` · `f` · `h` | Search (Projects/Events) · Filter projects · Toggle eval history |
| `Enter` | Inspect profile (Cluster/Peers) or join/leave selected event |
| `c` | Message the selected student (`intra cluster`, `intra peers`) |
| `Esc` | Chat: back to the list of chats, where typing finds a person or project. Unblocking and leaving are at the bottom |
| `↑` → `Enter` | Chat: select a message, then message its author, block, report, or delete your own. Write `@login` to mention someone |
| `o` | Open active profile, project, event, or student in your browser |
| `r` | Refresh current view |
| `?` · `q` | Toggle help · Quit |

---

## Contributing

Feedback, bug reports, ideas, and translations are always welcome — feel free to open an issue or pull request.

## Author

Created by **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## License

Copyright (c) 2026 Emre Akdik — All rights reserved. Personal, non-commercial use and Pull Requests to this repository are permitted; redistribution, rebranding, and commercial use are prohibited without written permission. See [LICENSE](LICENSE) for full details.
