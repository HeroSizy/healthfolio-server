# Changelog

Releases happen on their own: bump `version` in mygo.json, add its section here, push to
main. The desktop app shows the section of a new version in its update window.

## Unreleased

The overview leads with your checkups instead of sync statistics.

- First, what the latest checkup found outside its reference range: the item, its value,
  the range, and whether it is high or low. Then the latest reports with how many items are
  out of range, and a few items as small lines from checkup to checkup, the ones out of
  range first.
- Click an item to see it across all your checkups: a line with the reference range behind
  it, and every result with the report it came from.
- Syncing is one line at the top: up to date, or what is in the way (a phone that stays
  away, a sync that failed, no phone paired). The phones, the records per day and the
  storage are further down the page, as before; the four number tiles are gone.
- With no checkups yet, the overview and the Checkups page say how reports get here (import
  them in the iPhone app, then sync), with a button to pair when no iPhone is paired. The
  health data from the iPhone shows right under that.

Easier first days: pairing, staying on, and connecting an AI assistant say what is wrong
instead of failing quietly.

- Start at login: a switch in Settings, and offered on the last step of the first-launch
  guide. A login launch stays in the menu bar or tray without opening the window.
- The overview lists each paired iPhone with its last contact, and says so, with the usual
  causes, when one has not synced for 3 days.
- Pairing: after 20 seconds without a phone the page lists what to check; it shows the last
  attempt that was turned away and why; when the computer has several addresses you can pick
  the one in the QR code (home network before VPN); and it says where to get the iPhone app.
- AI Assistants: pick your assistant and see only its steps, the simplest first. "Add to
  Claude Desktop" writes the configuration for you (with a backup). One token per assistant
  instead of a new one per click, and every connection shows when it was last used.
- Common errors (port in use, folder not writable, database busy, disk full) are explained in
  plain words with what to do next.
- Changing the data folder offers to move the data there: it is copied and checked before
  the switch, and the old folder is left alone.
- English data type names are plain words ("Active Energy", not "ActiveEnergyBurned").
- README: a three-step quick start at the top; Docker first run (pairing from the terminal,
  the dashboard password, folder ownership) and the full MCP tool list.

Family: one server keeps the health data of several people, each in a database of their
own.

- Every person has their own database and folders. What was there before is the owner's
  (`health.db` stays where it is); everyone else is under `people/<n>/`.
- A phone pairs for a person (the app sends the person's id) and sends that person's
  data. The owner's phone can manage the whole family; other phones see only their own
  person, unless the dashboard's "Manages family" switch is on.
- The dashboard shows one person at a time, with a bar of names to switch, and a card
  for each person on the overview: their records, checkups, what the last checkup
  flagged, and their last sync. A person can be merged into another, and a device moved
  to another person.
- AI assistants get `list_people` and a `person` argument on every tool; `query_sql`
  reads one person's database. A token made for one person sees only them.
- A family phone can hand a profile over to the person's own phone with a one-time code
  (7 days); the phone's own profile is then merged into it.
- The app's API for people is in [docs/people-api.md](docs/people-api.md).

Security:

- An AI assistant's own SQL (`query_sql`) could read the raw pages of the database file
  through SQLite's built-in `sqlite_dbpage` table, and with them what the server keeps
  for itself: device names, the hashes of their tokens, addresses, and the names of the
  family. It now reads from a fixed list only: `records`, `checkup`, `reports`,
  `sync_log`, `daily` and the `v_*` views, plus the table definitions. Everything else is
  refused, whatever it is called. If you gave an AI token to a service you do not trust
  with that, make a new token and revoke the old one.
- An AI token made for one person could read the whole family's sync history (names,
  device names, data types) with `query_sql`. It now gets that person's rows only. For
  such a token, write `sync_log`, not `main.sync_log`. Tokens that see everyone are
  unchanged.
- An iPhone you revoked that pairs again no longer gets "Can manage the family" back by
  itself. It keeps its person and its data; turn the switch on again in the dashboard if
  you want it to manage the family. This also applies when you revoke and pair your own
  phone again.
- The settings an iPhone backs up never hold keys or passwords. Before, a setting with a
  secret-looking name was dropped only when its value was text; now it is dropped
  whatever the value is (a list, a number, a group of settings). Token counts such as
  `maxTokens` are kept.
- Device and person names lose every invisible character before they are shown in the
  "Allow this iPhone?" dialog and the dashboard, not only the most common ones. Family
  and profession emoji in a name now stay in one piece.

## 0.1.0

The first 0.1 release: one Go window for the desktop app and the web dashboard, with
checkups, their originals, pairing and AI assistant setup all inside it.

- Checkups open right in the window, in the app and in the browser: the items on one side,
  the page of the original PDF or photo on the other. Click an item and its page comes up
  with the item framed. You can also page through the original. Nothing opens in a
  browser any more.
- The server draws PDF pages itself, with PDFium compiled to WebAssembly: no other program
  needed, the same on macOS, Windows, Linux and in Docker. It starts when a page is first
  asked for and stops again after a minute without any.
- A click anywhere on a report's row opens it.

## 0.0.18

- The web dashboard is now the app's own window, written in Go and running in the browser
  (about 5 MB the first time, cached after that). On a phone the pages become tabs along
  the top. The previous HTML dashboard stays at `/lite/`.
- AI assistants' `query_sql` reads only the health tables and views (not the paired
  devices or the server's settings), and every AI query stops after 15 seconds.
- The web dashboard is hardened: a content security policy, and the PDF viewer checks its
  files and no longer runs code from fonts in a PDF (CVE-2024-4367).
- A device's name in the "allow pairing?" dialog can no longer add fake lines.
- With the window open, the overview no longer counts every record every 5 seconds: it
  uses about no CPU between syncs.
- A sync arriving makes the status light glow once and says how many records came; a phone
  that pairs gets a check mark; pages fade in; the pairing code shows the time it has left.
- The Bonjour advertisement stops with the server even if it is killed outright, so the
  iPhone no longer finds servers that have gone.

## 0.0.17

- The icon gets a small server badge, so the computer's app is easy to tell from the
  iPhone app in the Dock.

## 0.0.16

- The data folder and the health database are readable by your user only. Older versions
  left them readable by other users of the computer.
- The web dashboard stops taking passwords from an address after 10 wrong ones in 15
  minutes, so a weak password can't be guessed by trying many.
- When the window is narrow, the four numbers on the overview wrap into two rows instead
  of being cut short.
- The sync history shows the server's own messages in Chinese too, and «Rejected» covers
  wrong passwords as well as wrong tokens.

## 0.0.15

- HealthSync is now **Healthfolio**, with a new icon, to match the iPhone app (健康册). Your
  data, pairing, settings and AI assistant setups stay as they are: the data folder, the
  `healthsync-server` command and its Docker image keep their names.
- The project moved to github.com/HeroSizy/healthfolio-server; the old address redirects.

## 0.0.14

- The macOS app is signed with a Developer ID and notarized by Apple: it opens with a
  double-click, without right-click › Open or a trip to Privacy & Security.

## 0.0.13

- Checkup reports keep every item when a report prints the same name twice (for example
  white blood cells in the blood count and in the urine test). Before, the second one
  replaced the first. Items lost this way come back by themselves from the report's
  `report.json` the first time this version starts.
- Checkup originals are found again after the data folder was moved or copied to another
  computer.
- The dashboard opens without a password only for a browser on this computer that goes
  straight to `127.0.0.1` or `localhost`. Requests that come through a reverse proxy or a
  tunnel on the same computer, or from a web page that points its own name at 127.0.0.1,
  now need the password like any other computer, and never see the shared token.
- Saving the settings in the desktop app no longer leaves a database connection open each
  time, and the menu bar menu can't crash while the server restarts.

## 0.0.12

- AI assistant setup: VS Code gets its own snippet (it uses "servers", not "mcpServers"),
  and the Claude Desktop snippet passes the token through an environment variable, as
  mcp-remote advises, so it can't be split at the space.

## 0.0.11

- A paired iPhone can read its checkup reports back (the report and every original file),
  so the app can restore them from this server after a reinstall or on a new phone.

## 0.0.10

- Checkup reports keep everything the app sends: where each item is in the original, the
  name as printed, the title and the list of originals. Every original file is kept (a
  report can have several), checked against its SHA-256.
- In the dashboard, click a checkup to see its items, and click an item to see it framed
  on its page of the original PDF or photo. In the app, Checkups › Items opens it.
- AI assistants (MCP) can now also list the checkup reports, read their original files,
  see where each item is printed, and read the iPhone app's AI conversations and settings.

## 0.0.9

- The health database is about a quarter smaller: an index that repeated another one is
  gone, the database is compacted once in the background after the update (a few
  seconds), and its write-ahead log no longer stays as big as the largest sync made it.

## 0.0.8

- The overview of the app and of the dashboard shows how much room the data takes: in all
  and by kind (health database, checkups, AI chat backups, app settings backups, CSV
  files, other), with how much the disk has left.

## 0.0.7

- Deleting a conversation in the iPhone app also deletes its backup on this computer
  (`DELETE /backup/chats/{id}`, `POST /backup/chats/delete`; `/health` lists
  `chats_delete`).

## 0.0.6

- The first launch walks you through setting up: what HealthSync does, the computer's
  name and data folder, pairing your iPhone with a QR code, and where things are. It shows
  only on a computer with no paired device and no data, and you can skip it.

## 0.0.5

- Pairing without a code now takes two steps and shows a 4-digit confirmation code on the
  phone and in the Allow dialog, so you can tell your phone's request from someone else's.
  The phone can cancel a request, and the dialog then closes. Each address can ask 6 times
  in 10 minutes.
- Pairing the same phone again updates its entry instead of adding another one.
- The phone can check that its token still works, and learns whether it was revoked.
- The iPhone app can back up its AI conversations and its settings (never keys or
  passwords) to this computer, in the `chats` and `settings` folders of the data folder.
- Tokens for AI assistants are read-only: they can read health data through MCP, but
  cannot send data or make other tokens. Tokens made before 0.0.5 keep working as before;
  make a new one to get a read-only token.
- The dashboard needs a password when it is opened from another computer. On the
  computer running HealthSync it opens without one. The shared token is shown only there.
- When a new version is out, the bottom left of the window says so. The HealthSync menu in
  the menu bar has Check for Updates….
- The app no longer keeps a CPU core busy while it runs.
- A slow Tailscale no longer slows down replies: its address is looked up in the background.
- The overview chart counts records by the day they were taken, not the day they arrived.
- A sync sent in many batches is one row in the sync history, not dozens.
- A checkup whose files could not be saved in the database fails, so the app sends it again.

## 0.0.4

- Fix: pairing was refused as "not from the local network" when the iPhone reached the
  computer through its link-local IPv6 address (what a `.local` name often resolves to,
  like `fe80::…%en0`). IPv6 with a zone and IPv4-mapped IPv6 addresses now count as local.
  The dashboard's "local network only" setting uses the same check.

## 0.0.3

- Pairing without a code no longer fails at once when the Allow dialog cannot be shown (a
  Mac mini without a screen, or a locked screen). The request waits, and you can allow it
  in the app window or the dashboard, or pair with the 6-digit code.
- Pairing errors carry a reason code, so the iPhone app shows a clear message in your
  language. A refused pairing is now in the history, with the address it came from.
- A checkup report that is sent again replaces its items instead of leaving old rows.

## 0.0.2

- Turn AI assistant access (MCP) on or off in the app or the dashboard. The change applies
  at once.
- MCP prompts: weekly review, checkup review, sleep analysis, compare two periods.
- MCP resources: database schema, data types, latest checkup, last 7 days, daily values.
- A HealthSync skill for AI assistants, at `/skill.md`, with an install command in the app.
- The stdio MCP config uses the app itself, and reads the data folder from Settings.
- Rename paired devices. The token stays the same.
- Tailscale: the server sends its Tailscale address to the app and in the QR code, so the
  iPhone can sync away from home.
- Fix: old Bonjour adverts no longer stay after the app quits.
- Settings is at the bottom of the sidebar.
- Linux: the default data folder is now `~/.local/share/healthsync`.
- READMEs in English and Simplified Chinese.

## 0.0.1

First release.

- Receives Apple Health data from the HealthSync iPhone app over the local network, into
  SQLite: the pipe format, JSON, JSON Lines with uuid, source, device, time zone and
  metadata, deletions, and CSV.
- Desktop app for macOS, Windows and Linux: a menu bar icon and a native window with an
  overview, sync history, QR pairing and devices, AI assistant (MCP) setup, checkups and
  settings, including where data is stored.
- Headless server and Docker image with a web dashboard.
- Read-only MCP server for AI assistants, over HTTP and stdio.
- Updates itself, with signed updates.
- Sends crash reports (errors and versions, never health data); turn them off in Settings
  or with `HEALTHSYNC_NO_TELEMETRY=1`.
