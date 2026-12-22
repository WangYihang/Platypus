# Project access from one place (#563)

**Status: built.** No migration: `project_members.role` already
references `roles`; only the operations refuse custom roles.

## A project's admin adds an existing user

| | Exact user name | Invitation link |
|---|---|---|
| Leaks | One guess, one answer: added means the name exists | No names. The link itself is a credential: whoever gets it and can sign in joins |
| Needs | One field on an existing operation | A table, a secret, expiry, revoking, an accept page, a role check again on acceptance |

**Choice: exact user name.** `POST /projects/:pid/members` takes
`username` in place of `user_id`. The name is looked up only after the
caller passed `projects:settings` and the role check. Every failed lookup
has one answer (400): "No user was added. Check the name with a server admin."
By name one can only add; a member keeps their role (409, and the list
shows them anyway).

**What remains:** a project's admin can test one name per attempt, and a
hit adds that user, visibly. No wording hides that. Limits: a budget per
user of 20 attempts, then one a minute, hits included (in memory: per
replica, empty after a restart); every attempt, with the name, is in the
project's activity log. A global admin keeps choosing from the list.

## Who may give which role

The rule stays: `projects:settings` in the project, and every permission
of the role given and of the member's present role. It now also covers
custom roles; the role must be marked for projects. The role is read by
one function for the check and the write, so `Ops` and `ops` cannot pass as
each other. `GET /projects/:pid/roles` (`projects:read`) lists the project
roles with name, description and `assignable`, computed by the same
authorizer, so the UI offers what the server accepts.

The UI offers what the caller's permissions allow, not what a role is
called: `GET /account/access?project=` answers for each permission whether
the caller may use it, from the same authorizer and within a token's
scopes. Each page and button asks for the permission the server checks.

## Creating a user with projects

`POST /users` takes `projects: [{project_id, role}]`. Each entry must pass
the check of adding a member there. The user and all memberships are one
transaction. The activity log gets `user.create` (with the projects) and
one `project.member_add` in each project; a refused or failed call leaves
one `user.create` row and changes nothing. `GET /users` returns each user's
projects: those the caller can see, and how many more there are. Later changes use the
existing member operations, one row each.

## Dialogs

**New user**, one column at both sizes: name, password, global role with
its sentence, then *Projects*: rows of project, role and remove, and *Add
project*. At 1440 px a row is one line; at 390 px project is above role.
With admin chosen, the rows give way to "Sees every project." With no row:
"This user will see no project until you add one."

**Users** gets a *Projects* column ("web, db", "All", "None"), which opens
**Projects of ada**: the same rows, each change saved at once, as in
Members. **Members / Add member**: a list for global admins, a name field
for others, then the role with its description from the server.

| Global role | Sentence |
|---|---|
| admin | Sees and controls every project and the server. |
| operator, viewer | Sees only the projects added below; the role in each project decides what they can do there. |

operator and viewer differ only if an admin gave them different server
permissions, so they get the same sentence.

## Without a project

Removing the last membership leaves the account: the user can sign in, and
the next request to the project answers 403. The Projects page then says:
"You have no projects yet. Ask a project's admin or a server admin to add
you, and give them your user name: **ada**."
