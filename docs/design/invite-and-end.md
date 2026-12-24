# Invite with a link (#657), access that ends by itself (#653)

**Status: proposed.** The open questions are [at the end](#questions). Drawings: [new user](invite-and-end/1-invite-1440.webp),
[the link, shown once](invite-and-end/2-link-1440.webp), [open links](invite-and-end/3-open-links-1440.webp),
[what the other person sees](invite-and-end/4-pages-1440.webp), [forgotten password](invite-and-end/5-forgotten-1440.webp),
[members with an end](invite-and-end/6-members-1440.webp).

**In short.** *New user* and *Reset password* make a link in place of a password. Whoever opens it chooses the password.
A link gives no session: the page then signs in the usual way, with the code of a second factor, or with its setup if
the server requires one. A membership can have an end, and from that moment it counts as if it were not there.

## Links

| | Invitation | New password |
|---|---|---|
| Who may make one | who may create that user today: `admin:users`, and every permission of the roles in it | who may set that password today: `admin:users`, and every permission the user has. Not for oneself |
| Lasts | 7 days | 24 hours, one for each user; a new one replaces it |
| Gives | an account with the role and the projects in it, each with its end | a new password. Sessions and tokens of the user end, as with a reset today |
| Administrators | no role with an `admin:` permission ([question 1](#questions)) | password and code of the maker when the link is made; no token |

**The secret.** 32 random bytes from `optoken`, with a prefix of its own; the table has only the SHA-256. The address is
`/link#<secret>`: a browser sends nothing after `#`, so no proxy, access log or link preview sees it. The page takes it out of
the address bar and sends it in the body of a `POST`. The activity log names the link by its id. Opening the page uses nothing up.

**Once.** One write transaction deletes the row (id, hash, not expired) and creates the user with the projects, or sets
the password. Of two requests at the same time one finds no row. A name that is taken rolls all back, so the link still works. Wrong, used,
expired and taken back get the same answer. Tries are limited by address, and names by link.

**Checked again when it is used.** The server loads who made the link as they are now, with their token if they used one
(`storedCaller`, as for schedules), and runs the checks of `create_user` or `update_user` for them again. The answer is all or nothing.

- The maker lost the right, or was deleted: the link is refused, and the list says why. Somebody else makes a new one.
- The maker's password was reset: their account may have been in the wrong hands, so the links they made are deleted with their
  sessions and tokens. When they change it themselves, links go if they choose to end their tokens too.
- The role of an invitation, or the user of a password link, became an administrator since: refused in the transaction, unless the
  maker gave password and code for it (`withConfirmation`, #642). So a link is no way around that question.
- A project or role in it is gone, or its end has passed: refused.

**Second factor (#610).** A password link neither removes nor reads it, and ends no lock of the codes. Signing in still takes the
code. If the phone is lost too, *Remove second factor* stays a step of its own, with its own checks. Any other
change of the password deletes the open password link of that user.

Typing a password for somebody stays as the second choice in both dialogs, and in the API.

## Access that ends

`project_members` gets `ends_at` (Unix milliseconds, 0 for never). It is set when adding a member, in *New user* and in an
invitation, and can be moved in *Members* and in *Projects of …* by who may change that member. Members see it.

**The moment itself.** Every query that reads a membership leaves out those that have ended, by the server's clock. So each
replica says no from then on, whether a job runs or not. The clocks of replicas must agree, as `--cluster` needs already.
Then the leader deletes the row, writes `project.member_end`, and has tunnels checked at once.

| What they had in the project | Follows, as when a member is removed today |
|---|---|
| Pages, API, MCP, tokens, live events | refused from the next request or event on; a token never does more than its owner |
| Terminals, streams, transfers, tunnels | closed by the check every 15 seconds (`mayStillUse`), tunnels at once when the row goes |
| Signed addresses of a file preview | run out within 5 minutes |
| Schedules, bulk tasks, jobs | authorized as their maker before each start or host: refused, the schedule turns off and says so |
| Open links they made | refused when used |

The account stays, without that project.

**An end is part of what somebody holds.** Otherwise an admin for two days could add a second account for ever. So whoever has
an end in a project gives nothing that lasts longer there: no membership, no move of their own end, no change of a member, password or role that
reaches further. This is one check in `authz`, beside "nobody gives more than they hold", and so it holds for links too. Global
administrators have no end.

**The last administrator.** Only a member without an end counts as a project's administrator. The guards of today
(`keepAdmin`, `DeleteKeepAdmins`, `keepProjectAdmins`) count that way, in their write transactions. The last one cannot get an end,
and nobody becomes administrator with an end in a project that has none without. So nothing has to be decided at the end itself.

## Storage, upgrade, API

- **133** `account_links`: id, hash, kind, user (password link; deleted with the user), what it gives as JSON, for whom, maker and
  their token, confirmed or not, created, expires. **134** `project_members.ends_at`, default 0. 135 stays free.
- An older server would ignore an end. So none can be set until every replica knows it (`FormatReady`, as for the second factor).
  After going back to an older release, ended access would count again: the upgrade guide says to remove those members first.
- `POST/GET /account-links`, `DELETE /account-links/{id}` with `admin:users`; public: `POST /auth/link` (what it is for) and
  `POST /auth/link/use`. `ends_at` in the member and user calls. A change of the role alone keeps the end.
- Activity: a link made, taken back and used, with maker and id; `user.create` and `project.member_add` as today.

**For the review:** one link used twice at once, or against taking it back; an administrator out of a link after a role edit or
a promotion; outliving one's own end; the secret in logs, activity, `Referer`; a query that forgets the end; a project left
without administrator by changes at the same moment; guessing through the public calls.

## Questions

1. **May an invitation make an administrator?** Recommended: no. Invite first, then change the role when you know that the right person
   joined; that asks for password and code as today. A link for the forgotten password of an administrator is allowed, with password and code.
2. **May the admin of a project invite new people?** Recommended: no. Who gets an account stays with `admin:users`; project admins add
   existing users by name, now with an end.
3. **Should a role on the server be able to end too, such as global admin for a weekend?** Recommended: not now. Only administrator roles
   give something there; the contractor of #653 needs memberships only.
