# Changelog

## 1.6

### New
- Console like a log: one line per command, marks on the scroll bar, tracks and filter, suggestions for commands, players and values, input as text or blocks (CMD-012 to CMD-015).
- New connections: Rust, DayZ, Arma 3, 7 Days to Die, Palworld over its REST API and Valheim with the mod ValheimRcon; server messages of Rust, DayZ and Arma 3 for admins (PROT-004, PROT-006, CAT-010).
- Player lists for more games, with the player ID where the game tells it; more profiles tested with real servers, picking players confirmed on Factorio and Minecraft (SRV-010, CAT-001).
- Backups page for the RCON admin: list with filter by kind, back up now, download, delete one or several; it says what a backup holds and where it is, the master key is never included (NFR-022). Health check in both images (NFR-020).
- On a phone: new start page, manage users and zones, view the topology, console with filter and tools (UI-012, UI-031).

### Changed
- Palworld: existing servers keep RCON, now "Palworld (RCON, deprecated)"; switching to the REST API is up to you. Settings, agents, manage servers, game profiles, command lists and backups are on the desktop only (PROT-006, UI-012).
- The server form warns for every unencrypted connection, asks for the password again after a change of protocol, and after a refused password on WebRCON, BattlEye and Telnet the panel waits 60 s (PROT-004, SRV-007).
- Player names that a command cannot take safely cannot be picked; the preview of a zone change says how many invitations it withdraws (SRV-010, ROLE-012).

### Fixed
- Commands to Palworld (RCON), Conan Exiles and Mordhau get their answers; Squad reports a wrong password as such. On Factorio a late answer no longer counts for the next command; the panel connects again instead (PROT-005).
- Command lists for servers without a server admin can be created; open pages follow the CPU, RAM and port switches also when switched back quickly; refused mail settings are in the audit; your profile says correctly who sees your picture (ROLE-014, UI-032, NFR-017, AUTH-009).

### Security
- Values are masked also in colored and multi-line logs; server messages are masked and never stored; password fields in Palworld answers are hidden; live data follows your current rights at once (UI-022, PROT-006, ROLE-011).
- Updated libraries in panel and agent, among them those for cryptography, WebSocket and the database, and a newer Go build image (SEC-013).

## 1.5

### New
- Interface, mails, error messages and notices in English, German, Polish, Czech, Slovak, Hungarian, French, Italian and Spanish; preset by the browser, then chosen under Your profile without a reload (NFR-007, NFR-023 to NFR-031).
- The topology shows CPU and RAM of every host, for the RCON admin also hosts without servers; needs an agent 1.5 (AGT-018, AGT-004).
- Load bars for CPU and RAM, orange only for a lasting load: 90 % for 10 minutes by default, both are settings (UI-030).
- The RCON admin can hide CPU, RAM and ports from server admins, in the interface and the API (UI-032).
- Every role sees the state of a server and since when, also for a stopped one (SRV-009, UI-006).

### Changed
- CPU of a server is the share of what it may use: its CPU limit, or all cores of the host. Values are lower than in 1.4, where 100 % was one core (UI-030).
- Server cards are grouped by zone instead of by host, with the server admins of a zone for admins (UI-021).
- One set of colors and sizes in both designs, the full name in the side bar, dates in the way of the language (UI-029, NFR-007).
- API: refusals carry `code` and `params`; a server has `state` and `state_since`; /areas names server admins to admins only (NFR-007, UI-006, UI-021).
- Image tags: X.Y.x, X.x and latest move with the final releases; X.Y and X.Y.Z stay (NFR-013).

### Security
- Updated base images (SEC-013).

## 1.4

### New
- Rights per server: server admins are set per server; servers with the same admins form an area, split into zones with an own say prefix; moderators and supporters get an assignment per zone; changes work at once (ROLE-001, ROLE-003, ROLE-004, ROLE-011 to ROLE-014, ROLE-019, CMD-020).
- Zones page: drag servers to server admins or between zones, with a preview of every effect before anything is saved (ROLE-012, ROLE-013, UI-026).
- One dialog Invite or assign; Existing user searches the accounts you may assign, also across areas, and an account you cannot see gets an invitation; it is answered under My profile, Assignments; invitations that wait for approval are released with Approve by a server admin of the area, never by their maker (ROLE-014 to ROLE-016, UI-027, UI-028).
- An account without assignment has no rights; a banner and mails name the day it is deleted (90 days by default); the list Unassigned shows them (ROLE-016, ROLE-017).
- Moderators and supporters have the tab Console: free input, but only commands of their own command list run; a refused command shows its reason (CMD-002, CMD-003).
- Overview is a start page per role: tiles, Needs attention, Latest messages, Your servers; mail server certificates: trust a public CA, an uploaded or fetched root CA, or pin the server's certificate; the test mail names the cause (UI-002, UI-003, UI-010, NFR-017).

### Changed
- Update from 1.3: server groups, user groups and the page Groups are gone; the first start rebuilds the rights into areas, zones and assignments once, after the backup, all or nothing; check the zones afterwards, see docs/user/roles.md, Updating from 1.3 (ROLE-018, UI-028).
- Only the RCON admin locks, deletes and resets accounts; server admins and moderators remove assignments in their zones; command lists belong to an area and have a field Area (ROLE-014, ROLE-016).
- Servers is now Consoles with the tabs Cards and Topology; Manage servers is under Administration; the menu entry Topology is gone; old addresses lead to the new pages (UI-010, UI-011, UI-028).
- One look across the interface: one page head, shared tables, fields and buttons, one date format, marked required fields, a brighter dark design; cards and topology show since when and the load; the topology stands top down with the servers below their host; on a phone pages fit without sideways scrolling and the topology is not shown (UI-001, UI-004, UI-006, UI-010, UI-012).
- My profile: first and last name apart; one block Account details saved together; you can change your own username, then wait `accounts.username_change_interval`; a new mail address counts after a button on a confirmation page that needs no sign-in (AUTH-009, AUTH-012).
- API: /server-groups and /user-groups are gone; new /areas, /zones, /server-admins, /assignments; first_name and last_name replace real_name; changes need If-Match, a stale version is 409 (AUTH-009, ROLE-011 to ROLE-019).

### Fixed
- Escape sequences of the terminal in log lines are removed before masking (UI-022).

### Security
- Every API request needs the header X-RCD-Request: 1, the WebSocket the own Origin; rights are read at every request and message, so a lost right works at once (SEC-014, ROLE-011).
- Images are pushed by digest, signed and verified before any tag; Go 1.27.5 and an update of golang.org/x/net (SEC-013).

## 1.3.1

Maintenance release for 1.3: security fixes in Go and the build tools. Please consider using the latest release.

### Security
- Go 1.27.5: panel and agent are built with the security fixes of the Go standard library (SEC-013).
- Build tools: golang.org/x/net 0.64.0; it is not part of the images (SEC-013).

## 1.3

### Changed
- Deleting a user deletes their user groups and command lists too; the dialog names them, the audit lists them (AUTH-002, ROLE-005).
- Two-factor sign-in for everyone (auth.totp_required) can be switched on only by an RCON admin with an own second factor; otherwise the panel refuses with a hint (AUTH-008).
- A container belongs to one server only; a second server on it is refused. Update note: migration 00024 releases double bindings; the oldest server keeps the container, the others lose agent and container, each with an audit entry and a log line db.migrate.binding_released (SRV-001).
- The functions of 1.2 can no longer be switched off; Settings has no group Features. API: the field features is gone from the settings and the session (ui.features), PATCH /settings refuses the keys features.<name>; stored values stay unused (NFR-019).
- The sign-in and profile field is called Username in the interface and the docs; the API field stays pseudonym (AUTH-009).
- A multi-server command answers in time: the first listed server is always tried, servers whose turn comes too late are skipped with reason time_budget and their own audit entry (CMD-010).
- API: PATCH /agents/{id} without display_name and a missing or null say_prefix are 400; scripts that leave them out must send them (UI-021, CMD-020).
- A profile with syntax.max_length 0, or a message_command render that does not fit its protocol, is refused; check own profiles with the profile check (CAT-005, CAT-006).
- Settings, Mail: a stored password that cannot be decrypted (for example, another master key) shows as such, with a hint to enter it again; API: password_state (NFR-017).

### Fixed
- Messages and comments: Load more goes on after a deleted item and is not offered after a last page of exactly 50; API: cursor and next_cursor, before and after are deprecated (MSG-001, MSG-003).
- A broken RCON connection redials at once, a profile change reconnects at once, and a reload no longer waits for running commands (PROT-001, PROT-003).
- A say prefix draft survives a change by someone else and shows the conflict (CMD-020).

### Security
- The built-in list blacks out the system log and the diagnostic export also while the masking is off; an entry about a server also uses that server's profile patterns; more secret forms are masked, domains and the mail server pseudonymized (UI-022, NFR-018).
- A read of the API that the browser marks as coming from another site is refused (403), so a link cannot start the diagnostic export (NFR-018).
- Scopes of the say prefix and of assignments are checked again inside the writing transaction, with rights read past the cache; the say of a list-bound role holds no separator (ROLE-003, ROLE-004, CMD-005, CMD-020).
- Foreign data (game version, agent and player names also in the command preview, container image, select options) shown only as text; the player pattern runs in the browser only without backtracking; refused system log reads and reads of others' messages are audited (SEC-006, CMD-004, UI-025, MSG-003).
- A new role or a lock of a moderator ends the sessions of their supporters; a setting that cannot be read keeps the protection on, with a log (ROLE-006, AUTH-006).

## 1.2

### New
- Messages in the panel as conversations, with comments and unread count (MSG-001 to MSG-003).
- System log page and a diagnostic export as ZIP for the RCON admin, blacked out (UI-025, NFR-018).
- Secrets masked in container logs; the RCON admin adds own texts (UI-022).
- say with the sender's name and a prefix per server group (CMD-020).
- Game profile browser with list and details, command palette, Minecraft color codes as styles (UI-020, CMD-016, CMD-017).
- Overview grouped by host, server number, Docker host for the RCON admin, Save as New, two-part log filter (UI-021, UI-018, AGT-014, UI-017, UI-019).
- About with tabs, version line and the full third-party list for Go and UI; versions and licenses in the images (UI-024, AGT-016, NFR-021).
- Container health (healthy, starting, unhealthy) when a container has a healthcheck; paused, restarting and dead shown by name (UI-021, UI-011).

### Changed
- The new functions are on; the RCON admin can switch each off under Settings, Features (NFR-019).
- Sage accent and corner frames; Servers has the tabs Cards and Manage servers and server groups, the old entry under Administration is gone and its address leads there; topology as a tree panel → host → server (UI-021, UI-011, UI-010).
- Settings in groups with Advanced, dense tables from 1024 px, open invitations in the user list with Withdraw (UI-014, UI-007, UI-008).
- A say on Minecraft goes out as tellraw with the sender (CMD-020).
- Update the panel before the agents; agents 1.1 keep working, Docker host, agent log and container health need agent 1.2 (AGT-013, AGT-014, UI-025).

### Fixed
- The password change comes before the setup of the second factor (AUTH-010).
- Logo with enough contrast in the light design (UI-023).

### Security
- An unreadable security setting no longer opens the protection: the two-factor duty and limits keep their last or default value (AUTH-008).
- Scope and grant targets are checked in the same transaction as the write (ROLE-003, ROLE-004).
- Game ports in the profile list only for admins (UI-005).
- Updated dependencies.

## 1.1

### New
- Two-factor sign-in (TOTP) with recovery by mail; mail over SMTP (AUTH-008, NFR-017).
- Command templates and one command to several servers at once (CMD-008, CMD-010).
- Several game profiles per server, the top one wins; profiles are generic or specific (SRV-008, CAT-007).
- Game servers with an HTTPS API, first Satisfactory, with certificate pinning (PROT-003).
- Game version, volume sizes, ports and volumes on cards and server page; topology page (AGT-006, AGT-007, UI-005, UI-010).
- History and live console visible by role (ROLE-009).
- 29 more shipped game profiles.

### Changed
- API: `profile_id` is replaced by the list `profile_ids`; scripts must change (SRV-008).
- Profiles using the new fields (`kind`, `ports.steam_connect`, `researched_version`, `sources`, `status`) fail the profile check of panel 1.0.
- Update the panel before the agents; agents 1.x keep working (AGT-013).
- Server admins see game ports only; host, RCON port and Steam link are for the RCON admin (UI-005).
- Deleting a server or group also removes the assignments that name it.

### Fixed
- Factorio answers commands; answers over 64 KiB no longer shift later answers.
- Second-factor code and sign-in in one step; a sign-in ends the session sent along.
- Theme switch, server status after an agent restart, leaving a page while saving.

### Security
- Go 1.27.4 (net/http fix); rate limits per IPv6 /64 with an overflow limit; stricter profile check; wrappers also refused with a namespace prefix.

## 1.0

First release.

Coming from a test version: the container label is now `rconductor.manage=true`. Containers that only have the old label `rcon.manage=true` are no longer managed, so change the label before you update.

- Local users with roles (RCON admin, server admin, moderator, supporter), groups, invitations and an emergency admin.
- Game servers over Source RCON, game profiles with a command catalog, command lists per moderator group.
- Console for admins, command page with fields for moderators and supporters, history, audit log.
- Host agent for Docker: status, metrics, logs, start, stop and restart of labeled containers, paired with pinned keys.
- Web interface in dark and light design, also on a phone.
- Signed images for amd64 and arm64 on ghcr.io and Docker Hub, with SBOM.
- `profile check` in the panel image checks your own game profiles before you add them.

### Known issues

- Undo of assignments and of mass actions compares first and writes afterwards: a change by a second admin in between can be overwritten. See #8.
- The player list is cut at about 230 Minecraft names.
- A change refused because the session has ended shows an error instead of the sign-in page; reload the page to sign in again.
- A custom game profile near the size limit that repeats large parts through aliases, or that has very many unknown keys, can take about a second and more than 100 MB to import.
