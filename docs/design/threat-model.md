# Threat model (#555)

What Platypus protects, against whom, what does it today, and which risks
are accepted. The security review of v2.0.0 tested against it: the server
and web UI in #556, the agent, link, plugins and upgrades in #557.
It is written for the owner, for contributors, and for an administrator
who decides whether to deploy Platypus.

Report a problem as [SECURITY.md](../../SECURITY.md) says, not in a public
issue.

* [Before you deploy](#before-you-deploy)
* [Assets](#assets)
* [Attackers](#attackers)
* [Trust boundaries](#trust-boundaries)
* [Claims](#claims)
* [Accepted risks](#accepted-risks)
* [What the review tested](#what-the-review-tested)

## Before you deploy

* **The server controls every host.** An agent does what its server says,
  and agents often run as root. Protect the server as you protect root on
  all of the hosts together.
* **`hosts:exec` is the agent's account.** Whoever has it in a project can
  do on its hosts what the agent's user can do, often everything.
  `files:read` reads the files that user can read, private keys included;
  of the built-in roles, Operator and Admin have it.
  See [permissions](../permissions.md).
* **What hosts return is stored as it is, for ever by default.** This is
  true for the output of bulk commands and for terminal recordings, which
  are on by default and also hold what was typed. Set a retention, and do
  not print or type secrets there.
* **AI clients read text that hosts wrote**, through [MCP](../mcp.md). It
  can try to mislead them.
* **Two signing keys are outside the repository and CI**, on the
  maintainer's computer: one for the built-in plugins and one for
  [releases](../releasing.md). Whoever has them can put code on every
  agent that trusts them.

[Hardening a server](../hardening.md) says what to do before the server
faces a network you do not trust.

## Assets

| Asset | Where |
|---|---|
| The hosts, often with root | Behind each agent |
| Server keys: key-encryption key (KEK), project CAs, link key, replica secret | Server configuration and data directory, database (sealed) |
| Credentials: passwords, sessions, access tokens, enrollment tokens, project secrets | Database, browsers, scripts and AI clients |
| What is collected: environment values, command history, logins, SSH keys, containers | Database |
| Terminal recordings, output of bulk commands, host reports | Database and object storage |
| The activity log | Database |
| Agent identity: private key and certificate | Agent's data directory |
| Signing keys of built-in plugins and of releases | Maintainer's computer |

## Attackers

| | Who | Has at the start |
|---|---|---|
| A1 | Somebody without an account | Reaches the server's port |
| A2 | A user with a low role, or a stolen token | A session or token with few permissions |
| A3 | The admin of one project, against another | Every permission in one project |
| A4 | A compromised host | Root on one host, so its agent's key |
| A5 | A malicious plugin or marketplace index | A plugin somebody installs |
| A6 | Text from a host that misleads an AI agent | Control of a file, a name or some output |
| A7 | Somebody on the network | Reads and changes traffic, a TLS proxy included |

Not attackers here: a server administrator, the maintainer, and root on
the server. They can already do everything that this document protects.

## Trust boundaries

Each `==[ ]==` is a boundary, with the claims about it.

```text
 browser, CLI, SDK                                AI client ---> its model provider
        |                                             |
 ==[ REST, WebSocket: SRV, WEB ]==============[ MCP: MCP ]==
        |                                             |
        v                                             v
 +--------------------------------------------------------+
 | server: one operation layer, one permission check      |
 |                    (replicas: LINK-6)                  |
 +--------------------------------------------------------+
    |                     |                         |    ^
 ==[ DATA ]==          ==[ OUT ]==            ==[ LINK ]==
    |                     |                         |    |
    v                     v                         v    |
 database,             alert channels,           agent (AGT)
 object storage        chat bot, LLM                |
                                               ==[ PLG ]==
 releases, plugin                                   |
 index ==[ SUP ]==> server and agents               v
                                               plugin sandbox ---> files, commands
```

## Claims

"Protected by" names code as it is at commit `4e2cf5b1`; paths are under
`internal/` unless they start with another directory of the repository.
It is not proof. [What the review tested](#what-the-review-tested) names
the tests.

### Server: sign-in and permissions (A1, A2, A3)

| Id | What must hold | Protected by |
|---|---|---|
| SRV-1 | Without a valid token, only sign-in, enrollment, install links, release files and health checks answer, and the WebSocket of a tunnel, which takes a code instead (FWD-3). | `api/rbac.go:87-118`; an operation cannot be built without the permission check, `operations/registry.go:253-262`; an operation without a permission is refused, `authz/authz.go:409-411` |
| SRV-2 | A user reaches nothing in a project they are not in, and does not learn what is there. | The project is checked before the host is looked up, `operations/interceptors.go:178-205`, `214-243`, `267-280`; ownership, `authz/authz.go:541-560` |
| SRV-3 | Each permission allows what [permissions](../permissions.md) says and no more, over REST, WebSocket and MCP. | One permission for each operation, checked for all three, `operations/registry.go:253-262`. Tests call every route and every tool as each kind of caller, `internal/server/access/matrix_test.go`, `internal/server/access/mcp_test.go` |
| SRV-4 | Nobody gives a role, token or account more than they hold. Only a server admin makes another one. | `authz/grants.go` (`holdsGrants`, `holdsServerGrants`); `operations/ops_account_tokens.go:119-132` |
| SRV-5 | A token does no more than its owner may do now. A changed role, a password reset by an admin and a revocation take effect at once. | `authn/verifier.go:85-90`, `142-156`; `operations/ops_users.go:347-364` |
| SRV-6 | Guessing passwords is slow, from many addresses too. | Limits for each user name, each address and, for changing a password, each session, `api/login_rate.go:12-45`. The replicas of a cluster count together ([several replicas](multi-replica.md), #505). Passwords are stored with bcrypt, `user/user.go:58-62` |
| SRV-7 | The first-run secret stops working once a user exists. | `api/auth.go:79-91`, `227-230` |
| SRV-8 | Paths, archives, uploads, searches and oversized requests cannot leave their place or run something. | A body has a limit, `api/body_limit.go:55-90`. Tests send hostile input to every route, `internal/server/access/input_test.go` |
| SRV-9 | Secrets do not appear in logs, errors, traces, exports or the activity log. | A test looks for planted secrets in answers, logs, traces, the activity log and the database, `internal/server/access/secrets_test.go`. |
| SRV-10 | One user, or somebody without an account, cannot stop the server for others. | Limits for the size of a body and the time to send it, `api/body_limit.go:55-90` ([limits](../api.md#limits)). Without a session they are smaller, `internal/server/access/body_test.go`. See R-17 |
| SRV-11 | With a second factor, the password alone gives no session, and codes cannot be guessed or used twice. Where it is required, a session without one can only set it up. | The code is checked, counted and used up in one write transaction, `operations/second_factor_check.go`; refused at sign-in and in `authz`, `api/rbac.go` (`admit`), `authz/token_scope.go` (`mustSetUp`). See [the design](second-factor.md) and R-21 |
| SRV-12 | Somebody with a stolen session or token of an administrator cannot make another administrator, take one over or away, or get the backup of the server, nor, with a session, make an access token, give one more rights, or give anybody else access. With a session alone nobody can guess at, use up or lock the codes of its user. | The password and a code are asked again, `operations/confirm.go`; the transaction of the change decides whether it is needed; tokens are refused, `internal/server/access/confirm_test.go`. For access tokens and for ordinary people an answer counts 5 minutes, by a receipt for this session (`internal/confirmation`), kept in the memory of the page; `confirm_tokens_test.go`, `confirm_people_test.go`. Left: an access token with `admin:users` that is stolen creates ordinary users until it is revoked. See [the design](second-factor.md#sessions-tokens-and-other-ways-in) and [its part for tokens](confirm-identity.md) |

### Web UI (A1, A2, A4)

| Id | What must hold | Protected by |
|---|---|---|
| WEB-1 | Text from hosts, plugins and other users never runs as code in a browser. | React escapes it and no text is set as HTML; content security policy, `api/security_headers.go:25-36`; host reports use an escaping template and a sandbox, `hostreport/hostreport.go:30`, `api/host_report.go:176` |
| WEB-2 | Another web site cannot act for a signed-in user. | The token is sent in a header, not a cookie, `api/rbac.go:87-97`; live events take a one-shot ticket, which only a signed-in page can get, `api/websocket.go:25-44`; terminals take the token itself and refuse other origins, `api/ws_origin.go:32-37` |
| WEB-3 | A preview link opens one file, for 5 minutes. | `api/preview_token.go:35`, `62-100` |
| WEB-4 | Live events reach only those who may see them. | `api/notify_hub.go:279-302` |

### MCP (A2, A6)

| Id | What must hold | Protected by |
|---|---|---|
| MCP-1 | A tool checks what the REST API checks: the owner's permissions within the token's scopes. | The same operations, `mcpserver/server.go:148-170`, `authz/token_scope.go` (`CheckScope`) |
| MCP-2 | Running commands, collecting on demand and unmasked values are off until the operator of the server turns them on. | `mcpserver/server.go:28-41`, `136-141`, `194-196` |
| MCP-3 | Text from hosts is marked as untrusted data. | `mcpserver/server.go:130-134`; `mcpserver/tools.go:16-22` |

Marking does not stop an AI client from following such text (R-5).

### Agent link and enrollment (A1, A4, A7)

| Id | What must hold | Protected by |
|---|---|---|
| LINK-1 | An agent talks only to a server with the key it was given, also behind a proxy that ends TLS. | `link/noise.go:3-30`; `link/noise_handshake.go:136-139` |
| LINK-2 | A link needs a certificate of the project's CA that was issued, not revoked and not expired, and its private key. | `authn/agent.go:53-70`, `92-147` |
| LINK-3 | An agent enrolls only with a valid token. By default a token works once and for one hour. | `enrollment/enrollment.go:46`, `102-125`, `282-290`; `authn/agent.go:182-191` |
| LINK-4 | By default a new host does nothing until a person approves it. | `settings/keys.go:144-148`; `operations/ops_agents.go:97-105`. An agent whose host is not recorded waits too, `operations/ops_agents.go:218-244`. Checked again while the link is open, `operations/ops_agent_link.go:540-565` |
| LINK-5 | Revoking a certificate ends its link, within 2 minutes at the latest. | [Agent link](../agent-link.md) |
| LINK-6 | Only a replica with the shared secret joins the channel between servers. | `link/replica.go:42-113` |
| LINK-7 | With a [join key](join-key.md) (#680, off by default, no approval) a new host enrolls only with the server of the key. A stranger in its network learns nothing of the key or project; the host in between learns only that it is a key of its project. | `joinkey/proof.go`, `relay/join.go`, `relay/joiner.go`. Newer than the review of this document: reviewed on 2026-12-25 at c8b903b9 and 38602da4, the repairs at 3d1acf36 |

### Agent (A4, A7)

| Id | What must hold | Protected by |
|---|---|---|
| AGT-1 | A compromised host acts only as itself: not on other hosts, other projects or as a user. | An agent may open streams for its own logs, measurements and certificate only, `operations/ops_agent_link.go:436-456`; `authz/authz.go:597-613` |
| AGT-2 | What a host sends cannot crash the server or fill it. | Frames are at most 1 MiB, `link/framing.go:20-26`; an agent has at most 8 streams of its own open, `operations/ops_agent_link.go:231-245`; log limits for each agent, `logingest/hub.go:34-56`. The parsers are fuzzed, `link/fuzz_test.go` |
| AGT-3 | Other users of a host cannot read the agent's key. | Directory 0700, files 0600, `agent/identity.go:62-91` |
| AGT-4 | Whoever makes an agent end can delete nothing on the host but the agent, and is known. Newer than the commit above, so without line numbers. | It takes `hosts:manage`; the server sends stop or remove and no path, `proto/v2/agent_end.proto`. The agent deletes by a list of its own, follows no links and removes only empty directories, `agent/ending/files.go`. Each time is in the activity log, `operations/ops_host_end.go`. No AI tool and no plugin has it |

### Port forwarding (A1, A2, A4)

Newer than the commit above, so without line numbers. The model in detail:
[port forwarding](port-forwarding.md).

| Id | What must hold | Protected by |
|---|---|---|
| FWD-1 | It is off until a server admin and an admin of the project turn it on, and then takes `tunnels:open`. A token needs that scope written in it. | `settings/keys.go`; `operations/ops_tunnels.go` |
| FWD-2 | A connection leads only where the project's list allows, whatever a name resolves to. The host itself and cloud metadata each need an entry of their own kind. | The agent checks the address that it dials, `forward/address.go`, `forward/dial.go`; the server checks each address that the agent reports against the list as it is now, `operations/tunnels.go`. A compromised agent can report a wrong one, see R-19 |
| FWD-3 | The code for the WebSocket works once and for a minute, and gives no more than whoever asked for it may do now. | Only its hash is stored, `storage/tunnels.go`; everything is checked again when it is used, `operations/ops_tunnels.go`; attempts are limited by address, `api/handler_tunnels.go` |
| FWD-4 | A tunnel ends with the access: at once after a change, and within 15 s without news of one. If nothing can be checked, it ends within 30 s. | `operations/tunnels.go` |
| FWD-5 | Who connected where is in the activity log before the first byte, or there is no connection. | `operations/tunnel_audit.go` |
| FWD-6 | One user cannot use up what a host or the server can carry, and neither a client nor an agent can make the server store or read more than a little. | Limits of tunnels, connections and of what one tunnel keeps in memory (96 MiB), a short header, and a short refusal with a known code, `operations/tunnels.go`, `forward/open.go` |
| FWD-7 | The CLI sends its token or code only encrypted, or within its own machine. | `internal/cmd/cli/plugin_install_client.go` |

### Direct connections (A1, A2, A4)

Newer than the commit above, so without line numbers. The model in detail:
[direct connections](direct-connection.md).

| Id | What must hold | Protected by |
|---|---|---|
| DIR-1 | It is off until a server admin and an admin of the project turn it on. It gives no right: only a download or an upload that the server already allowed can ask for it. | `operations/ops_direct.go`; `api/handler_file_direct.go` |
| DIR-2 | The host does only what the server ordered, for one file and as the same user of the host. The computer says only from which byte. | `agent/direct.go`; `proto/v2/direct.proto` |
| DIR-3 | Each side talks to the other alone, and nobody on the way reads or changes a byte. | TLS 1.3 with a key that each side made for this copy and the server passed on, `direct/quic.go` |
| DIR-4 | It ends with the access, the switches or the link to the server. | The host ends it with the stream of the order; the server ends that, `api/handler_file_direct.go` |
| DIR-5 | A user cannot make a host send much to an address that they name. | Small signed packets for a few seconds, to at most 16 addresses, none of them loopback, link-local or with a port below 1024, also when a packet comes from there. Nobody is told whether an address answered. `direct/addresses.go`, `direct/punch.go` |
| DIR-6 | The server has the entry of the transfer before the first byte. The activity log says when a computer connected, and from which address. | `api/handler_file_direct.go` |

### Plugins (A4, A5)

The model in detail: [plugin security](../plugins/SECURITY.md).

| Id | What must hold | Protected by |
|---|---|---|
| PLG-1 | Code or a manifest that its publisher did not sign does not run. Both are checked by the server, when installed and at each load. | One signature for both, `pluginbundle/package.go:73-99` (#568); `api/plugin_sync.go:156-165`; `agent/plugin/install.go:141-148`; `agent/plugin/loader.go:92-99`. Plugins signed the old way, over the code only, are refused |
| PLG-2 | A plugin has no files, commands or network of its own, only the agent's functions. | `agent/plugin/loader.go:101-133` |
| PLG-3 | Each of these functions stays within what the manifest lists and a person granted. | Commands and their environment, `agent/plugin/exec_allow.go:28-60`, `agent/plugin/exec_env.go:26-71`; files are opened without following links again, `agent/plugin/host_fs_at.go`; at most 128 open handles, `agent/plugin/handle_limit.go:9-20` |
| PLG-4 | A new server refuses publishers it does not trust. | `settings/keys.go:149-153`; `operations/ops_plugins_install.go:89-125` |
| PLG-5 | An upgrade that asks for more waits for approval. | `operations/ops_plugins_install.go:216-221` |
| PLG-6 | Nobody else can sign as the publisher of the built-in plugins. | The key is compiled into the agent, `pluginbundle/system_publisher.go:14-40`, `agent/plugin/publisher_pin.go` |
| PLG-7 | Each built-in plugin asks only for what it needs. | A test compares what each asks for with the functions it uses, `agent/plugin/sysplugin_need_test.go` |

### Upgrades, installers and releases (A5, A7)

| Id | What must hold | Protected by |
|---|---|---|
| SUP-1 | An agent upgrades itself only to a signed and newer version. | `agent/upgrade_stream.go:342-357`; `agent/upgrade_version.go:36-56` |
| SUP-2 | A server that fetches agents from the official release hands out only signed ones. | `releases/client.go:131-165`; `releases/agentstore.go:284` |
| SUP-3 | The agent's install script runs only the file its server lists. | SHA-256, `core/install_script.go` (`posixVerifyFunc`) |
| SUP-4 | An install link works once by default. | `core/install_script.go` (`serveInstallScript`) |
| SUP-5 | What a user installs from a release is what the maintainer built. | `scripts/install.sh:83-99` checks the signature of the checksums with OpenSSL 3. Without it, it warns, or refuses with `PLATYPUS_REQUIRE_SIGNATURE=1` ([quickstart](../quickstart.md#1-get-the-binary)) |

### Database and object storage (A1, A4)

| Id | What must hold | Protected by |
|---|---|---|
| DATA-1 | A copy of the database without the KEK gives no CA key, link key, project secret or bulk command. | AES-256-GCM, `cryptobox/kek.go:164-191`, used in `pki/pki.go:195`, `linkkey/linkkey.go:120`, `storage/project_secrets.go:113`, `storage/bulk_tasks.go:729-738` |
| DATA-2 | It gives no usable token either. | Only hashes are stored, `authn/verifier.go:126`, `enrollment/enrollment.go:121-122` |
| DATA-3 | On the server's machine, only the server's account reads its data. | Directory 0700, `internal/server/run.go:71-85`; SQLite files 0600, `storage/db.go:102-112`, `storage/private_unix.go:19-60` |

### Outgoing messages (A2, A3)

| Id | What must hold | Protected by |
|---|---|---|
| OUT-1 | A channel cannot be used to reach the server's own network. | Internal addresses are refused when the channel is saved and again when connecting. No redirects. The operator of the server can allow addresses with `--allow-internal-address` or set a proxy with `--alert-channel-proxy`. `notify/webhook.go:120-134`, `173-209`, `246-265` |
| OUT-2 | The full address of a channel, often a secret itself, and its signing key are not shown again, and are not in errors or the activity log. | Stored encrypted, `storage/alert_channels.go:81-92`; `operations/ops_alert_channels.go:246-253`, `337-350`; `notify/webhook.go:136-168` |
| OUT-3 | A receiver can check that a message is from this server and not an old one. | Signature with a time, for the kinds that have a signing key, `alerts/channel_kinds.go:164-174` |
| OUT-4 | Terminal text goes to an LLM only if the project turned summaries on. | `recording/summarise.go:71-80` |

## Accepted risks

These are known, and v2.0.0 is released with them. The owner accepted each
of them on 2026-12-23. The index of the official plugin directory is signed
(R-8, #552).

| Id | Risk | What an administrator can do |
|---|---|---|
| R-1 | A compromised server controls all of its hosts. | Keep the UI and API off the internet. Run agents without root where that is enough. |
| R-2 | `hosts:exec` is the agent's account, and `files:read` its files. | Give them for few projects. |
| R-3 | Root on a host gets around the plugin sandbox and can lie about the host. | Treat what a host reports as its own claim. The command that starts a stopped agent and its user come from the agent too: read it before you run it. |
| R-4 | Bulk output, recordings and what is collected are stored unencrypted. Recordings hold what was typed, passwords included; reading that needs `recordings:read-input`, which only admins have by default. Bulk tasks, recordings, reports, alerts, login events and the activity log are kept for ever by default (`settings/keys.go:79-161`). | Set the retention settings, or turn recording off. Protect backups like the hosts' credentials. |
| R-5 | Text from a host can mislead an AI client, and what the client reads goes to its model provider. The server cannot ask a person to confirm. | Give narrow tokens. Leave `--mcp-allow-exec` off. |
| R-6 | Command history is not masked unless the policy says so. | Set the [inventory policy](../host-inventory.md) to `masked` or `disabled`. |
| R-7 | Without `--ca-kek` or `--ca-kek-file`, the KEK is beside the data it protects. | Set it, and back it up in another place. |
| R-8 | The signed index of the official plugin directory has no end date, so whoever controls the website can keep a withdrawal from reaching servers. Whoever steals the signing key (R-10) can also offer plugins. An index of your own may be unsigned, and an agent takes a new publisher key the first time it sees it; the server decides. | Read the capabilities before installing. Leave the directory off if you do not need it. |
| R-9 | A plugin that may run a command chooses its arguments, though not the variables that change what code runs. `docker` or `journalctl` in a root agent is worth much more than its name says. So is `smartctl`, which the hardware collector may run: the plugin only reads with it, but `smartctl -s off` would switch SMART off in a disk. | Grant `exec` with care. |
| R-10 | Whoever steals a signing key can sign for every agent that trusts it. A new key needs a new agent. | None. The keys stay off servers and CI. |
| R-11 | The checksum in an install script comes over the same connection as the script. The commands that skip TLS verification trust the network for that one download. | Use a trusted certificate and the checked commands. |
| R-12 | The machine id is what the agent says, so whoever has a token can make a host look like one that is offline, installed again. The server offers to replace that one, and never does it by itself. | Before you choose **Replace**, make sure that the machine was installed again. |
| R-13 | The start-up enrollment token of the configuration has no expiry and no limit of uses by default. | Set its limit and expiry, or leave it unset. |
| R-14 | Metrics and profiles have no sign-in. By default they are on the loopback address, in the network of Compose, or inside the cluster. | Do not publish that port. |
| R-15 | Removing secrets before an LLM summary is best effort. | Leave summaries off for sensitive projects. |
| R-16 | Alert messages name hosts, accounts and addresses to the service that receives them. A project admin chooses that service. | Limit `alerts:manage`. |
| R-17 | An operator can overload their own server or hosts. | None. |
| R-18 | An entry in a project's list of forwarding targets that covers a cloud metadata address, such as `0.0.0.0/0`, gives every operator of the project the cloud credentials of its machines. Accepted with the design (#491): the settings and the activity log show it, nothing prevents it. | List only the addresses you need. Give cloud machines no role they do not need. Start the agent with `--no-forwarding` where nobody needs it. |
| R-19 | A compromised agent can connect a tunnel elsewhere than it reports, and so can answer in place of the target. Its host is lost anyway (A4). | Use services that prove who they are, with TLS or SSH, also through a tunnel. |
| R-20 | The local port of a tunnel (`-L`) asks for no password: other users of the computer reach it, and web pages in a browser there can send requests to it and, by DNS rebinding, read answers. As with `ssh -L`. | End a tunnel that is not needed. Take care with services that ask for no password. |
| R-21 | A false sign-in page can ask for password and code and use both at once. Where a second factor is required, whoever has the password of a user who has not set one up yet can do so first. An access token works without a code, but takes one to make. | Require it early; *Admin → Users* shows who has none. Revoke tokens that are not needed. |
| R-22 | A right password without the code of the second factor leaves no row in the activity log. Accepted: the page always asks in two steps, so every sign-in would leave such a row and hide the ones that matter. | Look at failed sign-ins with a wrong code: whoever made them had the password. Change it. |
| R-23 | Whoever has the password of a user can keep the codes of that user's app locked with wrong ones, for up to 24 hours at a time. Accepted: a limit that they could not reach would not stop guessing. | Sign in with a recovery code, which works all the same, and change the password. Or an administrator removes the second factor. |
| R-24 | With direct connections on, whoever may copy a file learns the addresses of its host, and the host theirs. The private ones too: they are passed on when both name the same public address, and a computer can always claim that. | Leave the switch off for a project whose hosts' addresses are to stay hidden, or start the agent with `--no-direct`. |

## What the review tested

A row says that a test checks it with every `go test`, or that generated
input was tried, not that it has no fault. Claims that are not listed have
other tests or were only read. No outside party took part.

| What | Where |
|---|---|
| Every route and every MCP tool has a rule for who may call it; each kind of caller is refused without the permission; objects of another project are not found; a lost role ends the access at once (SRV-1 to SRV-5, MCP-1) | `internal/server/access/rules_test.go`, `matrix_test.go`, `mcp_test.go` |
| Hostile and oversized input to the routes (SRV-8, SRV-10) | `internal/server/access/input_test.go`, `body_test.go`, `body_limit_test.go` |
| Secrets stay out of answers, logs, traces and plain columns of the database (SRV-9, DATA-1) | `internal/server/access/secrets_test.go` |
| Live events need a ticket; a terminal ends with the access (WEB-2, WEB-4) | `internal/server/access/open_test.go`, `terminal_test.go` |
| A tunnel ends with the access, on one server and on several replicas; a name that changes its address; the limits (FWD-1 to FWD-6) | `internal/server/access/tunnel_test.go`, `internal/operations/tunnels_test.go`, `internal/forward/address_test.go`, `forward_test.go` |
| A file goes directly only with both switches and a right to it; the key of another is refused; it ends with the access (DIR-1 to DIR-5) | `internal/operations/ops_direct_test.go`, `internal/api/handler_file_direct_test.go`, `internal/agent/direct_test.go`, `internal/direct/direct_test.go`, `internal/direct/punch_test.go` |
| Parallel guesses of a password (SRV-6) | `internal/server/access/open_test.go` |
| Codes used twice or guessed at the same moment, the lock, a lost key; every route with a session that must set up a second factor first (SRV-11) | `internal/server/access/second_factor_test.go` |
| Frames and handshakes of the link and of enrollment (LINK-1, LINK-3, AGT-2) | `internal/link/fuzz_test.go` |
| Manifest, signature and imports of a plugin (PLG-1) | `internal/pluginbundle/fuzz_test.go`, `internal/plugincompat/fuzz_test.go` |
| Terminal recordings, install bundles, continued uploads | `internal/llm/fuzz_test.go`, `pkg/installbundle/fuzz_test.go`, `internal/resumable/fuzz_test.go` |

`scripts/task fuzz` runs the generated input for as long as you like; in
the review it ran for minutes.
