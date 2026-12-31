# Roles and rights

> **Version:** applies to RCONductor 1.6. Parts marked (new in 1.6) or (changed in 1.6)
> differ from 1.5. (changed in 1.4) Server groups and user
> groups are gone; rights come from server admins, zones and assignments.

The backend checks every request; the interface only hides what you may not use.
An account is either the RCON admin or a member. What a member may do is decided
per server: as server admin of that server, or through an assignment in the zone
of that server. Without either, a server does not exist for you.

| Role on a server | Commands | Agent functions | Manages |
| --- | --- | --- | --- |
| RCON admin | free, unfiltered, on all servers | all, everywhere | everything, including accounts and the server admins |
| Server admin | free, unfiltered | all, on his servers | zones of his areas, command lists, moderators and supporters there |
| Moderator | only his command list | none | supporters of his zones, if released |
| Supporter | only the passable commands of his list | none | nothing |

## Server admins, areas and zones (new in 1.4)

- **Server admins** are set per server by the RCON admin, under **Zones**, tab
  **Server admins**. A server can have several admins, or none.
- An **area** is all servers with the same set of admins. Areas form by themselves;
  you never create one. "anna + ben" is the area of the servers that anna and ben
  both administer.
- A **zone** is a named part of an area, such as Survival or PvP. The admins of the
  area create, rename and delete zones and move servers between them. Each zone can
  have its own say prefix. Every area has a zone **Unassigned**; servers there are
  for the admins only.
- A new server starts in **Unassigned** of its area.
- A **command list** belongs to an area too; when you create one, the field **Area** names it (hidden if you have only one area).
- Servers without any admin form one area as well; only the RCON admin manages it.
  (changed in 1.6) The RCON admin can create command lists for that area too, on the
  Command lists page (the field **Area** offers it) or in the API (`area_key` empty).

When the RCON admin changes the admins of servers, the zones follow:

| Change | What happens |
| --- | --- |
| A server gets its first admin | it goes to Unassigned of the new area |
| All servers of a zone get the same change | the zone moves as a whole, with its people, invitations and say prefix |
| Only part of a zone changes | you choose: **Copy as new zone** (default), **Put into Unassigned** or **Assign to all servers** |
| The last admin of a zone goes | you choose: **Keep** the zone without admin (default) or **Dissolve** it |

When a change moves a zone, its people, invitations and command lists move with it.
Nothing is stored before you confirm **Preview changes**, which lists the effects
zone by zone. (new in 1.6) It also says how many open invitations the change
withdraws: those whose zone is dissolved or whose zones get different admins. If someone else changed the admins in the meantime, saving is refused
and the current state loads.

A zone can be deleted only when it is empty: no servers, assignments or invitations.

## Assignments (new in 1.4)

An assignment gives one person one role in one zone: moderator or supporter, with a
command list of the same area. A person has at most one assignment per zone.

- The admins of an area assign moderators and supporters in its zones.
- A moderator manages supporters of his zones only if his assignment allows it
  (**May manage supporters**) and the global switch `supporters.enabled` is on.
- A supporter list may only contain passable commands.
- A server admin can require approval of supporters that moderators assign or invite
  in his areas; until an admin of the area approves, they wait as "awaiting
  approval", and an invitation is invisible and cannot be used. The moderator who made
  one cannot approve it. The switch is `approve_supporter_invites` on `PATCH /me`
  of the API; the interface has no control for it yet.
- Changes work at once, without a new sign-in.

People are edited only under **Users**; **Zones** shows them read only.

## Invitations (changed in 1.4)

**Invite or assign** is the one dialog for both: give an existing user an
assignment, or create a link. A link names a role, zones of one area, a command
list and, for a moderator, whether he may manage supporters.

- **Existing user** is a search field with a list: type at least 2 characters of the
  username, then pick with the arrow keys and Enter, or click. Only the RCON admin and
  server admins have this search. It covers all active accounts and shows only username
  and picture. Not listed are you, RCON
  admins, the emergency admin, locked accounts, the server admins of the area and
  users already assigned in a chosen zone. Zones where the chosen user is already
  assigned are greyed out ("already assigned"). So a server admin can also assign
  moderators of other areas to his zones. A refusal says "already assigned in this
  zone" or "is server admin of this area".
- A link is valid for `invite.lifetime` (72 hours by default); an invitation for
  zones sits in the zone and moves with it.
- A new person opens the link and creates an account.
- An existing account opens the link while signed in. The invitation then shows
  as **Invitation open** under **Your profile › Assignments**, with Accept and
  Decline. No new password is needed.
- The RCON admin can invite an account without role. It has no rights until it
  becomes a server admin or gets an assignment.

## Your assignments (new in 1.4)

**Your profile › Assignments** lists your assignments, your server admin roles per
area and open invitations. **Leave** ends one, after a confirmation; the admins of
the area get a panel message. If a server admin leaves, the other admins of those
servers take over; without one, the RCON admin gets a message.

## Accounts without assignment (new in 1.4)

An account that is neither server admin nor has an active assignment has no rights.
It is not locked: a banner names the day it will be deleted, 90 days later by
default (setting `accounts.unassigned_retention`, 8 days to 10 years). With a mail
server and an address, mails go out 14, 7 and 2 days before. An accepted assignment
stops the countdown; an open invitation does not.

Under **Users**, the list **Unassigned** shows these accounts to the RCON admin, to
server admins (when their last zone was in one of their areas) and to moderators who
manage supporters (when it was one of their zones); they can assign them again.

## Who may change accounts (changed in 1.4)

Only the RCON admin locks, deletes and deactivates accounts and resets password,
two-factor sign-in and sessions. Server admins and moderators only remove
assignments in their zones.

## Deleting an account (changed in 1.4)

Deleting an account ends its assignments and withdraws its unused invitations. A
server admin who is deleted leaves his servers like with **Leave**: the other admins
of those servers take over. Zones and command lists stay in their area.

## Changing your e-mail address (changed in 1.4)

With a mail server set up, a new address takes effect only after you confirm the link
sent to it; until then the old one stays and your profile shows **Pending
confirmation**. You save the change in your profile with your password, and with a
code if two-factor sign-in is on. The link needs no sign-in: it opens a page with a
button, and only the button confirms, so a mail scanner cannot do it for you. The link
works once and until `email.confirm_lifetime` ends (24 hours by default, 10 minutes to
7 days); a new link replaces the old one. **Resend link** sends a new one, **Cancel
change** drops the request. If the mail cannot be sent, the other changes stay saved and
the address does not change. Removing the address needs no link. Without a mail server
the address changes at once.

## Updating from 1.3 (new in 1.4)

The first start of 1.4 rebuilds the rights once, after the usual backup, and either
completes or leaves the database as it was. Nothing is lost, but the structure
changes:

| In 1.3 | In 1.4 |
| --- | --- |
| Server admin scope on a server group | server admin of each server of the group |
| Server groups | gone; a zone per set of people with the same rights on the same servers, named after the group if one fits, else Zone 1, Zone 2, ... |
| Servers no moderator or supporter works on | zone Unassigned of their area |
| Moderator and supporter rights per server | one assignment per person and zone, with the combined command list; the right to manage supporters carries over |
| Command lists of a moderator | lists of the area where they are used; a person who had several lists gets one new list |
| say prefix per server | prefix of the zone; servers of one zone with different prefixes leave it empty |
| General user groups | gone |
| Accounts without server admin role and without rights | member accounts; their countdown to deletion starts at the update |

The audit log gets one entry, `model.migrated`, and the log one line
`db.migrate.rights_model_report`, naming the server groups and user groups that went,
conflicting say prefixes, new lists and the accounts in the countdown. Check the
zones after the update and, if you want, rename them.

## What ends a session

Locking or deleting a user and a change of his password end his sessions at once,
open WebSockets included. (changed in 1.4) Changes of server admins, zones and
assignments do not end sessions; they work from the next request and the next
message on an open connection.

## Who sees what

First name, last name and contact details are visible to the user, the RCON admin and
whoever manages that user. The picture is also shown to server admins who search for an
existing user to assign. Everyone else sees only the username. Server admins
who share an area see each other read only.

Moderators and supporters never see agent data such as load or containers. (new in 1.5)
They do see each server's status and since when, but not the names of server admins.
The RCON admin can hide CPU, RAM and ports from server admins, see
[Interface](interface.md#hiding-cpu-ram-and-ports-new-in-15).

Commands in the history and in the live console are visible by role, on the
servers a user may reach:

| Viewer | Sees the commands of |
| --- | --- |
| RCON admin | everyone, on all servers |
| Server admin | server admins, moderators and supporters |
| Moderator, supporter | moderators and supporters |

The role at the time of the command counts, also when the user changed role or
was deleted later. Every role can narrow the view to its own commands.

(new in 1.6) Server messages of a game server, as Rust, DayZ and Arma 3 send them,
and the backups of the panel are not for every role: server messages go to the server
admin of the server and the RCON admin, backups to the RCON admin only.

## The emergency admin

The emergency admin `admin` is a local RCON admin that always works. If its
password is lost, start the panel once with `RCD_EMERGENCY_ADMIN_RESET=true`.
