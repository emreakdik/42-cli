**English** | [Türkçe](docs/i18n/README.tr.md) | [Français](docs/i18n/README.fr.md) | [Español](docs/i18n/README.es.md) | [Português](docs/i18n/README.pt.md)

# 42-cli

`42-cli` brings **42 School Intra** to your terminal through the `intra` command. Inspired by `gh`, it pairs fast CLI commands with an interactive ASCII/TUI dashboard so you can manage projects, repositories, evaluations, and profile info without waiting on the browser.

> **Status:** Work in progress — early development.

## Planned Features

- **Interactive ASCII/TUI Dashboard:** View your Intra profile, level, skills, wallet, evaluation points, campus location, and logtime stats in one terminal view.
- **Project Management:** List your projects, check available registrations, register, unregister, retry projects, and clone Vogsphere repositories.
- **Documentation Access:** Download or open project subject PDFs and the 42 Norm PDF directly from the CLI.
- **Evaluations & Slots:** Inspect upcoming evaluations, clone repositories to evaluate, and list, create, or delete evaluation slots.
- **Campus Events:** Browse upcoming campus events and register or unregister from the terminal.

## Planned Usage

```bash
intra                         # Launch interactive TUI dashboard
intra auth login              # Authenticate with 42 Intra (OAuth2)
intra me                      # View your profile summary
intra project list            # List your projects and statuses
intra project register libft  # Register for a project
intra project clone libft     # Clone your Vogsphere repository
intra project subject libft   # Fetch the project subject PDF
intra norm                    # Open the 42 Norm PDF
intra eval list               # Show upcoming evaluations
intra slot list               # Manage evaluation slots
```

## Related Projects

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — A practice shell designed to help you prepare better for 42 exams.

## Contributing

Contributions, bug reports, and translations are welcome. Feel free to open an issue or submit a pull request.

## Author

Created by **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## License

Copyright (c) 2026 Emre Akdik — All rights reserved. Personal, non-commercial use and Pull Requests to this repository are permitted; redistribution, rebranding, and commercial use are prohibited without written permission. See [LICENSE](LICENSE) for full details.
