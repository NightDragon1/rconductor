# Interface

> **Version:** applies to RCONductor 1.6. Parts marked (new in 1.6) or (changed in 1.6)
> differ from 1.5, parts marked (new in 1.5) or (changed in 1.5) differ from 1.4, parts marked (new in 1.4) or (changed in 1.4) differ from 1.3,
> parts marked (changed in 1.3) differ from 1.2, parts marked (new in 1.2) are not in 1.1, parts marked (new in 1.1) are not in 1.0.

The interface comes in several languages (changed in 1.5, see [Languages](#languages-new-in-15))
and in a dark design (default) and a light one.
Entries you may not use are hidden, not greyed out. (new in 1.2) Below the heading
of every page one grey line says what the page is for.

The words keep one meaning: a host is a machine, a server is a game server, (changed
in 1.4) an area is all servers with the same server admins, and a zone is a named part
of an area.

## Navigation

| Entry | RCON admin | Server admin | Moderator | Supporter |
| --- | --- | --- | --- | --- |
| Overview | yes | yes | yes | yes |
| Consoles, tab Cards (changed in 1.4) | all | in scope | own | own |
| Consoles, tab Topology (new in 1.1, moved in 1.4) | yes | in scope, hosts without agent details | – | – |
| Audit | yes | in scope | – | – |
| Game profiles (new in 1.2) | yes | yes | yes | yes |
| Messages (new in 1.2) | yes | yes | yes | yes |
| Users | yes | moderators, supporters | supporters, if released | – |
| Manage servers (new in 1.2, moved in 1.4) | yes | read-only, in scope; game profiles of a server | – | – |
| Zones (new in 1.4) | yes, with the tab Server admins | zones of his areas | – | – |
| Command lists | yes | of his areas | – | – |
| Agents | yes | – | – | – |
| Settings | yes | – | – | – |
| Backups (new in 1.6) | yes | – | – | – |
| System log (new in 1.2) | yes | – | – | – |

(changed in 1.5) The head of the side bar shows the full name "ShadowGhost.NET RCONductor".

(changed in 1.4) The page Groups is gone; the role columns mean the role on a
server, see [roles](roles.md).

Your own profile is at the bottom of the side bar, see
[Your profile](#your-profile-changed-in-15).
(new in 1.2) About, also in the side bar, has two tabs: About with version, commit,
build date and the paired agents, and Third-party with the full list of the Go and
UI components and their licenses.

## Two-factor sign-in (new in 1.1)

In your profile you can switch on two-factor sign-in: confirm with your password,
scan the QR code with an authenticator app (or type in the secret) and enter the
first code. From then on signing in needs the password and a code. Switching it
off and changing the address for recovery need your password and a code.

If you lose your authenticator app, use "Lost your authenticator app?" at
sign-in: a link goes to the address in your profile, if one is on file. The link
holds once and for a short time; with your password it resets two-factor sign-in
and ends all your sessions. Without an address, whoever manages your account
resets it in the user administration. The RCON admin can require two-factor
sign-in for everyone (setting `auth.totp_required`); who has none yet must set it
up before anything else. (changed in 1.3) The RCON admin sets up his own first;
before that, switching it on is refused with a hint.

## Dates and required fields (changed in 1.4)

Dates and times look the same everywhere: "15 Dec 2026, 19:25" (24 hours, with the
year), written the way of your language (changed in 1.5). The audit and the system log
show "2026-12-15 19:25:07" in every language. Console lines show the time only.
Required fields in every form have a red \*
and the form shows the legend "\* required".

## Your profile (changed in 1.5)

The tabs are Profile and Assignments, plus the second factor. Pages with tabs show the
title, one line of subtitle (long text is shortened; hover for the full text) and
below it the tab bar, always at the same height. Servers and a server use the same layout.

**Profile** has the card **Account details**: "Others see your username. Your
picture is also shown to the RCON admin, to those who manage you and to server admins
choosing a user. Name, email and contacts only to those who manage you." It holds the picture (**Change
picture**), **Username**\* (after a change it stays locked for 14 days; meanwhile the hint "You can change it once every 14 days. Next change: <date>" names the date),
**First name**, **Last name**, **Email address**\* ("For notifications and to recover
your account."), (new in 1.5) **Language** and **Contacts** (**Add contact**). Required
fields carry a red \*
and the form shows "\* required" at the bottom. Nothing is saved at once. At the
bottom "<n> unsaved changes" shows how many changes are open; **Discard** drops them,
**Save changes** saves them all or none. The password has its own card. Users shows
first and last name too, and its search finds both.

- A password dialog, **Confirm with your password**, opens only when a change needs it:
  a new or removed email address, and switching two-factor sign-in on or off (then also
  with a code from your authenticator app). The other changes are saved with it. A wrong
  password, a wrong or used code, or too many attempts is named in the dialog.
- Your own **Username** can be changed. The same rules as for a new account apply.
  Your sessions stay. After saving, the next change is possible only after
  `accounts.username_change_interval` (14 days by default, at least 24 hours); the
  page names the day. The RCON admin can still rename accounts.
- The **Address for recovery** is gone: the recovery link goes to your email address.
- With a mail server, a new email address is used only after you confirm it, see
  [roles](roles.md#changing-your-e-mail-address-changed-in-14). Until then the
  block shows **Pending confirmation** with **Resend link** and **Cancel change**.

**Assignments** lists your assignments, server admin roles and open invitations,
with Leave, Accept and Decline.

### Confirmation page (new in 1.4)

The link in the mail opens a page that needs no sign-in, so it also works in another
browser or on a phone. It names the account and the day until which the link is valid;
opening it changes nothing. Only the button **I confirm this email address is
correct** does, so a mail scanner that opens links cannot confirm for you. The page then
shows that the address is confirmed, or that the link cannot be used any more: it
expired, was used already, or a newer link replaced it.

## Overview (changed in 1.4)

Overview is the start page and differs by role. Tiles count your servers and, for
admins, the online agents; **Waiting for you** counts what you may approve (never your
own) and **Unread messages** your news. **Needs attention** lists server errors with
reason and time, approvals waiting for you and your own open email confirmation, and
for the RCON admin disconnected agents and locked users. **Latest messages** shows the
last three. **Your servers** shows up to eight with their status and a link to all
consoles. The health overview is gone; its hints are in Needs attention.

## Consoles (new in 1.2, renamed in 1.4)

(changed in 1.4) The menu entry Servers is now **Consoles**, at `/consoles`; it has the
tabs **Cards** and **Topology**, and a role that sees only one tab gets no bar. A server
page is `/consoles/<server>/<tab>`. The old addresses `/servers…` and `/topology` lead
to the new ones.

(changed in 1.5) Cards shows every server you may see as a card, grouped by zone, with
a search by name. A zone's head shows its name, the number of servers, how many are
running, stopped or in error and, for admins, the names of its server admins. Zones are
sorted by name; **Unassigned** comes last and only if it has servers. Two zones with the
same name stay apart, and zones cannot be folded away.

A card has the name in monospace, the status, load and players, (new in 1.1) the game
version and, for admins, the game ports; (new in 1.2) a container with a healthcheck shows
healthy, starting or unhealthy instead of running, and paused, restarting and dead by
name. (changed in 1.5) The status shows as a short colored line on the left edge and
colored text "<Status> · since <date>", see [Status and "since"](#status-and-since-new-in-15).
CPU and RAM show with small icons and load bars, for the RCON admin and the server admin
only, see [CPU and RAM](#cpu-and-ram-new-in-15).

### Manage servers (new in 1.2, moved in 1.4)

(changed in 1.4) **Manage servers** is under Administration, directly above Zones, at
`/admin/servers`. For the RCON admin and the server admin it is where servers are
created and edited; the server admin only reads it, apart from the game profiles of a
server. A new server starts in the zone Unassigned of its area; zones
are under [Zones](#zones-new-in-14). Server groups are gone. It replaces the entry
Servers and groups under Administration; its old address leads here.

### Topology (new in 1.1)

(changed in 1.4) The menu entry Topology is gone; the topology is the tab Topology of
Consoles, and the old address leads there. (changed in 1.4) The panel with its version is at the top. Below it the
hosts stand in one row, centered; with many hosts they sit closer and the row scrolls
sideways. The servers of a host hang vertically under it. Servers without an agent form
a column of their own at the end. The layout is fixed; nothing can be dragged. It
follows status changes live. A host shows its display name, or "Host 1", "Host 2" and so
on without one. (changed in 1.5) A host box shows the state of its agent, the number of
servers and the [load of the host](#load-of-the-host-new-in-15); a server box shows name,
status, "since" and load. The RCON admin also sees the agent version, the warning "Agent
older than panel" if it applies, and hosts without any server; a host opens its agent.
The server admin sees the hosts of his servers, without agent details.

## Player lists (changed in 1.6)

For many games the panel now reads the list of players online, see
[Supported games](https://github.com/NightDragon1/rconductor/wiki/Supported-games). If
the game tells an ID, the lists show it behind the name, so two players with the same
name stay apart. Picking a player puts the name or the ID into the command, whatever
the game's kick and ban commands take. If the answer of the game cannot be read, the
list counts as unknown, not as empty.

A name that a command cannot take safely is shown but cannot be picked: one with a
separator such as `;`, a quote, a backslash or characters that are not shown, and in
Project Zomboid and Factorio also one with a space. Type such a command yourself, or use
an ID where the game has a command for it.

Picking players is confirmed with real players on Factorio and Minecraft. The other
profiles tested for 1.6 ran on servers without players, so their player lists are not yet
confirmed with real players.

## Server connection (new in 1.6)

The server form follows the protocol of the game profile: it asks for the **RCON
password**, the **Admin password** (Palworld REST API) or the API token with its
certificate (Satisfactory). For every connection that is not encrypted, which is all
but the Satisfactory HTTPS API, a note says so below the password; see
[Connections to game servers](technical.md#connections-to-game-servers-new-in-16).

If you choose a game profile with another protocol, or another kind of HTTP API
(Palworld or Satisfactory), enter the password again: **Test connection** and saving do
not use the stored one.

## Backups (new in 1.6)

**Backups** under Administration, for the RCON admin and on the desktop, lists the
copies of the panel database with time, kind (Automatic, Manual, Before update) and
size. **Back up now** writes one at once; only one backup runs at a time. The symbols in
a row download the file or delete it after a question. Manual backups stay until you
delete them. Creating, downloading and deleting are in the audit, and work only if the
audit entry can be written.

The buttons above the table show one kind only, each with its number of backups. To
delete several, tick them, or tick the box in the head for all rows shown, and press
**Delete**. One question names the number and the kinds. The backups are deleted one
after another, each with its own audit entry; if one fails, the others go on, and the
page says which one is left and why. Choosing another kind drops the selection.

| | |
|---|---|
| Included | the whole database: users, servers, zones, rights, command lists, settings and the audit log, also password hashes, so keep downloaded files safe |
| Not included | `/secrets` (master key and keys of the agent port), your own game profiles from `/data/profiles`, the saves of the game servers |
| Location | in the container under `/backups`, normally the volume `backups`; `RCD_BACKUP_DIR` changes it |

The backups are on the same host as the panel, so keep a copy elsewhere too. Back up
`/secrets/master.key` separately, else the RCON passwords have to be entered again after
a restore. Restoring is not done in the panel, see
[Restoring a backup](installation.md#restoring-a-backup).

## Ports and volumes (new in 1.1)

The server admin sees the game ports of his servers, the RCON admin also the RCON
port and every other published port of the container. A port that is not
published on the host is marked so. If the game profile sets `ports.steam_connect:
true`, a published game port gets a Connect link (`steam://connect/<host>:<port>`,
with the server's host); as it shows the host, only the RCON admin sees it.
Volumes show with name and, once the agent has measured
it, their size and when it was measured.

## Server page

The head shows status, players, for admins CPU and RAM (without bars or warning color),
and Start, Stop and Restart. Without an agent
only a restart over the stop command is offered. It restarts the server only if a
restart mechanism is in place, such as Docker `restart: unless-stopped`.

| Tab | For | Content |
| --- | --- | --- |
| Overview | all | status and players, for admins load; (new in 1.1) game version, for admins ports and volumes with their size and its age |
| Console | all | admins: free input, see [Console](#console-changed-in-16); (new in 1.1) templates, one command to several servers. Moderators and supporters: see [Console of moderators and supporters](#console-of-moderators-and-supporters-changed-in-14) |
| Logs | admins | container logs over the agent, only while the view is open |
| History | all | past commands by role (see [roles](roles.md#who-sees-what)); (new in 1.1) moderators and supporters also see those of the others on their servers, a switch shows only your own |

### Console (changed in 1.6)

The console reads like a log: one line per command with the time, a symbol and the
text. Your own commands, commands of others (with their name), log lines and server
messages have different symbols and colors. A one-line answer follows the command after
an arrow, a longer one stands below it, and a failed one is red. Hover over the symbol
for date, user and role. The button at the end of the line copies the command with its
answer. The narrow bar on the right marks your commands and errors; click a mark to
jump there.

**Tracks and filter.** Switch **Own commands**, **Others' commands**, **Logs** (servers
with an agent) and **Server messages** on and off, and type into the filter to show
only matching lines.

**Server messages** (new in 1.6). Rust, DayZ and Arma 3 send messages nobody asked
for, such as chat or joins. The server admin and the RCON admin see them in the
console. They are masked like container logs and not stored: a newly opened page starts
empty. Very long lines are cut, and if messages arrive faster than the panel passes
them on, a mark says how many were left out.

**Input** (changed in 1.6). Switch between two kinds, the choice is kept per browser:

- **Text** (default): as you type, the list above the input suggests commands, online
  players (by name or ID) and fixed values. Tab or a click takes a suggestion, the arrow
  keys choose in the list, and Escape closes it. With the list closed, Up recalls your
  earlier commands. Grey text behind the input names what is still missing, optional
  parameters in brackets.
- **Blocks** (new in 1.6, desktop only): the command and each parameter are a block.
  Click a block to change only that one; **+ name** adds an optional parameter. **Send**
  stays disabled until the required values are there. A parameter with fixed values
  takes only one of them. When you change the command, values of matching parameters are
  taken over; the first Enter then shows the whole command, the next one sends it.

**Picking players.** Players are offered only from a current list. When a command asks
for one, the panel loads the list again; while the list is out of date, nobody is
offered. In games that give players a number (DayZ, Arma 3), a number can be up to 60
seconds old and then belong to someone else. If the panel sees that a number you chose
has changed hands, it takes it out so you can choose again.

Both kinds send the same text, and the panel checks it like any command. The buttons
beside the input open the command palette, **Templates** and **Several servers**.

When every command of the server starts with `/`, as in Factorio, input without the `/`
shows a hint before you send it: such games may take it as chat and not answer. The
console leaves the text as you typed it.

### Console of moderators and supporters (changed in 1.4)

Moderators and supporters have the tab **Console** instead of Commands. Input is free,
but the panel runs only commands of your own command list: path match, check of the
parameters, and wrappers such as `execute … run` are blocked. A refused command shows
its reason in the console, for example "Not in your command list" or a parameter
error, and is in the audit. The quick pick and the command palette list the commands
of your list with the fields from the game profile; player names come from the player
list. (changed in 1.6) The console has the same lines and the same input as that of the
admins, without tracks and marks. It shows only the answers to your own commands, no container logs and
nothing of other users. A change of your assignment or list works from the next
command. History stays a tab of its own.

### Several servers (new in 1.1)

Under Several servers in the console the RCON admin and the server admin send one
command to several servers of their scope, for example a notice before maintenance.
(changed in 1.4) A whole zone can be added at once.
Each server checks the command on its own, with the syntax of its game profile and
its own rate limit, as if it were typed there; the results come per server. A server
outside the scope shows as not found. Up to `commands.multi_max_servers` servers go
in one call.

### Templates (new in 1.1)

A template is a command with placeholders, such as `kick {player} {reason}`. The
RCON admin and the server admin keep the templates of a server under Templates in
the console: new, edit, delete. Placeholders are `{name}` in lower case; `{player}`
picks from the player list; the first word is fixed text. A name is used once per
server. A filled template goes to the input line.

Moderators and supporters see the templates whose fixed part, the words before the
first placeholder, is a command of their list, by whole words: `kick` allows
`kick {player}`, not `kickall {player}`. A filled template is checked like a typed
command, so a value the list or the game profile does not allow is refused.

## Status, load and hidden values (new in 1.5)

### Status and "since" (new in 1.5)

Every role sees since when a server has its status, also for stopped servers: on the
card, in the topology and on the server page (a running server there as "running for
<time>").

| Status | "since" means |
| --- | --- |
| running | start of the container |
| stopped | stop of the container; none if it never ran or the agent is older than 1.5 |
| dead | stop of the container, else the moment the panel saw the change |
| paused, restarting | the moment the panel saw the change; a panel restart starts it anew |
| RCON error | last change of the RCON connection; a panel restart starts it anew |
| online, offline, RCON password rejected, certificate changed (no agent data) | last change of the RCON connection; a panel restart starts it anew |

A healthcheck result or "restart loop" replaces the status text for admins; the date stays
that of the container or connection.

### CPU and RAM (new in 1.5)

CPU of a server is the share of what it may use: of the container's CPU limit, or of all
cores of the host if it has none. It never exceeds 100 %. Example: a game server whose
main thread fully uses one core, on a host with 12 cores and no limit, shows about 8 %
and never triggers a warning. To be warned, set a CPU limit on the container (such as
`cpus: 1` in Compose). Pinning to cores (`cpuset`) does not count as a limit.

RAM shows as used and limit, such as "5.0 / 8.0 GB", with a bar. Without a memory limit
there is only the used value, no bar and no warning. A stopped server or old values show
"–".

**Warning color.** A bar and its value turn orange only if the load stays high: at least
`load.warn_percent` (90 %) for `load.warn_duration` (10 minutes). Both are in **Settings**
under **Load warning**. It applies to CPU and RAM separately, for servers and hosts, on
the cards and in the topology. The time starts again when

- the value drops below the threshold,
- a value is missing, or none arrives for more than 30 seconds,
- the container stops, restarts or is replaced,
- the agent disconnects or the panel restarts.

Keep `RCD_METRICS_INTERVAL_SECONDS` of the agent below 30 (default 10): with a longer
interval there is never a warning, and values show as old between two measurements.

An agent older than 1.5 gives CPU as percent of one core, without bar or warning.

### Load of the host (new in 1.5)

The topology shows CPU (over all cores) and RAM (in use and total) in each host box, to
the RCON admin for all hosts and to a server admin for the hosts of his servers. It is
everything on the machine the agent runs on, as its `/proc` reports it, not only the
game servers. There is no value, only "–", with an agent older than 1.5, when the values
are older than 30 seconds, or when the agent's Docker daemon is on another machine. Under
LXC this is not tested: the values may be those of the physical machine instead of the
container.

### Hiding CPU, RAM and ports (new in 1.5)

Under **Settings**, **Values for server admins**, the RCON admin switches **Show CPU**,
**Show RAM** and **Show ports** (all on by default), for the whole panel. They apply to
server admins only: the RCON admin always sees everything, moderators and supporters
never see these values.

| Switched off | Server admins no longer see |
| --- | --- |
| Show CPU | CPU of servers and hosts |
| Show RAM | RAM of servers and hosts |
| Show ports | game ports on cards, server page, Manage servers and in the game profiles |

This holds on cards, server page and topology and also in the API and its live updates,
not only in the interface. Open pages follow at once, without a reload.

## Languages (new in 1.5)

The interface, mails, error messages and messages from the panel come in English, German,
Polish, Czech, Slovak, Hungarian, French, Italian and Spanish. Before you sign in the
browser's language applies, else English. An account without a language takes that of
the browser once, at its first sign-in or when it is created from an invitation. After
that choose it under **Your profile**, **Language**, and **Save changes**; no reload
needed. Mails come in the language of the account, English if it has none. Numbers,
dates and sorting follow the language too.

Logs, audit entries, the API, command descriptions and the wiki stay in English, as do the
terms RCON, the role names, Agent, Zone, Audit and Host. Text that people wrote, such as
messages, stays as written.

## Messages (new in 1.2)

Messages lists your messages, newest first, with unread ones marked; a message opens
as a conversation with its comments, where you can reply. The RCON admin writes to
all users, the server admins, the moderators or chosen users; the server admin to
everyone on his servers or to their moderators. Deleting a message removes it and its
comments for every recipient.

## Administration

Lists can be searched. (new in 1.2) From 1024 px wide they are dense tables. The user list also has filters and multiple selection with
mass actions. Details open in a panel at the side, the list stays visible.
(new in 1.2) Open invitations stand in the user list too; whoever made one, and the
RCON admin, can withdraw it.
(changed in 1.4) Deleting a user ends his assignments and withdraws his unused
invitations; the dialog names the assignments. Zones and command lists stay with
their area. Under Users, an assignment is made and removed in the side panel
(**+ Assign to zone**, **Remove**, **Approve**), and the list **Unassigned** shows
accounts without an assignment with the day they will be deleted.
(new in 1.4) An invitation that waits for approval shows **Waiting for approval** in
the list. A server admin of the area and the RCON admin release it with **Approve**;
the person who made it never can.

(new in 1.2) Settings are in groups such as Security, Users, Servers and commands,
Agents and System. From 1024 px wide one group shows at a time, picked from
the list at the side; below that all groups follow each other. Values that are
rarely needed sit folded under Advanced in their section.

Changes wait five seconds, so you can undo them; leaving the page sends them at once.
Deleting, revoking, a change of role and switching supporters off ask first. If
someone else changed the object in the meantime, you see "Changed by someone else –
reload" and nothing is overwritten.

Keyboard shortcuts are off unless the RCON admin switches them on.

(changed in 1.3) The functions of 1.2 can no longer be switched off; Settings has no
group Features.

(changed in 1.3) A container belongs to one server only: the form refuses a
container that another server uses, and says so.

### Zones (new in 1.4)

The tab **Server admins**, for the RCON admin only, has one column per server admin
and one for **No admin**. A server shows in the column of each of its admins. Drag
a server card to an admin to replace its admins, or hold Ctrl to add one. Without a
mouse, the card menu (**⋯**) offers **Move to …** and **Also assign to …**. Changes
are counted at the bottom; **Save changes** opens **Preview changes** with the
effects per zone and, where needed, a choice with its default already picked.
**Back** keeps your changes unsaved; **Discard** drops them.

The tab **Zones by area** shows the zones of one area as columns, Unassigned first.
Drag servers between zones, or use **Move to …** in the card menu; the effects show
before anything moves. **New zone** creates one; the zone menu renames it, sets its
say prefix, invites to it or deletes it, if it is empty. The people of a zone are
shown read only.

**Invite** opens **Invite or assign**, the same dialog as under Users.

### Game profiles of a server

In the server form, Game profiles is a list, top first. **+** adds a profile, **−**
removes one. Drag a profile, or use its move buttons, to change the order. A new
specific profile goes above the topmost generic one, a new generic one to the end.
If a generic profile stands above a specific one, a hint says so; you can still
save. All profiles need the same protocol, otherwise saving is refused. The server
admin can change this list on the servers of his scope, but no other field of the
server. How the profiles combine is in the [technical
notes](technical.md#several-profiles-per-server).

## On a phone (changed in 1.6)

Below 768 px the interface shows a compact view: you can run your servers and manage
users and zones, while setting up the panel stays on the desktop. The side bar becomes
a menu, and the head has a letter with the number of unread messages and your profile.

**Start page.** First **Needs attention**, then **Your servers**: all servers as rows,
grouped by zone, with status and players, for admins also CPU and RAM. Tap a row to
open its console.

| On the phone | Desktop only |
| --- | --- |
| Overview, Consoles (cards), server pages with console, logs and history, Start, Stop, Restart | Game profiles |
| Users: invite or assign, approve, lock, sessions, reset password and second factor, remove | Manage servers |
| Zones: move servers and admins with the card menu, create, rename, delete | Command lists |
| Messages, your profile | Agents, Settings |
| Audit, System log, Topology (view only) | Backups |

Who may see which page is as in [Navigation](#navigation). A page for the desktop, opened
by its address, says **This page is made for the desktop**. There are no mass actions on
users. Unlocking and ending sessions ask first.

**Topology.** Move the picture with your finger, zoom with the two buttons, and tap a
server to open it.

**Console.** **Filter** opens the tracks and the search field and tells how many tracks
are hidden. **Templates** and **Several servers** are in the menu beside it, the command
palette left of the input. Up to four suggestions stand as rows above the input, players
with ID and, if the game tells it, ping. The **Blocks** input is not offered. Long
answers show their first lines and a button for the rest; tap a line for time, user and
copying.

## Text from game servers

Everything from game servers and agents is shown as plain text. Color codes are
removed. Characters that reverse the reading direction show as a stand-in such as
⟨U+202E⟩; copying gives the original text.

Over plain http the browser offers no clipboard: the copy buttons select the text and
ask for Ctrl+C. HTTPS through a reverse proxy gives direct copying.
