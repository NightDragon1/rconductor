# Roles and rights

> **Version:** applies to RCONductor 1.4. (changed in 1.4) Server groups and user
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
- A **command list** belongs to an area too.

When the RCON admin changes the admins of servers, the zones follow:

| Change | What happens |
| --- | --- |
| A server gets its first admin | it goes to Unassigned of the new area |
| All servers of a zone get the same change | the zone moves as a whole, with its people, invitations and say prefix |
| Only part of a zone changes | you choose: **Copy as new zone** (default), **Put into Unassigned** or **Assign to all servers** |
| The last admin of a zone goes | you choose: **Keep** the zone without admin (default) or **Dissolve** it |

Nothing is stored before you confirm **Preview changes**, which lists the effects
zone by zone. If someone else changed the admins in the meantime, saving is refused
and the current state loads.

## Assignments (new in 1.4)

An assignment gives one person one role in one zone: moderator or supporter, with a
command list of the same area. A person has at most one assignment per zone.

- The admins of an area assign moderators and supporters in its zones.
- A moderator manages supporters of his zones only if his assignment allows it
  (**May manage supporters**) and the global switch `supporters.enabled` is on.
- A supporter list may only contain passable commands.
- A server admin can require approval of supporter assignments and invitations of
  moderators in his areas; until an admin approves, they wait as "awaiting approval".
- Changes work at once, without a new sign-in.

People are edited only under **Users**; **Zones** shows them read only.

## Invitations (changed in 1.4)

**Invite or assign** is the one dialog for both: give an existing user an
assignment, or create a link. A link names a role, zones of one area, a command
list and, for a moderator, whether he may manage supporters.

- A new person opens the link and creates an account.
- An existing account opens the link while signed in. The invitation then shows
  as **Invitation open** under **My profile › Assignments**, with Accept and
  Decline. No new password is needed.
- The RCON admin can invite an account without role. It has no rights until it
  becomes a server admin or gets an assignment.

## My assignments (new in 1.4)

**My profile › Assignments** lists your assignments, your server admin roles per
area and open invitations. **Leave** ends one, after a confirmation; the admins of
the area get a panel message. If a server admin leaves, the other admins of those
servers take over; without one, the RCON admin gets a message.

## Accounts without assignment (new in 1.4)

An account that is neither server admin nor has an active assignment has no rights.
It is not locked: a banner names the day it will be deleted, 90 days later by
default (setting `accounts.unassigned_retention`, at least 8 days). With a mail
server and an address, mails go out 14, 7 and 2 days before. An accepted assignment
stops the countdown; an open invitation does not.

## Who may change accounts (changed in 1.4)

Only the RCON admin locks, deletes and deactivates accounts and resets password,
two-factor sign-in and sessions. Server admins and moderators only remove
assignments in their zones.

## Changing your e-mail address (new in 1.4)

With a mail server set up, a new address takes effect only after you click the link
sent to it, while signed in as yourself. The link expires after a while (setting
`email.confirm_lifetime`). Without a mail server the address changes at once.

## What ends a session

Locking or deleting a user and a change of his password end his sessions at once,
open WebSockets included. (changed in 1.4) Changes of server admins, zones and
assignments do not end sessions; they work from the next request and the next
message on an open connection.

## Who sees what

Real name, picture and contact details are visible to the user, the RCON admin
and whoever manages that user. Everyone else sees only the username. Server admins
who share an area see each other read only.

Moderators and supporters never see agent data such as load or containers.

Commands in the history and in the live console are visible by role, on the
servers a user may reach:

| Viewer | Sees the commands of |
| --- | --- |
| RCON admin | everyone, on all servers |
| Server admin | server admins, moderators and supporters |
| Moderator, supporter | moderators and supporters |

The role at the time of the command counts, also when the user changed role or
was deleted later. Every role can narrow the view to its own commands.

## The emergency admin

The emergency admin `admin` is a local RCON admin that always works. If its
password is lost, start the panel once with `RCD_EMERGENCY_ADMIN_RESET=true`.
