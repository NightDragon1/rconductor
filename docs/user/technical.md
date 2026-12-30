# Technical notes

## Game profiles

A game profile is a YAML file with the rules of a game: syntax, ports and a command
catalog. It allows and forbids nothing; it provides completion, descriptions and the
fields of the command page.

| Topic | Behaviour |
| --- | --- |
| Storage | shipped profiles are built into the panel image (`profiles/` in the repository); your own go to `/data/profiles/*.yaml` |
| Loading | changes arrive by file events; in addition the panel compares files every `profiles.poll_interval`, because network drives send no events |
| Precedence | your profile with the id of a shipped one replaces it and is marked as adapted |
| Kind | `kind: generic` for a game as such, `kind: specific` for a modpack or plugin that ranks above it; a profile without `kind` is generic. Profile files inherit nothing from each other; a server combines the profiles in its list (new in 1.1) |
| Origin | `researched_version` names the game version the commands were researched for, `sources` lists where they come from, `status` is `tested` after a run with a real server and `untested` otherwise; a profile without `status` is untested (new in 1.1) |
| End of an answer | with `protocol.type: source-rcon` the panel sends an empty packet after the first answer packet and collects the answer until the game answers it; the idle check sends the same packet. That is the default, `source_rcon: { end_marker: empty_response }`. Games that refuse that packet set `end_marker: none`, such as Factorio: no end packet and no idle packet are sent, the first answer packet is the whole answer, also an empty one, and the idle check relies on TCP keepalive. A game that splits long answers gives only their first part (about 4 KB) with `none`; Factorio sends long answers in one packet, up to 64 KiB. Input that the game does not answer at all ends at the command timeout and the connection stays; Factorio takes input without a leading `/` as chat and does not answer it. A packet over 64 KiB is refused and the panel connects again (new in 1.1). `end_marker: empty_command` sends an empty command as the mark, for Squad (new in 1.6) |
| Errors | an invalid file is not imported; the last valid state stays active, the error is in the log and the health overview |
| Aliases | a file has at most 100 YAML aliases |
| Anchors | an anchored value must not contain aliases |
| Nesting | lists and mappings nest at most 64 levels deep |
| Empty values | a field is written with a value or left out; `null` and a key without a value are refused, write `[]` or `""` for an empty value |

### Shipped profiles

The panel ships these profiles (new in 1.1). A `specific` profile, such as a modpack or a
plugin, adds to a `generic` one; give the server both, the specific one on top (see
[several profiles per server](#several-profiles-per-server)). The wiki page
[Supported games](https://github.com/NightDragon1/rconductor/wiki/Supported-games)
adds the protocol, researched version, status and sources of each profile; it is
generated from `profiles/` by `scripts/wiki-supported-games.sh`.

| Id | Name | Kind |
| --- | --- | --- |
| `7-days-to-die` | 7 Days to Die | generic |
| `ark-sa` | ARK: Survival Ascended | generic |
| `ark-se` | ARK: Survival Evolved | generic |
| `arma3` | Arma 3 | generic |
| `conan-exiles` | Conan Exiles | generic |
| `dayz` | DayZ | generic |
| `factorio` | Factorio | generic |
| `insurgency-sandstorm` | Insurgency: Sandstorm | generic |
| `minecraft-create` | Create | specific |
| `minecraft-essentialsx` | EssentialsX | specific |
| `minecraft-forge` | Minecraft Forge | generic |
| `minecraft-ftb-chunks` | FTB Chunks | specific |
| `minecraft-ftb-essentials` | FTB Essentials | specific |
| `minecraft-ftb-quests` | FTB Quests | specific |
| `minecraft-ftb-ranks` | FTB Ranks | specific |
| `minecraft-ftb-teams` | FTB Teams | specific |
| `minecraft-gtnh` | Minecraft GT New Horizons (1.7.10) | specific |
| `minecraft-java-legacy` | Minecraft (Java Edition 1.12.2) | generic |
| `minecraft-java` | Minecraft (Java Edition) | generic |
| `minecraft-luckperms` | LuckPerms | specific |
| `minecraft-neoforge` | Minecraft NeoForge | generic |
| `minecraft-paper` | Minecraft Paper (Spigot/Bukkit) | generic |
| `minecraft-pixelmon` | Pixelmon Reforged | specific |
| `minecraft-spark` | spark (profiler) | specific |
| `mordhau` | Mordhau | generic |
| `palworld-rest` | Palworld (REST API) | generic |
| `palworld` | Palworld (RCON, deprecated) | generic |
| `project-zomboid` | Project Zomboid | generic |
| `rust` | Rust | generic |
| `satisfactory` | Satisfactory | generic |
| `source-cs2` | Counter-Strike 2 | specific |
| `source-engine` | Source Engine (srcds) | generic |
| `source-gmod` | Garry's Mod | specific |
| `source-l4d2` | Left 4 Dead 2 | specific |
| `squad` | Squad | generic |
| `starbound` | Starbound | generic |
| `v-rising` | V Rising | generic |
| `valheim` | Valheim (mod ValheimRcon) | generic |

### Several profiles per server

A server has an ordered list of game profiles, top first (1.1). For each value the
topmost profile that sets it wins; a value that no profile sets keeps its default.
This holds field by field. Example: a modpack profile (specific) without its own
prefix rule above a Minecraft profile (generic): the commands of both apply, and the
prefix rule comes from Minecraft.

| Topic | Behaviour |
| --- | --- |
| Values | field by field from the topmost profile that sets them: syntax (case sensitivity, prefix removal, maximum length, player pattern, separators), game ports, Steam connect, players block, stop command, version pattern, formatting, end of an answer (`source_rcon.end_marker`) |
| Command catalog | the union of all profiles; with the same path the entry of the upper profile wins |
| Wrappers | the wrappers of all profiles hold together; no profile lifts one |
| Masking patterns | `log_masks` names RE2 patterns of secrets in the container log of the game, for the masking of container logs; the patterns of all profiles hold together. Each pattern starts with group 1 (after `^` or `\b` only), once and not repeated, with no group inside it and something after it; a group 2, if any, is the last part, not optional and not right after group 1. Group 1 and any group 2 of a match stay, the part between them (or to the end of the match) is masked. At most 8 patterns per profile, each up to 256 characters and 128 RE2 instructions, 256 instructions per profile; otherwise the profile is invalid |
| Players block | (new in 1.6) `players.insert` names what selecting a player puts into a command: `name` (the default) or `id`. With `name`, a player is shown but nothing is put into a command when the name holds a command separator, a quote, a backslash or characters that are not shown. `players.no_spaces: true` does the same for names with a space; set it if the game reads a name only up to its first space |
| Protocol | all profiles of a server have the same protocol, for `http-api` also the same dialect; otherwise saving is refused (422) |
| Adding | a specific profile goes above the topmost generic one, a generic one goes to the end; the interface marks a generic profile above a specific one |
| Who changes it | the RCON admin; the server admin on servers in his scope, but only the profile list (other server fields give 403 and change nothing) |
| API | the server has `profile_ids`, top first; the former `profile_id` is gone, so scripts that used it must change |
| Update from 1.0 | the database migration moves the one profile of each server to the top of the list; nothing to do |

### Checking a profile

Check a profile before you copy it to `/data/profiles`. The panel image does it
without configuration, database or network:

```sh
docker run --rm -v ./my-game.yaml:/p.yaml:ro nightdragon1/rconductor-panel:1 profile check /p.yaml
```

With the binary it is `rconductor-panel profile check my-game.yaml other.yaml`. Each
problem is one line `file:line: message`, a valid file shows `file: ok`. The exit
code is 0 when all files are valid, 1 when a file has problems, and 2 for a wrong
call or a file that cannot be read. The rules are those of the import, so a file
that passes is imported.

## Command lists

Command lists live in the database and are managed under **Command lists**. The table has a column **Area**, and a new list takes the field **Area** (shown by its admins and zones, hidden if you have only one area). An entry is
a path of whole tokens: `whitelist add` allows `whitelist add x`, but not `whitelist
remove x`, and `op` does not allow `opfoo`. Comparison follows the game profiles of the
server, by default without regard to case.

| Topic | Behaviour |
| --- | --- |
| Which list applies | (changed in 1.4) the list of the assignment in the zone of the server; a list belongs to an area and serves only the zones of that area |
| Supporters | (changed in 1.4) the list of a supporter assignment holds only commands marked passable; others are refused |
| Precedence | wrapper commands of the server's game profiles are always blocked for moderators and supporters, whatever the list says |
| Catalog check | with a catalog entry, moderators and supporters are also checked against its parameters: a player must be a player name, so selectors like `@a` are refused; a choice must be listed, a number in range |
| Command separators | a profile can name them in `syntax.separators`, such as `;` on Source servers; moderators and supporters cannot send a command that holds one. Set this in your own profiles if the game's console splits commands |
| Admins | free input, no list |

## Pairing

Pairing makes panel and agent know each other's public key. There are two ways, both
for the RCON admin only.

| | With a token | By fingerprint |
| --- | --- | --- |
| Availability | always | off by default, closes itself after 30 minutes |
| Start | a token from the panel, valid once for 24 hours; it holds panel address and fingerprint | the agent connects with `RCD_PANEL_ADDR` and logs both fingerprints |
| Trust | the panel's identity is secured by the token | the admin compares fingerprints with the host operator, then approves |

## Keys and pinning

Each side has its own Ed25519 key pair, created at first start: the panel in
`/secrets/panel.key`, the agent in its `/secrets`. The connection is TLS 1.3 on port 8443,
started by the agent. Both sides pin the key of the other, so a changed key is refused
with `pin_mismatch` on both sides. A token is ignored once it has been used.

## Certificates of game servers with an HTTPS API

A game server with an HTTPS API (protocol `http-api`, such as Satisfactory) usually has a
self-signed certificate. The RCON admin trusts it by its SHA-256 fingerprint, as the
connection test shows it; until then, and whenever the server shows another certificate
(`cert_mismatch`), the API token never leaves the panel.

| Topic | Behaviour |
| --- | --- |
| Expiry | the trust is the fingerprint only and holds after the certificate's end of validity; the panel stores that date when the certificate is trusted, or at the first connection with it, and shows it |
| Renewal | when the server makes a new certificate (for example after its settings were reset or the old one ran out), the fingerprint changes and the server shows `cert_mismatch` |
| Trusting again | run the connection test, compare the new fingerprint with the server, then trust it; the stored date is cleared with the old fingerprint |

## Revocation

Revoking an agent in the panel closes its connection and detaches its servers. The agent
stays running but no longer reconnects, until it is paired again with a new token or by
fingerprint.

## Encryption

| Data | Protection |
| --- | --- |
| RCON passwords | AES-256-GCM with the master key from `/secrets/master.key` (32 random bytes) |
| User passwords | Argon2id, never reversible |
| Session IDs, tokens | only hashes are stored |
| Agent connection | TLS 1.3 with pinned keys |
| Web interface | no TLS of its own; use a reverse proxy |

A backup never contains the master key. Keep a copy of it in a safe place: if it is lost,
the panel starts, but RCON passwords have to be entered again.

Secrets never appear in logs. The one exception is the initial password of the emergency
admin, printed once at the first start.

## Rights changes in the audit (changed in 1.4)

Every change of server admins, zones, assignments and invitations has its own audit
entry of kind Administration; the entries of invitations never hold the token.

| Action | When |
| --- | --- |
| `server_admins.apply` | the RCON admin saved a change of server admins; the details name the effect on each zone |
| `zone.create`, `zone.update`, `zone.move`, `zone.delete` | a zone was created, renamed or given a say prefix, got servers, or was deleted |
| `assignment.create`, `assignment.update`, `assignment.approve`, `assignment.delete` | an assignment was made, changed, approved or removed by someone who manages the zone |
| `assignment.leave` | someone left an assignment or a server admin role |
| `invite.create`, `invite.approve`, `invite.claim`, `invite.accept`, `invite.decline`, `invite.delete` | the steps of an invitation |
| `invite.delete` with cause `zone_dissolved` or `zones_in_several_areas` | an open invitation was withdrawn because its zone was dissolved or its zones now belong to different server admins; the actor is the RCON admin who changed the server admins |
| `user.delete` with cause `unassigned` | an account was deleted at the end of its countdown; no actor |

A refused change is audited too, with the reason. Entries from before 1.4 keep their
old form; the entries `assignment.remove` of 1.1 to 1.3 name the assignments that
ended with a deleted server or group. Entries without actor are filtered, paged and
shown like any other; a server admin sees those about users he manages.

## Scripts that use the API (changed in 1.4)

Every request to `/api/v1` needs the header `X-RCD-Request: 1`; without it the panel
answers 403. The interface sends it itself. The WebSocket at `/api/v1/ws` needs none, but
its `Origin` must be the panel's own address (`RCD_PUBLIC_URL`, or the host the request
reached), otherwise it is refused with 403. Changes of a user (`PATCH /users/{id}`), an
assignment or a zone need the version read before in `If-Match`; a stale one is
answered with 409.

(new in 1.5) Refusals carry a `code` and its `params` beside the English `detail`, so
scripts should match on `code`, not on text. A server's runtime has `state` and
`state_since` for every role, and a user has a `language`. See `api/openapi.yaml`.
