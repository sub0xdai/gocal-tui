# Privacy Policy for gocal-tui

`gocal-tui` is a local-first terminal application that runs entirely on your own device.

## Data Access and Storage

When you optionally connect Google Calendar via `gocal auth`, `gocal-tui` requests access to your Google Calendar (`https://www.googleapis.com/auth/calendar`) solely to read, create, update, and delete your calendar events.

All data is stored locally on your machine:

- OAuth tokens are saved locally at `~/.config/gocal-tui/token.json` with `0600` permissions.
- Calendar and task data is cached locally in SQLite at `~/.local/share/gocal-tui/cache.db`.

## No Third-Party Servers or Telemetry

`gocal-tui` does not operate any backend servers, does not collect analytics or telemetry, and never transmits your calendar data or credentials to the author or any third party other than Google's official Calendar API.

## Revoking Access

You can disconnect your Google account at any time by revoking `gocal-tui` in your Google Account permissions (https://myaccount.google.com/permissions) and deleting `~/.config/gocal-tui/token.json` and `~/.local/share/gocal-tui/cache.db`.

## Contact

For questions or concerns, email support@gocal.dev or open an issue at https://github.com/sub0xdai/gocal-tui/issues.
