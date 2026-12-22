# Alerts

Alert rules watch the data the server collects and open an alert when
something new and worth a look happens. They are under *Alerts* in the
web UI, whose tab counts the open ones, and there are a REST API and MCP
tools ([below](#api)).

## Rules

Every project has five built-in rules:

| Rule | Opens an alert when | Severity | On |
|---|---|---|---|
| New SSH key (`ssh_key_added`) | an account accepts an SSH key it did not accept before | high | yes |
| Login after failed attempts (`login_after_failures`) | a login succeeds from an address that failed 10 times or more on that host in the 60 minutes before | critical | yes |
| New security finding (`finding_new`) | a security scan or the SSH audit finds a critical or high problem that was not there before, or one becomes that severe | the finding's | yes |
| Many failed logins (`login_failures`) | 50 logins or more fail on a host within 10 minutes, over all addresses | medium | no |
| Host offline (`host_offline`) | an approved host has not been seen for 15 minutes | medium | no |

The last two are off because hosts reachable from the internet see failed
logins all day, and laptops and nightly shutdowns go offline every day.

### Change and add rules

Admins can change the name, the limits, the severity and the hosts of
every rule, and add rules of the same kinds, up to 50 in a project: host
offline after 5 minutes for `env=prod`, for example. A built-in rule can
be turned off but not deleted.

- **Hosts:** all of the project, or those with a tag, and without those
  with another tag. A tag is a key or `key=value`. To keep a single host
  quiet, tag it `alerts=off` and exclude that tag in the rules.
- **A changed rule leaves its open alerts as they are**, also those it
  would no longer open. They end as they would have.
- **Preview** runs a rule on the data the server has, without storing
  anything. The login rules run on the last 7 days, over at most 200,000
  login records; it says so when there are more. For findings and SSH keys
  it counts what is there now, which is the baseline and opens no alert.
- A finding has its own severity, so a rule on findings has none.

### What does not open an alert

- **The first result of a host is only a baseline.** A new host does not
  report the keys and findings it came with; they are on its page and
  under *Security*. The same holds for every host when the server is
  upgraded to a version with alerts.
- **New checks after an upgrade open no alerts.** When the server or a
  plugin starts to look for something new, what it finds the first time
  joins the baseline, or every host would alert at once. **This includes
  a problem that really appears in that same collection:** it is under
  *Security* but opens no alert. The same holds when a check that is
  already known changes its rating with new rules.
- **What happened before a rule was turned on.** Turning a rule on
  never reports old data.
- **Records of logins older than 30 days** by the time they are
  collected.
- **Findings about [autostart](host-inventory.md#autostart),
  [containers](host-inventory.md#containers) and
  [credential files](host-inventory.md#credential-files).** They are under *Security*
  only.

If an audit could not read everything, for example the keys of one
account, what it left out is not taken as removed, and is not new when it
is read again. A key of an account that was never read before does open
an alert: "SSH key of bob seen for the first time".

### How soon

An alert opens within about 10 seconds of the data reaching the server
(a minute for an offline host). How old the data is by then depends on
its [collection](host-inventory.md#scheduled-collection): logins and the
SSH audit are collected when an agent connects, on demand and every hour
(`inventory.access_interval_hours`), so an alert on them can be an hour
late, and a few minutes more on a large fleet. A full security scan runs
only when someone starts it.

After a start, or when another replica takes over, `host_offline` waits 5
minutes for the agents to reconnect.

## In the web UI

- *Alerts* opens on the open alerts of the project; remove the filter to
  see past ones. A row opens to its details, with a link to the page of
  the host it is about. Operators acknowledge one alert, or several ticked
  ones.
- *Alerts → Rules* says what each rule watches, how often the data behind
  it is collected and when it last opened an alert. Admins
  [change the rules](#change-and-add-rules) there. Turning one off resolves
  its alerts, so it asks first.
- *Overview* has open alerts at the top of *Needs attention*.

## Alerts

| State | Meaning |
|---|---|
| `open` | nobody has dealt with it |
| `acknowledged` | someone has seen it; who and when is stored |
| `resolved` | it ended by itself, or its rule was turned off, or the host was archived or deleted; the reason is stored |

- An offline host and a finding resolve by themselves when the host is
  back or a later result no longer has the finding. Acknowledged, they
  stay quiet until then, unless the finding gets more severe.
- A new key and a login cannot be undone, so their alerts stay open until
  someone acknowledges them, also when the key is removed: an intruder
  may remove it too.
- The same thing happening again raises the count of its alert. If it
  comes back within an hour of the end of its alert, that alert opens
  again. A host that flaps is one alert with a count.
- An alert never contains commands, environment values, the evidence of a
  finding, key comments, or the names typed in failed logins, which may
  be passwords.

Alerts are kept forever. `alerts.retention_days` (Admin → Settings,
default 0) deletes finished ones, that is resolved alerts and
acknowledged ones about a key or a login, after that many days.

## Permissions

| Permission | Allows | Held by |
|---|---|---|
| `hosts:read` | read alerts and rules | viewer, operator, admin |
| `alerts:ack` | acknowledge alerts | operator, admin |
| `alerts:manage` | change rules | admin |

Everyone sees only the kinds whose source they may read: new SSH keys
need `inventory:read` and both login rules `inventory:history`. Other
alerts and rules are left out of lists and counts, and answer 404.
Acknowledging alerts and changing rules is in the activity log.

## API

Under `/api/v1/projects/{pid}`; lists are paged (`limit`, default 50, at
most 200, and `cursor`).

| Route | |
|---|---|
| `GET /alerts` | The last seen first. Filters: `state`, `severity`, `kind` (several, separated by commas), `host_id`, `rule_id`, `seen_from_ms`, `seen_before_ms` |
| `GET /alerts/{id}` | |
| `GET /alerts/summary` | Open alerts by severity |
| `POST /alerts/acknowledge` | `{"ids": [...]}`, 1 to 200, all or none |
| `GET /alert_rules` | Also `collection_interval_sec`: how often logins and the SSH audit are collected, 0 for never on a schedule |
| `POST /alert_rules` | `kind`, and optionally `name`, `enabled`, `severity`, `params` (`failures`, `window_min`, `min_severity`, `offline_min`) and `scope` (`tag`, `not_tag`). What is left out is as in the built-in rule of the kind |
| `PATCH /alert_rules/{id}` | The same fields but `kind`. `params` and `scope` are replaced as a whole. Turning a rule off resolves its alerts |
| `DELETE /alert_rules/{id}` | Not for built-in rules. Resolves its alerts, which stay in the list |
| `POST /alert_rules/preview` | `kind`, `params` and `scope`: what the rule finds now |

The `/notify` WebSocket sends `alerts_changed` with the `project_id` when
alerts or rules of a project change, at most once per round of
evaluation (10 seconds) and once per request that changes something.

Over [MCP](mcp.md#tools): `list_alerts`, `get_alert` and
`list_alert_rules`, read-only.

How it works inside, and what is still to come: [design](design/alerts.md).
