// Written by scripts/api_types from docs/swagger.json; DO NOT EDIT.
// Is a type wrong, correct it in Go and run `task gen -- swagger`.

import type { Answer, Http } from "./http.ts";
import type * as t from "./types.gen.ts";

/** Every operation of the REST API, with the name of its operationId. */
export class Operations {
    readonly #http: Http;

    constructor(http: Http) {
        this.#http = http;
    }

    /**
     * Accept changes of watched files
     * Makes the versions with these ids the ones that later scans compare with, and ends
     * the alerts about them. All or none: 409 when one of the files changed again. It
     * changes nothing on the host. Needs inventory:accept.
     */
    acceptFileChanges(pid: string, hid: string, body: t.AcceptFileChangesRequest): Promise<t.FileChangesAccepted> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/file-integrity/accept`, { body });
    }

    /**
     * Accept a change on all hosts
     * Accepts the new state of a path on every host of the project that has it now. It
     * changes nothing on the hosts. Needs inventory:accept.
     */
    acceptFileGroup(pid: string, body: t.AcceptFileGroupRequest): Promise<t.FileChangesAccepted> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/file-changes/accept`, { body });
    }

    /**
     * Acknowledge alerts
     * Needs alerts:ack. All or none: an id that names no alert of the project, or
     * one of a kind the caller may not read, is a 404. Alerts that are not open
     * stay as they are and are not counted. Acknowledging finishes an alert about
     * something that happened (an SSH key, a login); one about a finding or an
     * offline host stays acknowledged until that ends.
     */
    acknowledgeAlerts(pid: string, body: t.AlertAcknowledgeRequest): Promise<t.AcknowledgedAlerts> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alerts/acknowledge`, { body });
    }

    /**
     * Add a member, or change their role, the end of their access or their hosts
     * Name the user by user_id or by username; by username only somebody who is
     * not a member yet. The caller must hold every permission of the role, and
     * of the role the member has; one whose own access ends gives and changes nothing
     * that lasts longer. With ends_at the access ends by itself. With host_tags the member
     * sees only the hosts with all of these tags, and what is about the whole project is
     * refused. A new member, a wider role, a later end or other hosts answer
     * confirmation_required to a signed-in session without the header
     * X-Platypus-Confirmation: see confirm_identity. Needs projects:settings.
     */
    addProjectMember(pid: string, body: t.AddMemberRequest): Promise<void> {
        return this.#http.none("POST", `/api/v1/projects/${encodeURIComponent(pid)}/members`, { body });
    }

    /**
     * Read system information of an agent
     * What the agent reports about its host now: hardware, system, load and
     * addresses. Needs hosts:read.
     */
    agentSysinfo(pid: string, agentId: string): Promise<t.SysInfoResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/sys`);
    }

    /**
     * Choose whether the server's channels are told of accounts and rights
     * Needs admin:settings, and activity:read to turn it on. It answers ask_account_events of the list of the channels, once
     * for the server. With on, every channel of the server is told of a new administrator, of a second factor or passkeys that
     * somebody else removed, of access tokens with wide rights, of administrators who sign in from a new network and of many
     * failed sign-ins. A channel can leave out any of them afterwards.
     */
    answerAccountEvents(body: t.AnswerAccountEventsRequest): Promise<t.AnsweredAccountEvents> {
        return this.#http.json("POST", `/api/v1/admin/alert_channels/account_events`, { body });
    }

    /**
     * Approve a host
     * Its agent may connect from now on. A rejected host can be approved too.
     * Needs hosts:manage.
     */
    approveHost(pid: string, hid: string, body?: t.ApprovalDecisionRequest): Promise<{ status?: string }> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/approve`, { body });
    }

    /**
     * Archive a host
     * Takes the host out of the lists. Its recordings, scans and transfers stay,
     * and it can be restored. Archiving it again changes nothing. Needs
     * hosts:manage.
     */
    archiveHost(pid: string, hid: string, body?: t.ApprovalDecisionRequest): Promise<{ status?: string }> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}`, { body });
    }

    /**
     * Create the first administrator
     * Works once, on a server without users, with the secret from its data
     * directory. Signs the new administrator in.
     */
    bootstrap(body: t.BootstrapRequest): Promise<t.LoginResponse> {
        return this.#http.json("POST", `/api/v1/auth/bootstrap`, { body });
    }

    /**
     * Get the list of revoked certificates
     * An RFC 5280 list, as DER or PEM. Needs projects:pki.
     */
    buildCrl(pid: string, query?: BuildCrlQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/crl`, { query });
    }

    /**
     * Check whether hosts reach an address and port
     * Each host looks the name up, connects to every address it leads to (at most
     * 8) and, with tls, reads the certificate. It sends no data. The answer is the
     * stored bulk task, kind connect_check, at once; the result of each host is in
     * connection of /projects/{pid}/bulk_tasks/{id}/hosts. A host has succeeded when
     * an application could use the connection. Otherwise its code is name_not_found,
     * name_lookup_failed, connection_refused, timeout, unreachable, tls_failed or
     * certificate. At most 500 agent_ids, one address and one port. A host takes at
     * most 15 seconds. Needs hosts:exec. Rate limited.
     */
    bulkConnect(pid: string, body: t.BulkConnectRequest): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/connect`, { body });
    }

    /**
     * Bulk command exec across N agents
     * Runs the same command on every agent_id in parallel: the program
     * command with args or, with "shell": true, the line command through
     * `sh -c`, on Windows hosts `cmd /c`.
     * ok=true means the agent ran the command and reported back; a
     * non-zero exit_code does NOT flip ok to false (that's a successful
     * round-trip with a structured "command failed" outcome). Use the
     * `error` field to detect transport / agent_offline failures
     * (an offline agent's error starts with "agent_offline:").
     * Limits: at most 500 agent_ids (else 400); timeout_ms defaults to
     * 30000 and is lowered to at most 300000; each host's stdout and stderr
     * are clipped to 16 KiB (see *_truncated and *_bytes).
     * selector is recorded in the activity log only. An agent_id named
     * twice runs the command once and gets a row each time.
     * The command (sealed; env values are deleted when it ends) and each
     * host's output (as sent) are stored as a bulk task: see
     * /projects/{pid}/bulk_tasks. With "async": true the call answers 202
     * with that task at once.
     */
    bulkExec(pid: string, body: t.BulkExecRequest): Promise<t.BulkExecResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/exec`, { body });
    }

    /**
     * Install one plugin on many agents
     * Installs one build on every agent_id, four at a time, and returns each
     * agent's outcome. The build is uploaded once (source inline: the fields
     * of the single-agent install) or fetched once from the marketplace
     * (source marketplace: plugin_id and version), or read from the server (source
     * system: a plugin that comes with it). Per-agent outcomes never
     * fail the call: an agent that cannot run the build is "incompatible"
     * (code needs_agent_upgrade or unsupported_plugin), one not connected is
     * "offline". At most 500 agent_ids; every one must be in the project and
     * the caller needs plugins:manage there. selector is recorded in the
     * activity log only. The publisher key is vetted once, before any agent
     * gets the build. On an agent that already has the plugin the install is
     * an upgrade: a build that widens its scope is "needs_approval" unless
     * confirm_scope_change and that agent's scope_digest are sent (#475).
     * The install is stored as a bulk task (kind plugin_install), see
     * /projects/{pid}/bulk_tasks, and goes on when the caller disconnects or
     * the server stops. With "async": true the call answers 202 with it at once.
     * With "dry_run": true nothing is sent or stored: an agent that would get the
     * build is "ready", with the scope_change if it has the plugin.
     */
    bulkInstallPlugin(pid: string, body: t.BulkInstallRequest): Promise<t.BulkInstallResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/install_plugin`, { body });
    }

    /**
     * Bulk plugin RPC across N agents
     * Dispatches the same plugin_call to every agent_id in parallel.
     * Per-agent failures (offline / app error) appear in the corresponding
     * result row's `error` field; the HTTP status is 200 unless the request
     * body itself was malformed (400) or one of the listed agents is not in
     * the project (403).
     * Needs rpc:invoke, and for a method of a system plugin the permission of
     * the matching operation too (docs/permissions.md). A method whose result
     * the inventory policy masks, or that only the server calls, is a 403.
     * What is done to a service goes on when the client leaves; get_inventory_status shows it.
     */
    bulkPluginCall(pid: string, body: t.BulkPluginCallRequest): Promise<t.BulkPluginCallResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/plugin_call`, { body });
    }

    /**
     * Bulk sysinfo snapshot across N agents
     * Returns hostname / os / arch / kernel / cpu / memory / load /
     * process_count / uptime per agent. Slim projection of the per-agent
     * sys_info RPC; ~5x smaller wire payload than embedding the full
     * SysInfoResponse per row.
     */
    bulkSysinfo(pid: string, body: t.BulkSysInfoRequest): Promise<t.BulkSysInfoResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/sys_info`, { body });
    }

    /**
     * Add or remove one tag on many hosts
     * Adds the tag to every host in host_ids (at most 500), replacing the
     * value of an existing key, or with remove set removes the key from them.
     * All or nothing: if one of them is archived or not in the project,
     * nothing changes and the answer is 404. changed counts the hosts whose
     * tags changed. Needs hosts:annotate.
     */
    bulkTagHosts(pid: string, body: t.BulkTagHostsBody): Promise<t.BulkTagHostsResult> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/bulk/tags`, { body });
    }

    /**
     * Cancel a bulk task
     * Hosts not started yet are cancelled. Running hosts finish: what was
     * already sent to an agent cannot be stopped. Cancelling a finished
     * task changes nothing.
     * Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
     */
    bulkTaskCancel(pid: string, id: string): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(id)}/cancel`);
    }

    /**
     * Get a bulk task
     * With its counts per host state and code, and what was asked for: for a
     * command, the command, args, cwd, timeout_ms, the interpreter of a script and the names of its
     * environment variables (never their values); for an agent upgrade, the
     * target; for a plugin, its version, digest, grant and approval.
     * Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
     */
    bulkTaskGet(pid: string, id: string): Promise<t.BulkTaskView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(id)}`);
    }

    /**
     * Get one host of a bulk task
     * As in the list. A command adds result, the row a bulk exec call returns
     * for the host: exit_code,
     * and stdout and stderr (base64, each cut to 16 KiB), as the host sent
     * them, unmasked.
     * Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
     */
    bulkTaskHost(pid: string, id: string, seq: number): Promise<t.BulkTaskHostResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(id)}/hosts/${encodeURIComponent(seq)}`);
    }

    /**
     * List a bulk task's hosts
     * In request order. A host that ran a command has its exit_code and the first
     * 200 bytes of its output (stderr if it failed and wrote any, else stdout), an
     * agent upgrade its progress (upgrade), a plugin install or upgrade its outcome (plugin).
     * Host states: queued, running, succeeded, failed, offline (nothing was
     * sent), cancelled (nothing was sent), unknown (the server stopped or lost
     * the agent after it may have sent the request, which may have taken effect).
     * Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
     */
    bulkTaskHosts(pid: string, id: string, query?: BulkTaskHostsQuery): Promise<t.BulkTaskHostsResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(id)}/hosts`, { query });
    }

    /**
     * List bulk tasks
     * Newest first. Lists only the kinds of task the caller may run
     * (exec, package_check, package_install and those of SSH keys need hosts:exec, agent_upgrade
     * hosts:upgrade, plugin_install and plugin_upgrade plugins:manage, host_report hosts:read);
     * others are left out.
     */
    bulkTaskList(pid: string, query?: BulkTaskListQuery): Promise<t.BulkTasksResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks`, { query });
    }

    /**
     * Restore the files a bulk task replaced
     * Puts the old files of a task of kind ssh_key_add, ssh_key_remove or file_send back, on
     * the hosts that kept a copy. A file that was changed since stays as it is, with the code
     * changed_since or target_changed. The answer is a bulk task of kind ssh_key_restore or
     * file_restore. Needs the permission for the kind of the task: hosts:exec for keys,
     * files:write for a file.
     */
    bulkTaskRestore(pid: string, id: string): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(id)}/restore`);
    }

    /**
     * Retry a bulk task
     * Starts a new task (retry_of names the old one) on the hosts in the
     * given states: failed and offline by default, for a deletion also cancelled. On unknown hosts it may
     * have taken effect already, so they are repeated only when named. codes
     * narrows it further. For a plugin task, confirm_scope_change with a
     * scope_digest approves that change and repeats only the hosts waiting for
     * it; without them the approval of the first task still counts. The same
     * plugin build is sent again. A task that deletes files or moves them to the
     * trash is retried only once: retried_as names the task to go on from.
     * Needs the permission for the kind of the task, as in the list: hosts:exec is that of commands.
     */
    bulkTaskRetry(pid: string, id: string, body?: t.BulkTaskRetryRequest): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(id)}/retry`, { body });
    }

    /**
     * Upgrade one plugin on many agents
     * Upgrades (or rolls back) plugin_id to a marketplace version on every
     * agent_id, four at a time, each keeping its own grant. The build is fetched
     * and its publisher vetted once. Per agent: up_to_date (already runs the
     * version), needs_approval (the change widens the plugin's scope; nothing
     * sent; scope_change carries the change and its digest), failed with code
     * plugin_not_installed, incompatible, offline, or the install outcome.
     * confirm_scope_change approves one exact change: it needs scope_digest, and
     * only agents whose change has that digest are upgraded. At most 500 agents.
     * The upgrade is stored as a bulk task (kind plugin_upgrade), see
     * /projects/{pid}/bulk_tasks, and goes on when the caller disconnects or
     * the server stops. With "async": true the call answers 202 with it at once.
     */
    bulkUpgradePlugin(pid: string, body: t.BulkPluginUpgradeRequest): Promise<t.BulkInstallResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/upgrade_plugin`, { body });
    }

    /**
     * Cancel a resumable plugin job
     * Stops a running or paused job and aborts its in-flight segment. The
     * latest result is kept. Cancelling a finished job returns 409.
     */
    cancelResumableJob(pid: string, jid: string): Promise<t.ResumableJobResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-jobs/${encodeURIComponent(jid)}/cancel`);
    }

    /**
     * Cancel a transfer that runs
     * Needs files:write.
     */
    cancelTransfer(pid: string, id: string): Promise<void> {
        return this.#http.none("POST", `/api/v1/projects/${encodeURIComponent(pid)}/transfers/${encodeURIComponent(id)}/cancel`);
    }

    /**
     * Check the document of a role or a token
     * Changes nothing. The body is the document as somebody wrote it, also one with
     * mistakes. The answer is the one saving would give, with every problem and its
     * line. With role or token it is a change of that one. A role needs admin:roles, a
     * token a signed-in session.
     */
    checkAccessDocument(body: Record<string, unknown>, query?: CheckAccessDocumentQuery): Promise<t.AccessCheckJSON> {
        return this.#http.json("POST", `/api/v1/access/check`, { body, query });
    }

    /**
     * Compare the host's programs and libraries with their packages now
     * Has the package manager read every installed file, which can take
     * minutes, and stores which programs and libraries differ, as items of the types
     * file_check and changed_file. They stay until the next check. A check that
     * fails or takes over 4 minutes stores nothing. It goes on when the client leaves. Rate limited.
     */
    checkHostPackageFiles(pid: string, hid: string): Promise<t.PackageFileCheck | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/package-audit/check-files`);
    }

    /**
     * End your terminal
     * Ends a terminal that you opened with keep=true, on whatever device.
     * Needs a sign-in, not an access token, and hosts:exec. A command line has the one of
     * exchange_terminal_code.
     */
    closeTerminal(pid: string, id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/terminals/${encodeURIComponent(id)}`);
    }

    /**
     * Comment on an alert
     * Needs alerts:ack. Whoever may read the alert reads the comment. It is plain
     * text and cannot be changed, only deleted. An alert may have 100.
     */
    commentAlert(pid: string, id: string, body: t.CommentAlertRequest): Promise<t.AlertCommentView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alerts/${encodeURIComponent(id)}/comments`, { body });
    }

    /**
     * Compare hosts side by side
     * One section of 2 to 10 hosts of the project, from what is stored about
     * them, one row per item and one cell per host. A row is different, missing
     * (a host is known not to have it), hidden (a value is masked, so nothing is
     * said about it), unknown (the data does not say) or same;
     * rows come in that order, then by kind, group and name. Hosts without data
     * are listed with collected=false and do not count. Values are cut at 4 KiB
     * and 20 a cell, and a page at about 4 MiB. Facts and tags need hosts:read as
     * well; packages, services and listeners need rpc:invoke.
     * @param host Host IDs, 2 to 10 (repeatable)
     * @param section facts | tags | environment | processes | ssh | packages | services | listeners
     */
    compareHosts(pid: string, host: string[], section: string, query?: CompareHostsQuery): Promise<t.Comparison> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/compare`, { query: { host: host, section: section, ...query } });
    }

    /**
     * Audit the configuration files of a host
     * Starts a resumable job that looks for secrets and unsafe settings, and answers
     * it: get_resumable_job says how it goes, and get_config_audit has the result once
     * it is done. Naming auditors or categories runs only those and keeps what the
     * others found last. Needs hosts:scan.
     */
    configAudit(pid: string, hid: string, body?: t.ReauditRequest): Promise<t.ResumableJobResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/config-audit`, { body });
    }

    /**
     * Confirm who you are
     * Making an access token, giving one a new secret or more rights, signing a command line
     * in, and giving other people access (a new user or member, an invitation, a new password,
     * more rights, the end of a second factor) answer 403 confirmation_required with
     * confirm_at in a session without a confirmation. Send the password of
     * your account here, with a code if you have a second factor, or a passkey. The answer goes
     * into the header X-Platypus-Confirmation of those requests; it counts for five
     * minutes, in this session only, and ends when your password or second factors change.
     * Signing in with a password or a passkey gives one too. A change to an administrator takes
     * the password in its own request instead, and answers without confirm_at.
     */
    confirmIdentity(body: t.ConfirmBody): Promise<t.ConfirmResponse> {
        return this.#http.json("POST", `/api/v1/account/confirm`, { body });
    }

    /**
     * Last lines of a container's log
     * Reads the last lines from the host now, oldest first, from Docker or Podman. Nothing
     * is stored. To follow the log, ask again with the time of the last line as since and
     * replace the lines from that time on. A line is cut at 8 KiB, and all together have
     * at most 2 MiB. Escape sequences and control characters are removed. A masked
     * inventory policy masks the secrets it recognizes; others stay. Needs files:read. Rate
     * limited.
     */
    containerLogs(pid: string, hid: string, cid: string, query?: ContainerLogsQuery): Promise<t.ContainerLogs> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/${encodeURIComponent(cid)}/logs`, { query });
    }

    /**
     * Count the recordings that are older than some days
     * Of all projects. As recordings.retention_days they are what it deletes within the hour.
     * Needs admin:settings.
     * @param days Older than this many days
     */
    countOldRecordings(days: number): Promise<t.OldRecordings> {
        return this.#http.json("GET", `/api/v1/admin/old-recordings`, { query: { days: days } });
    }

    /**
     * Create an alert channel
     * Needs alerts:manage. Rules send to it once they name it (channel_ids). kind, name and the
     * settings of the kind are required; it starts on. The settings are stored encrypted and never
     * returned. A URL must be https:// and lead to a public address, or to one that the
     * server's operator allowed with --allow-internal-address. A project may have 20.
     */
    createAlertChannel(pid: string, body: t.AlertChannelCreateRequest): Promise<t.AlertChannelView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels`, { body });
    }

    /**
     * Mute alerts for a while
     * Needs alerts:ack. Alerts open and end as always, but channels are not told until
     * the mute ends; then they hear of what is still open. host_id or tag says which
     * hosts, rule_id which rule; what is absent means all. A login after failed attempts
     * is told all the same unless its rule is named. A mute lasts 30 days at most, and
     * begins now or at most 30 days ahead. Without a rule it also holds back that hosts
     * go online or offline.
     */
    createAlertMute(pid: string, body: t.CreateAlertMuteRequest): Promise<t.AlertMuteView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alert_mutes`, { body });
    }

    /**
     * Create an alert rule
     * Needs alerts:manage and the permission to read what the kind watches. What is
     * absent is as in the built-in rule of the kind, so a kind whose built-in rule is
     * off starts off. A project may have 50 rules.
     */
    createAlertRule(pid: string, body: t.AlertRuleCreateRequest): Promise<t.AlertRuleView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alert_rules`, { body });
    }

    /**
     * Add a backup check
     * A path, which may have * and ?, or a systemd unit, with the hosts by tag and the limits. A
     * project has at most 50. Connected hosts are looked at within a minute. Needs
     * inventory:policy.
     */
    createBackupCheck(pid: string, body: t.SaveBackupCheckRequest): Promise<t.BackupCheck> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/backup-checks`, { body });
    }

    /**
     * Make a link for a display on a wall
     * Whoever has the link sees the big screen of the project, and nothing else. It works
     * while the caller may change the project, and ends for good after that or after
     * 90 days without use. A project can have 20.
     * Needs projects:settings, hosts:read and a signed-in session.
     */
    createDisplay(pid: string, body: t.CreateDisplayRequest): Promise<t.NewDisplayJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/displays`, { body });
    }

    /**
     * Make a report on a host
     * Answers at once with a bulk task of kind host_report, which makes one document with what
     * the server has stored about the host. The report has the id of the task and is there once
     * the task succeeded. One is made at a time; others wait. It is made with the permissions
     * that the caller has then. With an id chosen by the caller, a repeated request answers
     * with the same task. Nothing is read from the agent, so it works for an
     * offline or archived host. Each section needs the permission of its view; one the
     * caller may not see, left out or has no data is still named. Long lists are cut,
     * with their total and order. Commands and values of environment variables are only
     * in it when asked for; secrets in them are masked by pattern, whatever the host's
     * policy. A report never changes. Recorded in the activity log. Rate limited.
     */
    createHostReport(pid: string, hid: string, body?: t.CreateHostReportRequest): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/reports`, { body });
    }

    /**
     * Create an inspection
     * The checks are ssh_logins, ssh_keys, ssh_server, sudo, persistence, containers,
     * credential_files, exposed_services, certificates, allowed_ports, disk, hardware, updates, package_sources
     * and changed_files. Each takes max_age_hours (48, changed_files 720): older data does not count as passed. Those on findings
     * take severity (medium), allowed_ports takes ports, disk takes percent (90).
     * Needs alerts:manage, and for each check the permission to read its source.
     */
    createInspection(pid: string, body: t.InspectionFields): Promise<t.InspectionView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/inspections`, { body });
    }

    /**
     * Invite somebody with a link
     * Whoever opens the link chooses a user name and a password. It works once, for
     * seven days, and only while the caller may still give what is in it. The rights
     * needed are those of create_user. It cannot make an administrator. A signed-in session
     * answers confirmation_required without the header X-Platypus-Confirmation: see
     * confirm_identity.
     */
    createInvitation(body: t.CreateInvitationRequest): Promise<t.NewLinkJSON> {
        return this.#http.json("POST", `/api/v1/account-links`, { body });
    }

    /**
     * Create a join key
     * A new host that has it joins the project by itself, approved, with
     * platypus-agent join. The key is in the answer and is shown only this once.
     * Needs hosts:enroll, and projects:settings for a tag that decides which hosts a member sees.
     */
    createJoinKey(pid: string, body: t.CreateJoinKeyRequest): Promise<t.CreatedJoinKey> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/join-keys`, { body });
    }

    /**
     * Let a user set a new password with a link
     * It works once, for 24 hours, and replaces an earlier one. Nothing changes until it
     * is used; then the user is signed out everywhere and their tokens are revoked. A
     * second factor stays. The rights needed are those of a new password by update_user;
     * for an administrator it takes a signed-in session, with account_password (and code).
     * So does remove_passkeys. For anybody else, a signed-in session answers
     * confirmation_required without the header X-Platypus-Confirmation: see confirm_identity.
     */
    createPasswordLink(id: string, body?: t.PasswordLinkRequest): Promise<t.NewLinkJSON> {
        return this.#http.json("POST", `/api/v1/users/${encodeURIComponent(id)}/password-link`, { body });
    }

    /**
     * Create a project
     * The caller becomes its admin. Needs projects:create on the server.
     */
    createProject(body: t.CreateProjectRequest): Promise<t.ProjectResponse> {
        return this.#http.json("POST", `/api/v1/projects`, { body });
    }

    /**
     * Save a secret
     * For the configuration of plugins. No route answers the value again. Needs
     * projects:secrets.
     */
    createProjectSecret(pid: string, body: t.CreateProjectSecretRequest): Promise<t.ProjectSecretItem> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/secrets`, { body });
    }

    /**
     * Schedule a resumable plugin job
     * Starts a fresh job (a new round) when due: once, hourly, daily or
     * weekly, for one agent or (agent_id "") every approved host in the
     * project. A firing is skipped for an agent whose previous job is
     * still active. Needs what starting the job needs.
     */
    createResumableSchedule(pid: string, body: t.CreateResumableScheduleRequest): Promise<t.ResumableScheduleResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-job-schedules`, { body });
    }

    /**
     * Create a role
     * The caller must hold every permission they put into it. The body can also be a
     * document of kind role: see /api/v1/access/schema.json. A mistake in it is
     * answered with problems. Needs admin:roles.
     */
    createRole(body: t.CreateRoleRequest): Promise<t.RoleDetail> {
        return this.#http.json("POST", `/api/v1/admin/roles`, { body });
    }

    /**
     * Create an alert channel of the server
     * Needs admin:settings. It is told of all projects, also of those made later. It is as a channel of a project, but
     * rules cannot name it: least_severity says which alerts it gets. Without it, host_events and with events: [] it is told nothing.
     * What it tells needs the permission in all projects. It has no weekly summary. There may be 20. Without events
     * it is told of full disks of the server and, if the caller has activity:read, of accounts and rights.
     */
    createServerChannel(body: t.AlertChannelCreateRequest): Promise<t.AlertChannelView> {
        return this.#http.json("POST", `/api/v1/admin/alert_channels`, { body });
    }

    /**
     * Create a user
     * role is the role on the server. projects gives roles in projects in the same
     * step, and needs projects:settings in each. The caller must hold every
     * permission of the roles. A signed-in session answers confirmation_required without the
     * header X-Platypus-Confirmation: see confirm_identity. An administrator is only made in a
     * signed-in session, with account_password (and code). Needs admin:users.
     */
    createUser(body: t.CreateUserRequest): Promise<t.UserBody> {
        return this.#http.json("POST", `/api/v1/users`, { body });
    }

    /**
     * Take back a link
     * Needs admin:users.
     */
    deleteAccountLink(id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/account-links/${encodeURIComponent(id)}`);
    }

    /**
     * Delete an alert channel
     * Needs alerts:manage. Its messages are deleted too, also those not sent yet.
     */
    deleteAlertChannel(pid: string, id: string): Promise<t.DeletedAlertChannel> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels/${encodeURIComponent(id)}`);
    }

    /**
     * Delete a comment on an alert
     * Needs alerts:ack for the caller's own, alerts:manage for that of somebody else.
     */
    deleteAlertComment(pid: string, id: string, cid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/alerts/${encodeURIComponent(id)}/comments/${encodeURIComponent(cid)}`);
    }

    /**
     * Delete an alert rule
     * Needs alerts:manage. Its active alerts are resolved; its alerts stay in the
     * list. A built-in rule cannot be deleted, only turned off.
     */
    deleteAlertRule(pid: string, id: string): Promise<t.DeletedAlertRule> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/alert_rules/${encodeURIComponent(id)}`);
    }

    /**
     * Delete a backup check
     * Deletes the check, its problems and its history on all hosts. No backup is touched. Needs
     * inventory:policy.
     */
    deleteBackupCheck(pid: string, cid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/backup-checks/${encodeURIComponent(cid)}`);
    }

    /**
     * Remove a display
     * Its link stops working, and its screen is empty within 15 seconds. Needs projects:settings.
     */
    deleteDisplay(pid: string, id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/displays/${encodeURIComponent(id)}`);
    }

    /**
     * Delete a report on a host
     * For who made it, and for hosts:manage. Recorded in the activity log.
     */
    deleteHostReport(pid: string, hid: string, rid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/reports/${encodeURIComponent(rid)}`);
    }

    /**
     * Remove a host tag
     * Removes the tag with the given key. Needs hosts:annotate. Removing a
     * missing tag succeeds with removed=false.
     * @param key Tag key to remove
     */
    deleteHostTag(pid: string, hid: string, key: string): Promise<t.DeleteHostTagResult> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/tags`, { query: { key: key } });
    }

    /**
     * Delete an inspection
     * Its runs and their results are deleted too. Needs alerts:manage.
     */
    deleteInspection(pid: string, id: string): Promise<t.DeletedInspection> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/inspections/${encodeURIComponent(id)}`);
    }

    /**
     * Delete a project
     * With its hosts, recordings and everything else in it; only its activity log
     * stays. Its agents are disconnected and refused from then on. Needs
     * projects:delete on the server.
     */
    deleteProject(pid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}`);
    }

    /**
     * Delete a recording
     * Needs recordings:manage.
     */
    deleteRecording(pid: string, id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}`);
    }

    /**
     * Delete a resumable-job schedule
     * Jobs the schedule already started keep running.
     */
    deleteResumableSchedule(pid: string, sid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-job-schedules/${encodeURIComponent(sid)}`);
    }

    /**
     * Delete a role
     * Needs admin:roles.
     */
    deleteRole(slug: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/admin/roles/${encodeURIComponent(slug)}`);
    }

    /**
     * Delete an alert channel of the server
     * Needs admin:settings. Its messages are deleted too, also those not sent yet.
     * One that tells of accounts and rights takes a confirmation (see confirm_identity) in the
     * header X-Platypus-Confirmation to be deleted. An access token
     * cannot do it. A last message goes to where the channel sent until now.
     */
    deleteServerChannel(id: string): Promise<t.DeletedAlertChannel> {
        return this.#http.json("DELETE", `/api/v1/admin/alert_channels/${encodeURIComponent(id)}`);
    }

    /**
     * Delete a user
     * The caller must hold every permission of the roles the user has. Needs
     * admin:users. A personal access token cannot delete its owner. For an administrator
     * it takes a signed-in session, with account_password (and code).
     * All access of the user ends at once and for good. The name is free for
     * another user; the history shows it as "ada (deleted 1f3a9c2b)".
     */
    deleteUser(id: string, body?: t.ProofBody): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/users/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Which lines of a watched file changed
     * The lines that differ from the accepted version, or from the one before, with some
     * around them. reason says why there are none: the file is private, too large or
     * binary, for example. Every call is in the activity log. Needs files:read.
     */
    diffFileChange(pid: string, hid: string, id: string, query?: DiffFileChangeQuery): Promise<t.FileDiff> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/file-integrity/changes/${encodeURIComponent(id)}/diff`, { query });
    }

    /**
     * Find where files belong that you drop on your terminal or desktop
     * The folder of the shell in front of the terminal, or the download folder of who is
     * signed in at the desktop. Only for the sign-in that opened it: guests cannot. Upload with fs_upload_start, with
     * folder, name and drop_ticket. Needs files:write.
     */
    dropPlace(pid: string, id: string): Promise<t.DropPlacesJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/shared/${encodeURIComponent(id)}/drop`);
    }

    /**
     * Turn a plugin on or off
     * A plugin that is off stays installed. Needs plugins:manage.
     */
    enablePlugin(pid: string, agentId: string, pluginId: string, body: t.EnableRequest): Promise<{ enabled?: boolean; plugin_id?: string; status?: string }> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}`, { body });
    }

    /**
     * End a mute now
     * Needs alerts:ack. What is still open is told with the next message. A mute that
     * has not begun is deleted.
     */
    endAlertMute(pid: string, id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/alert_mutes/${encodeURIComponent(id)}`);
    }

    /**
     * End the old secret of a personal access token now
     * What was opened with it ends too. Also answers 204 when no old secret works.
     * Needs a signed-in session.
     */
    endOldPatSecret(tid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/account/pat/${encodeURIComponent(tid)}/old_secret`);
    }

    /**
     * End the terminal or desktop of somebody else
     * Who has it open reads your user name. Needs projects:settings.
     */
    endTerminal(pid: string, id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/shared/${encodeURIComponent(id)}`);
    }

    /**
     * End a tunnel
     * Cuts it and every connection in it. Somebody else's needs projects:settings; a
     * token needs tunnels:open or projects:settings.
     */
    endTunnel(pid: string, id: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/tunnels/${encodeURIComponent(id)}`);
    }

    /**
     * Sign a command line in with a code
     * Needs no token. The code comes from issue_cli_code and works once. The answer
     * has a personal access token, shown only this once.
     */
    exchangeCliCode(body: t.ExchangeCLICodeRequest): Promise<t.ExchangeCLICodeResponse> {
        return this.#http.json("POST", `/api/v1/auth/cli-codes/exchange`, { body });
    }

    /**
     * Sign a command line in for terminals with a code
     * Needs no token. The code comes from issue_terminal_code and works once. The token of
     * the answer ends as a session does: 24 hours after its last use, 30 days after now, or
     * with logout. It is good for list_terminals, attach_terminal, close_terminal, for
     * open_terminal with keep=true, and for logout.
     */
    exchangeTerminalCode(body: t.ExchangeCLICodeRequest): Promise<t.TerminalSignInResponse> {
        return this.#http.json("POST", `/api/v1/auth/terminal-codes/exchange`, { body });
    }

    /**
     * Run a command on a host
     * Runs one command and waits for it. Answers 200 when it ran, with its
     * exit_code, and the code not_run when the host could not run it. The output is text: a byte that is none is lost, unless raw asks for
     * all of them. The host sends at most 900 KiB of stdout and 100 KiB of stderr;
     * more is left out, and stdout_truncated or stderr_truncated is true. timeout_ms is
     * 30000 by default and at most 300000. Needs hosts:exec.
     */
    exec(pid: string, agentId: string, body: t.V2RPCExecBody): Promise<t.ExecResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/exec`, { body });
    }

    /**
     * Mark a problem as expected
     * Says that somebody knows of a problem that is there now, on one host or, without
     * host_id, on every host of the project. It opens no alert then, ends an open one, and
     * is listed only on request. When the problem gets more severe the mark no longer
     * covers it. Needs inventory:accept.
     */
    expectProblem(pid: string, body: t.ExpectProblemRequest): Promise<void> {
        return this.#http.none("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/problems/expected`, { body });
    }

    /**
     * Export the activity of a project
     * Newest first, all that match. The export is itself an entry of the
     * activity log. Needs activity:export. full_command is empty without
     * inventory:history.
     */
    exportActivities(pid: string, query?: ExportActivitiesQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/activities/export`, { query });
    }

    /**
     * Export the activity of the server
     * Newest first, all that match. The export is itself an entry of the
     * activity log. Needs activity:export. full_command is empty without
     * inventory:history.
     */
    exportAllActivities(query?: ExportAllActivitiesQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/activities/export`, { query });
    }

    /**
     * Export login events
     * The auth-events/search query with a larger bound, downloaded as an
     * attachment. format=csv (default) or json, the same shape as the search.
     * X-Inventory-Truncated says whether there are more, and
     * X-Inventory-Next-Cursor is then the cursor to go on with. Rate limited.
     */
    exportAuthEvents(pid: string, query?: ExportAuthEventsQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/auth-events/export`, { query });
    }

    /**
     * Export command-history matches
     * The command-history/search query with a larger bound, downloaded as
     * an attachment. format=csv (default) streams CSV; format=json returns
     * the same shape as the search. X-Inventory-Total reports the match
     * count. Rate limited.
     */
    exportCommandHistory(pid: string, query?: ExportCommandHistoryQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/command-history/export`, { query });
    }

    /**
     * Export environment-variable matches
     * The env/search query with a larger bound, downloaded as an
     * attachment. format=csv (default) streams CSV; format=json returns the
     * same shape as the search. X-Inventory-Truncated reports whether the
     * bound cut the scan short. Rate limited.
     */
    exportEnvironment(pid: string, query?: ExportEnvironmentQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/env/export`, { query });
    }

    /**
     * Export a host comparison
     * The comparison as an attachment, with whole values. format=csv (default)
     * has a column per host; format=json has the shape of the comparison. At most
     * 10000 rows or about 32 MiB: X-Inventory-Truncated says whether there is more,
     * and X-Inventory-Next-Cursor is then the cursor to go on with. Rate limited.
     * @param host Host IDs, 2 to 10 (repeatable)
     * @param section As for the comparison
     */
    exportHostComparison(pid: string, host: string[], section: string, query?: ExportHostComparisonQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/compare/export`, { query: { host: host, section: section, ...query } });
    }

    /**
     * Export the results of a run
     * All that match, as CSV. X-Hidden-Checks says how many checks are left out,
     * because the caller may not read their source. An entry of the activity log.
     * Rate limited.
     */
    exportInspectionResults(pid: string, id: string, query?: ExportInspectionResultsQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inspection_runs/${encodeURIComponent(id)}/results/export`, { query });
    }

    /**
     * Give the server a file to send
     * Keeps the body, encrypted, so that files_send can write it to many hosts. At most 64 MiB,
     * or less if the server allows less for uploads. A file that no task takes is deleted after
     * an hour, the file of a task 7 days after the end of the last task that sent it. Only who
     * gave a file can send it. Needs files:write.
     */
    filesHold(pid: string, body: number[]): Promise<t.HeldFile> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/files/held`, { body });
    }

    /**
     * Send a file to hosts
     * Writes a file that files_hold keeps to the same path on each host, five hosts at a time.
     * A link stays, the file behind it is replaced. The old file stays beside it, in the folder
     * .platypus; bulk_task_restore puts it back. A host that has the same file already is not
     * changed. After the first failure no other host is begun. Linux hosts only. The answer is a
     * bulk task of kind file_send: its hosts say what was done. Needs files:write.
     */
    filesSend(pid: string, body: t.FileSend): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/files/send`, { body });
    }

    /**
     * Download files and directories as an archive
     * Listed as a transfer; its ID is in the header X-Transfer-Id. X-Total-Bytes
     * is the size of the files, not of the archive. format is tar or
     * tar.gz. What the agent cannot read is left out: the transfer's error_message
     * then starts with "incomplete", and PLATYPUS-INCOMPLETE.txt in the archive
     * lists it. Needs files:read.
     */
    fsArchive(pid: string, agentId: string, body: t.ArchiveRequestBody): Promise<Answer> {
        return this.#http.send("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/archive`, { body });
    }

    /**
     * Change the permissions of a file
     * Needs files:write.
     * @param path Absolute path on the host
     * @param mode Permissions as a decimal number: 420 is 0644. At most 511 (0777)
     */
    fsChmod(pid: string, agentId: string, path: string, mode: number): Promise<void> {
        return this.#http.none("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/mode`, { query: { path: path, mode: mode } });
    }

    /**
     * Delete many files or folders
     * Deletes them one after another, also when the caller leaves, and goes on after one that
     * cannot be deleted. The answer is a bulk task of kind file_delete: its host says how many are
     * gone and which stayed. The same call again, while the task runs, returns that task. Needs
     * files:delete.
     */
    fsDeleteMany(pid: string, agentId: string, body: t.PathsToDelete): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/delete`, { body });
    }

    /**
     * Connect to the host directly for a download
     * For a download that runs. fs_download offers it, to a
     * request with the header X-Direct: 1, in the header X-Direct of its answer, which
     * has the STUN servers to ask; one without a host is this server. The answer here
     * is lines of JSON, the first with what is needed to connect. The connection lasts
     * as long as the request. platypus-cli does all this. Needs files:read.
     * @param path Absolute path on the host
     * @param transfer The download, from the header X-Transfer-Id of its answer
     */
    fsDirectDownload(pid: string, agentId: string, path: string, transfer: string, body: t.DirectRequestJSON): Promise<t.DirectAnswerJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/read/direct`, { body, query: { path: path, transfer: transfer } });
    }

    /**
     * Connect to the host directly for an upload in parts
     * As fs_direct_download; fs_upload_start offers it. A part that the host got
     * directly is then reported with fs_upload_part, the header X-Direct-Part: 1, its
     * Content-Digest and no body. Needs files:write.
     */
    fsDirectUpload(pid: string, agentId: string, id: string, body: t.DirectRequestJSON): Promise<t.DirectAnswerJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/uploads/${encodeURIComponent(id)}/direct`, { body });
    }

    /**
     * Download a file
     * Listed as a transfer, whose ID is in the header X-Transfer-Id. After a broken
     * connection, a request with that ID in the header X-Transfer-Id and Range:
     * bytes=N- goes on with it from byte N: 206. If the file changed meanwhile or
     * somebody canceled the transfer, it is a 409. A request for one range without an
     * ID is answered 206 and not listed, nor is one with offset or length. All are in the activity log; further ranges of
     * the same file may share an entry for 5 minutes, with a second one when further ones add up to more than
     * 1 MiB or half of the file. In place of the bearer token it takes
     * exp and preview_token of fs_preview_token. Needs files:read.
     * @param path Absolute path on the host
     */
    fsDownload(pid: string, agentId: string, path: string, query?: FsDownloadQuery): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/read`, { query: { path: path, ...query }, headers: ["Range", "X-Transfer-Id"] });
    }

    /**
     * List a directory
     * Three ways to read a large one. Plain: pass next_cursor back as cursor;
     * the order is by name. Browse, with browse, snapshot, offset, sort or q:
     * the agent keeps a snapshot, and sort, q and hide_hidden apply to the whole
     * directory; pass snapshot and offset for further pages. If too_large is
     * true it was not sorted or filtered; continue with fs_order and offset. An
     * old agent answers only the first page: paged and browse are then false,
     * and complete says whether that was all. Needs files:read.
     * @param path Absolute path on the host
     */
    fsList(pid: string, agentId: string, path: string, query?: FsListQuery): Promise<t.ListDirResponseJSON> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/list`, { query: { path: path, ...query } });
    }

    /**
     * Create a directory
     * Needs files:write.
     * @param path Absolute path on the host
     */
    fsMkdir(pid: string, agentId: string, path: string, query?: FsMkdirQuery): Promise<void> {
        return this.#http.none("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/mkdir`, { query: { path: path, ...query } });
    }

    /**
     * Delete a file or directory
     * Needs files:delete.
     * @param path Absolute path on the host
     */
    fsRemove(pid: string, agentId: string, path: string, query?: FsRemoveQuery): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/remove`, { query: { path: path, ...query } });
    }

    /**
     * Rename or move a file or directory
     * Needs files:write.
     * @param from Absolute path now
     * @param to Absolute path then
     */
    fsRename(pid: string, agentId: string, from: string, to: string): Promise<void> {
        return this.#http.none("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/rename`, { query: { from: from, to: to } });
    }

    /**
     * Count files before an archive
     * error says what the agent could not read; the numbers are then of the
     * rest. Needs files:read.
     */
    fsScan(pid: string, agentId: string, body: t.ScanRequestBody): Promise<{ dir_count?: number; error?: string; file_count?: number; total_bytes?: number }> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/scan`, { body });
    }

    /**
     * Get a file or directory entry
     * Needs files:read. The entry is what the path leads to; link_to, set when the path
     * itself is a link, is the file that an upload to it would replace.
     * @param path Absolute path on the host
     */
    fsStat(pid: string, agentId: string, path: string): Promise<{ entry?: t.RestFileEntry; link_to?: string }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/stat`, { query: { path: path } });
    }

    /**
     * Move files or folders to the trash
     * Renames them into /tmp/.platypus-trash, on Windows into the folder .platypus-trash of the
     * drive, with the time before the name. It goes on when the caller leaves and after one that
     * cannot be moved. The answer is a bulk task of kind file_trash: its host says how many are
     * moved and which stayed. The same call again, while the task runs, returns that task. Needs
     * files:write.
     */
    fsTrash(pid: string, agentId: string, body: t.PathsToTrash): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/trash`, { body });
    }

    /**
     * Upload a file
     * Listed as a transfer while it runs and afterwards. The transfer ID is also
     * in the header X-Transfer-Id. Needs files:write.
     * @param path Absolute path on the host
     */
    fsUpload(pid: string, agentId: string, path: string, body: Uint8Array, query?: FsUploadQuery): Promise<{ bytes_written?: number; transfer_id?: string }> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/upload`, { body, query: { path: path, ...query } });
    }

    /**
     * Finish an upload in parts
     * The agent checks the whole file and gives it its name, which can take minutes:
     * ask fs_upload_status until status is not running. State open with an error, or
     * target_changed, means it did not work, and it may be sent again. Needs
     * files:write.
     */
    fsUploadFinish(pid: string, agentId: string, id: string, body?: t.UploadFinishBody): Promise<t.UploadStatus> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/uploads/${encodeURIComponent(id)}/finish`, { body });
    }

    /**
     * Send the next part of an upload
     * Every part has part_size bytes, the last one what is left. A Content-Digest
     * header with sha-256 is checked. Only who started the upload may send. Needs
     * files:write.
     * @param offset Where the part starts: received of the last answer
     * @param chain chain of the last answer, or your own over the same bytes
     */
    fsUploadPart(pid: string, agentId: string, id: string, offset: number, chain: string, body: Uint8Array, query?: FsUploadPartQuery): Promise<t.UploadStatus> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/uploads/${encodeURIComponent(id)}`, { body, query: { offset: offset, chain: chain, ...query }, headers: ["Content-Digest"] });
    }

    /**
     * Start an upload in parts
     * It survives a broken connection and a restart of the server. Send the parts
     * one after another with fs_upload_part, then fs_upload_finish. The file appears
     * on the host at the end, complete, or not at all. Needs files:write.
     */
    fsUploadStart(pid: string, agentId: string, body: t.UploadStartBody): Promise<t.UploadStatus> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/uploads`, { body });
    }

    /**
     * Get the position of an upload in parts
     * Also after its end: status is then done, failed or canceled. Only who started
     * it may ask. Needs files:write.
     */
    fsUploadStatus(pid: string, agentId: string, id: string): Promise<t.UploadStatus> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/uploads/${encodeURIComponent(id)}`);
    }

    /**
     * Write a file
     * Like an upload, but it is not in the list of transfers. Needs files:write.
     * @param path Absolute path on the host
     */
    fsWrite(pid: string, agentId: string, path: string, body: Uint8Array, query?: FsWriteQuery): Promise<{ bytes_written?: number }> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/fs/write`, { body, query: { path: path, ...query } });
    }

    /**
     * Say what you may do
     * Every permission, and whether the caller holds it on the server or in the
     * project. A project the caller is not in answers like one that does not
     * exist: nothing in it is held. Without a project, activity:read is about the
     * activity log of the whole server.
     */
    getAccess(query?: GetAccessQuery): Promise<t.AccessResponse> {
        return this.#http.json("GET", `/api/v1/account/access`, { query });
    }

    /**
     * How the permissions are grouped
     * For a form: for each kind of thing, what View gives and what Change adds.
     */
    getAccessLevels(): Promise<t.AccessLevelsJSON> {
        return this.#http.json("GET", `/api/v1/access/levels`);
    }

    /**
     * JSON Schema of the documents
     * For an editor: the fields of a role and of a token, and the permissions of this
     * server.
     */
    getAccessSchema(): Promise<Record<string, unknown>> {
        return this.#http.json("GET", `/api/v1/access/schema.json`);
    }

    /** Get an alert */
    getAlert(pid: string, id: string): Promise<t.AlertView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/alerts/${encodeURIComponent(id)}`);
    }

    /**
     * Host login summary
     * Events per day (UTC) and kind, the addresses and names with the most
     * failed logins, who was logged in at the last collection, each user's
     * last login, and since when the timeline is complete. Failed logins with
     * a hidden name are only counted.
     */
    getAuthEventsSummary(pid: string, hid: string, query?: GetAuthEventsSummaryQuery): Promise<t.AuthEventsSummary> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/auth-events/summary`, { query });
    }

    /**
     * Get a configuration audit of a host
     * The newest one unless audit_id names another. Needs hosts:read.
     */
    getConfigAudit(pid: string, hid: string, query?: GetConfigAuditQuery): Promise<t.AuditResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/config-audit`, { query });
    }

    /**
     * Get the control proof of a host
     * A token the server writes to a file on the host, so that somebody on the
     * host can check which server controls it. Needs hosts:read.
     */
    getControlProof(pid: string, hid: string): Promise<t.HostControlProofResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/control-proof`);
    }

    /**
     * Read the remote desktop settings of a project
     * The switch, whether the clipboard is carried, and the desktops of the hosts that
     * may be opened, as protocol and port.
     */
    getDesktopPolicy(pid: string): Promise<t.DesktopPolicyResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/desktop_policy`);
    }

    /**
     * Whether files of a project go directly between hosts and computers
     * Needs projects:read. It works only while the server's switch is on too.
     */
    getDirectPolicy(pid: string): Promise<t.DirectPolicy> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/direct_policy`);
    }

    /**
     * Get an enrollment token and its use
     * events are the attempts to enroll with it. Needs hosts:enroll.
     */
    getEnrollmentToken(pid: string, tid: string): Promise<{ events?: t.ActivityView[]; token?: t.EnrollmentTokenListItem }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/pat-tokens/${encodeURIComponent(tid)}`);
    }

    /**
     * Which files a project watches
     * The defaults, which of them are off, and the project's own paths. Needs
     * inventory:read.
     */
    getFileWatch(pid: string): Promise<t.FileWatchView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/file-watch`);
    }

    /**
     * Get a host
     * What the server knows of the host; it need not be connected. Needs
     * hosts:read.
     */
    getHost(pid: string, hid: string): Promise<t.HostResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}`);
    }

    /**
     * Host notes and tags
     * The host's note and its tags, for the host detail view.
     */
    getHostAnnotations(pid: string, hid: string): Promise<t.HostAnnotationsResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/annotations`);
    }

    /**
     * Host autostart inventory
     * What the last collection of what starts by itself on the host covers:
     * the number of entries by kind, the findings, the files and lines that
     * could not be read, and what was left out on purpose. incomplete and
     * incomplete_reasons say what the collection did not cover.
     */
    getHostAutostart(pid: string, hid: string): Promise<t.HostAutostart> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/autostart`);
    }

    /**
     * Backups of a host
     * How the project's checks that apply to the host went, as of the last look: the newest
     * files with size and time, or the last good run of a systemd unit. This says that a file is
     * there, not that it can be restored. The state unchecked is neither good nor bad.
     */
    getHostBackups(pid: string, hid: string): Promise<t.HostBackups> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/backups`);
    }

    /**
     * Host container inventory
     * What the last collection of the host's containers and images covers: each
     * runtime (Docker, Podman, CRI) with the reason when it is missing, stopped or
     * refuses the agent's user, the number of containers by state, the findings and
     * what could not be read. incomplete and incomplete_reasons say what is missing.
     */
    getHostContainers(pid: string, hid: string): Promise<t.HostContainers> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers`);
    }

    /**
     * Host credential files
     * What the last collection of the host's credential files covers: the number
     * of files by kind, the findings about who can read or change them, and what
     * could not be looked at. Files are recognised by their path and never opened.
     * incomplete and incomplete_reasons say what the collection did not cover.
     */
    getHostCredentialFiles(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/credential-files`);
    }

    /**
     * Host developer tools
     * What the last collection of the host's language runtimes and developer tools
     * covers: the number of versions by tool, the users they belong to, and what could
     * not be read. No tool was started; versions come from files. There are no findings.
     * incomplete and incomplete_reasons say what the collection did not cover.
     * Needs inventory:read.
     */
    getHostDeveloperTools(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/developer-tools`);
    }

    /**
     * What uses the space of a file system
     * Without mountpoint: file_systems, asked from the host now, each with when it
     * was last searched and how long that took. When the host cannot be searched,
     * unavailable says why, and file_systems are those searched before.
     * With mountpoint: result, the last search of that file system, or 404 when
     * there was none. Needs files:read.
     */
    getHostDiskSpace(pid: string, hid: string, query?: GetHostDiskSpaceQuery): Promise<t.HostDiskSpace> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/disk-space`, { query });
    }

    /**
     * Host environment snapshot
     * The host's stored environment-variable snapshot, redacted for the
     * caller. Values are masked unless the caller holds inventory:secrets
     * and the host's policy is not "masked"; redaction reports which rule
     * applied.
     */
    getHostEnvironment(pid: string, hid: string): Promise<t.HostEnvironmentResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/env`);
    }

    /**
     * Host environment summary
     * The host's stored environment snapshot without any variable value:
     * collection time, counts, collector errors, and the processes (command
     * lines masked under the host's policy) and environment files with their
     * number of variables. The same view as the MCP tool of the same name.
     */
    getHostEnvironmentSummary(pid: string, hid: string, query?: GetHostEnvironmentSummaryQuery): Promise<t.HostEnvironmentSummary> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/env/summary`, { query });
    }

    /**
     * Watched files of a host
     * How many files the last scan looked at, how many changes nobody has reviewed,
     * by severity, and what could not be read. Needs inventory:read.
     */
    getHostFileIntegrity(pid: string, hid: string): Promise<t.HostFileIntegrity> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/file-integrity`);
    }

    /**
     * Host Git repositories
     * What the last collection of the host's Git repositories covers: their number by
     * type, the findings about credentials and permissions, and what could not be
     * looked at. Git was not run. incomplete and incomplete_reasons say what the
     * collection did not cover. Needs inventory:read.
     */
    getHostGitRepositories(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/git-repositories`);
    }

    /**
     * Host hardware and health
     * What the last collection of the host's hardware, kernel modules and boot state
     * covers: the number of parts by type, the findings about the host's health, and
     * what could not be read. These findings are not among the security findings.
     * incomplete and incomplete_reasons say what the collection did not cover.
     */
    getHostHardware(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/hardware`);
    }

    /**
     * Inventory policy in effect for a host
     * The host's inventory collection policy, whether it is inherited from the
     * project and the default redact patterns.
     */
    getHostInventoryPolicy(pid: string, hid: string): Promise<t.InventoryPolicyView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/inventory/policy`);
    }

    /**
     * Neighbours of a host
     * What the last collection of the machines on the host's networks covers: their
     * number and what is missing. They come from the kernel's own table of who it spoke
     * to lately; nothing was sent into the network. Collected only where the inventory
     * policy switches it on. There are no findings. Needs inventory:read.
     */
    getHostNeighbours(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/neighbours`);
    }

    /**
     * Host network security
     * What the last collection of the host's network security covers: the number of
     * items by type, the findings about them, and what could not be looked at. It is
     * read from files and the kernel: the host looks nothing up and connects to nothing.
     * incomplete and incomplete_reasons say what the collection did not cover.
     */
    getHostNetworkSecurity(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/network-security`);
    }

    /**
     * Host updates and package trust
     * What the last collection of the host's updates and package trust covers: the
     * number of items by type, the findings about them, and what could not be looked at.
     * The host refreshes no package lists, installs nothing and connects to nothing.
     * incomplete and incomplete_reasons say what the collection did not cover.
     */
    getHostPackageAudit(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/package-audit`);
    }

    /**
     * Read a report on a host
     * The report as a PDF or an HTML file that needs nothing else, or its data as JSON. All
     * are made when they are asked for. A section needs the permission of its view now, whoever
     * made the report, and inventory:secrets if it has commands or values that only those may
     * see; one that is missing is named as not permitted. Recorded in the activity log.
     */
    getHostReport(pid: string, hid: string, rid: string, query?: GetHostReportQuery): Promise<t.HostReport> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/reports/${encodeURIComponent(rid)}`, { query });
    }

    /**
     * Failed and restarting services of a host
     * What the last collection of the host's services and timers covers: how many there
     * are, and which have failed or keep restarting. These findings are not among the
     * security findings. A service that failed and ran again between two collections is
     * not seen. incomplete and incomplete_reasons say what the collection did not cover.
     */
    getHostServices(pid: string, hid: string): Promise<t.HostAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/services`);
    }

    /**
     * Host SSH audit
     * The host's stored SSH audit: the sshd configuration, the findings, and
     * the accounts with the state of their ~/.ssh. Accounts are paged; the
     * rest comes with the first page only. incomplete and
     * incomplete_reasons say what the collection did not cover. Commands in
     * the configuration are masked unless the caller holds
     * inventory:secrets.
     */
    getHostSshAudit(pid: string, hid: string, query?: GetHostSshAuditQuery): Promise<t.HostSSHAudit> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/ssh-audit`, { query });
    }

    /**
     * Get a run of an inspection
     * Also names the checks and hosts that the run before had and this one has not.
     */
    getInspectionRun(pid: string, id: string): Promise<t.InspectionRunDetail> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inspection_runs/${encodeURIComponent(id)}`);
    }

    /**
     * Get an install link and its downloads
     * Needs hosts:enroll.
     */
    getInstallArtifact(pid: string, did: string): Promise<{ events?: t.InstallDownloadEvent[]; install_artifact?: t.InstallListItem }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/install-artifacts/${encodeURIComponent(did)}`);
    }

    /**
     * Agent trust material for a manual install
     * The server link key to pin (agent --server-key) and, when the
     * server's TLS certificate needs one, the extra CA (--tls-ca-file).
     */
    getInstallTrust(): Promise<t.InstallTrustResponse> {
        return this.#http.json("GET", `/api/v1/install/trust`);
    }

    /**
     * Inventory policy in effect
     * The project's inventory collection policy, whether it is inherited and
     * the default redact patterns.
     */
    getInventoryPolicy(pid: string): Promise<t.InventoryPolicyView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/policy`);
    }

    /**
     * Host inventory collection status
     * Per-kind collection status for the host: whether automatic collection
     * is on, the last attempt and success, the next scheduled run, and any
     * collector held back because the agent is too old.
     */
    getInventoryStatus(pid: string, hid: string): Promise<t.InventoryStatusResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/inventory/status`);
    }

    /**
     * Whether hosts can join a project with a key
     * Needs projects:read. search says whether the hosts of the project answer new
     * hosts in their network; without it a key needs the server's address.
     */
    getJoinPolicy(pid: string): Promise<t.JoinPolicy> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/join_policy`);
    }

    /**
     * Get the newer version of the server, if one is out
     * The server asks GitHub once a day, unless the setting updates.notice is off.
     * The version is empty when there is none or it was hidden. security says that this
     * server has a known security problem that is fixed. Needs admin:settings.
     */
    getNewVersion(): Promise<t.NewVersionJSON> {
        return this.#http.json("GET", `/api/v1/admin/new-version`);
    }

    /**
     * Get one of your personal access tokens
     * Its document is what a change starts from; the ETag says which state of it.
     * permission_use says when it last used each permission, and which it lacked.
     */
    getPat(tid: string): Promise<t.AccountPATDetail> {
        return this.#http.json("GET", `/api/v1/account/pat/${encodeURIComponent(tid)}`);
    }

    /**
     * Read the settings of a plugin
     * The settings of this plugin on this host, and their JSON Schema. A secret shows as
     * {"$secret": "sec_..."}, never with its value. need says why the plugin does not get them:
     * secret_gone, a secret was revoked; plugin_changed, the plugin may do more than when the
     * secret was chosen, or its publisher or schema is another. Send digest back to save: it is of
     * the version, the publisher and the permissions answered here. Needs plugins:read.
     */
    getPluginSettings(pid: string, agentId: string, pluginId: string): Promise<t.PluginSettings> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}/settings`);
    }

    /**
     * Get a project
     * Needs projects:read.
     */
    getProject(pid: string): Promise<t.ProjectResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}`);
    }

    /**
     * Get the certificate authority of a project
     * It signs the certificates of the agents. Needs projects:pki.
     */
    getProjectCa(pid: string): Promise<t.CaResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/ca`);
    }

    /**
     * Get the protections of the server
     * What protects the server and can be off: of whom a second factor is required, how
     * long a new password must be, and so on. Needs admin:settings.
     */
    getProtections(): Promise<t.Protections> {
        return this.#http.json("GET", `/api/v1/admin/protections`);
    }

    /**
     * Get a recording
     * Needs recordings:read.
     */
    getRecording(pid: string, id: string): Promise<t.RecordingView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}`);
    }

    /**
     * Whether hosts of a project reach the server through others
     * Needs projects:read. It works only while the server's switch is on too.
     */
    getRelayPolicy(pid: string): Promise<t.RelayPolicy> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/relay_policy`);
    }

    /**
     * Get a resumable plugin job with its latest result
     * Without inventory:history the request of a job that runs a command is
     * shortened.
     */
    getResumableJob(pid: string, jid: string): Promise<t.ResumableJobResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-jobs/${encodeURIComponent(jid)}`);
    }

    /**
     * Get a role with its permissions
     * Its document is what a change starts from; the ETag says which state of it.
     * Needs admin:roles.
     */
    getRole(slug: string): Promise<t.RoleDetail> {
        return this.#http.json("GET", `/api/v1/admin/roles/${encodeURIComponent(slug)}`);
    }

    /**
     * Get your second factor
     * Whether it is on, since when, how many recovery codes are left, and whether
     * the server requires it. Needs a browser session, not a token.
     */
    getSecondFactor(): Promise<t.SecondFactorStatus> {
        return this.#http.json("GET", `/api/v1/account/second-factor`);
    }

    /**
     * Get a security scan of a host
     * The newest one unless scan_id names another. Needs hosts:read.
     */
    getSecurityScan(pid: string, hid: string, query?: GetSecurityScanQuery): Promise<t.ScanResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/security-scan`, { query });
    }

    /**
     * Get the last backup of the server
     * When platypus-server backup last wrote an encrypted backup, and whether
     * that is longer ago than the setting backup.warn_days. Needs admin:settings.
     */
    getServerBackup(): Promise<t.ServerBackupJSON> {
        return this.#http.json("GET", `/api/v1/admin/backup`);
    }

    /**
     * Check whether the server is well
     * Database, file storage, disks, backup, alert channels, certificate, security updates and, with
     * --cluster, replicas: each is ok, a warning, a problem or unknown, with a reason and since when.
     * The results are at most 10 seconds old, those of other replicas 3 minutes. Of alert channels in projects
     * without alerts:manage only the state is told. Needs admin:settings.
     */
    getServerChecks(): Promise<t.ServerChecks> {
        return this.#http.json("GET", `/api/v1/admin/checks`);
    }

    /**
     * Get server info
     * Returns the server's build version/commit/date, process start time, public ingress address, runtime stats (goroutines, memory), and cross-project host/session counts, which only a global administrator gets, and not with a token for chosen projects. While the server cannot store anything, cannot_save says why. Intended for 1 Hz status-bar polling.
     */
    getServerInfo(): Promise<t.ServerInfoResponse> {
        return this.#http.json("GET", `/api/v1/info`);
    }

    /**
     * Get the disks of the server and what takes the space
     * The disks that the server writes to, with their free space, and the sizes of what is in
     * its data directory, which can be a minute old. With several servers they are of the one that
     * answers. Needs admin:settings.
     */
    getServerStorage(): Promise<t.ServerStorage> {
        return this.#http.json("GET", `/api/v1/admin/storage`);
    }

    /** Read whether ssh is on in a project */
    getSshPolicy(pid: string): Promise<t.SshPolicyResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/ssh_policy`);
    }

    /**
     * Read the port forwarding settings of a project
     * The switch and the targets that tunnels may reach. A target marked metadata
     * opens a cloud metadata service, and with it the machine's cloud credentials.
     */
    getTunnelPolicy(pid: string): Promise<t.TunnelPolicyResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/tunnel_policy`);
    }

    /** Progress of a bulk agent upgrade */
    getUpgradeBatch(pid: string, batchId: string): Promise<t.UpgradeBatch> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agent_upgrades/${encodeURIComponent(batchId)}`);
    }

    /**
     * Show the usage statistics
     * Whether they are shared, the message as it would be sent now, what each of its fields
     * is for, and the last attempt to send one. If available is false, this build has nobody to send
     * them to, and nothing is asked or sent. Needs admin:settings.
     */
    getUsageStatistics(): Promise<t.Statistics> {
        return this.#http.json("GET", `/api/v1/admin/usage-statistics`);
    }

    /**
     * Get a user
     * Needs admin:users.
     */
    getUser(id: string): Promise<t.UserBody> {
        return this.#http.json("GET", `/api/v1/users/${encodeURIComponent(id)}`);
    }

    /**
     * Get server version
     * Returns the server's build version, commit, and date. Public — no auth required. Strict subset of /api/v1/info; safe to expose to unauthenticated callers.
     */
    getVersion(): Promise<t.VersionResponse> {
        return this.#http.json("GET", `/api/v1/version`);
    }

    /**
     * Hide the notice of a new version
     * For all administrators, until the version after it is out. Needs admin:settings.
     */
    hideNewVersion(version: string): Promise<void> {
        return this.#http.none("POST", `/api/v1/admin/new-version/${encodeURIComponent(version)}/hide`);
    }

    /**
     * Recent log lines a host's agent forwarded
     * Newest forwarded agent and plugin log lines, oldest first, from the
     * server's in-memory window, how many lines each plugin has there, plus whether the agent supports and is
     * currently streaming log forwarding.
     */
    hostLogs(pid: string, hid: string, query?: HostLogsQuery): Promise<t.HostLogsResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/logs`, { query });
    }

    /**
     * Get what a host used over time
     * Needs hosts:read. Processor, memory, swap, load, network and file systems as average and
     * maximum per step, oldest first. A longer time has longer steps. A value the
     * host did not report is absent. Points further apart than step_seconds have a
     * gap between them: nothing was recorded.
     */
    hostMetrics(pid: string, hid: string, query?: HostMetricsQuery): Promise<t.HostMetrics> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/metrics`, { query });
    }

    /**
     * How far the plugins of a host are
     * The newest round in which the server installed plugins on the host: on a new
     * host all of them, after an upgrade of the server those that changed. With
     * plugins:read also the current step, what failed, and the plugins of the last
     * 5 rounds that changed after the number in after; pass next for the rest.
     */
    hostPreparation(pid: string, hid: string, query?: HostPreparationQuery): Promise<t.HostPreparationView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/preparation`, { query });
    }

    /**
     * Read system information of a host
     * What the agent reports now: hardware, system, load and addresses. For a
     * host that is offline, get the host: it has the last known values. Needs
     * hosts:read.
     */
    hostSysinfo(pid: string, hid: string): Promise<t.SysInfoResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/sysinfo`);
    }

    /**
     * Create the certificate authority of a project
     * Answers the existing one if there is one. Needs projects:pki.
     */
    initProjectCa(pid: string): Promise<t.CaResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/ca`);
    }

    /**
     * Read what a version of a plugin asks for
     * Fetches the version from the marketplace, or from the server for a plugin that
     * comes with it, checks its signature and returns its manifest: the
     * capabilities with every command, path and host. Send build_sha256 back with
     * the install, so that only the files read here are installed.
     */
    inspectMarketplacePlugin(id: string, version: string): Promise<t.MarketplaceBuildInfo> {
        return this.#http.json("GET", `/api/v1/marketplace/plugins/${encodeURIComponent(id)}/versions/${encodeURIComponent(version)}`);
    }

    /**
     * Read a plugin manifest before installing it
     * Parses and validates a plugin.yaml and returns the plugin id, version,
     * publisher key id and requested capabilities, so the web UI can show
     * them before an install from files. With publisher_pubkey, also checks
     * that the manifest's signature.key_id names that key (key_id_error when
     * not) and returns publisher_status, how an install would classify the key
     * (system, trusted, marketplace or unknown). withdrawn_reason says why the
     * plugin index withdrew this version, if it did. Touches no agent and stores
     * nothing; the agent verifies the signature at install time.
     */
    inspectPlugin(body: t.InspectRequest): Promise<t.InspectResponse> {
        return this.#http.json("POST", `/api/v1/plugins/inspect`, { body });
    }

    /** Install a plugin from the marketplace catalog */
    installMarketplacePlugin(pid: string, agentId: string, body: t.InstallMarketplaceRequest): Promise<t.InstallResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/install_marketplace`, { body });
    }

    /**
     * Install a plugin from inline artefacts
     * Streams the manifest, wasm and signature to the agent and returns
     * the install progression. Refused with 409 when the agent's advertised
     * support lacks a host function or feature the build needs; the agent
     * refuses such a build itself too (progress error_code needs_agent_upgrade).
     */
    installPlugin(pid: string, agentId: string, body: t.InstallRequest): Promise<t.InstallResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins`, { body });
    }

    /** Install a system plugin from the server's bundle */
    installSystemPlugin(pid: string, agentId: string, body: t.InstallSystemRequest): Promise<t.InstallResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/install_system`, { body });
    }

    /**
     * Create an enrollment token
     * An agent enrolls in the project with it. The token is in the answer and is
     * shown only this once. ttl_seconds and max_uses of 0 mean the defaults of
     * the server; a body that is not valid counts as none. Needs hosts:enroll.
     */
    issueEnrollmentToken(pid: string, body?: t.IssueEnrollmentTokenRequest): Promise<t.IssueEnrollmentTokenResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/pat-tokens`, { body });
    }

    /**
     * Create an install link
     * Answers commands to paste on a host: they download the agent, install it
     * and enroll it. The link is shown only this once. Needs hosts:enroll,
     * and admin:settings for a server_endpoint that is new to the server, which then remembers it.
     */
    issueInstallArtifact(pid: string, body: t.IssueInstallRequest): Promise<t.IssueInstallResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/install-artifacts`, { body });
    }

    /**
     * Create a personal access token
     * The token is in the answer and is shown only this once. Its scopes must be
     * permissions the caller holds; without any it gets all of them. ttl_seconds
     * is 90 days by default and at most a year. Needs a signed-in session: a
     * token cannot create another one.
     *
     * The body can also be a document of kind token, which can limit it to chosen
     * projects: see /api/v1/access/schema.json. A mistake in it is answered with
     * problems. A field that neither of the two has is refused.
     * Answers confirmation_required without the header X-Platypus-Confirmation: see
     * confirm_identity.
     */
    issuePat(body: t.IssueAccountPATRequest): Promise<t.IssueAccountPATResponse> {
        return this.#http.json("POST", `/api/v1/account/pat`, { body });
    }

    /**
     * List the open links for new users and new passwords
     * Who used a link, and when, is in the activity log. Needs admin:users.
     */
    listAccountLinks(): Promise<{ links?: t.OpenLinkJSON[] }> {
        return this.#http.json("GET", `/api/v1/account-links`);
    }

    /**
     * List a project's activity
     * Newest first. Repeated reads may be coalesced into one row with
     * count, first_at and last_at. A long command is shortened in meta;
     * full_command has all of it, and q finds it there, for callers with
     * inventory:history in the project.
     */
    listActivities(pid: string, query?: ListActivitiesQuery): Promise<t.ListActivitiesResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/activities`, { query });
    }

    /**
     * List the messages of an alert channel
     * Needs alerts:manage. The latest first, with how many alerts and hosts each told of and
     * whether it arrived. What waits to join a message is not in the list.
     */
    listAlertChannelDeliveries(pid: string, id: string, query?: ListAlertChannelDeliveriesQuery): Promise<t.AlertChannelDeliveriesPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels/${encodeURIComponent(id)}/deliveries`, { query });
    }

    /**
     * List alert channels
     * Needs alerts:manage. The oldest first, without the values of the settings.
     */
    listAlertChannels(pid: string, query?: ListAlertChannelsQuery): Promise<t.AlertChannelsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels`, { query });
    }

    /**
     * List mutes
     * What holds back messages about alerts now or will, and what did in the last 90
     * days: the running, the planned, then those that are over. Mutes of a rule whose kind the caller may not read
     * are left out.
     */
    listAlertMutes(pid: string, query?: ListAlertMutesQuery): Promise<t.AlertMutesPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/alert_mutes`, { query });
    }

    /**
     * List alert rules
     * The built-in rules first, one per kind, then the others by age. Rules on
     * SSH keys are listed for callers with inventory:read, those on logins for
     * callers with inventory:history.
     */
    listAlertRules(pid: string, query?: ListAlertRulesQuery): Promise<t.AlertRulesPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/alert_rules`, { query });
    }

    /**
     * List alerts
     * The last seen first. Alerts on SSH keys are listed for callers with
     * inventory:read, those on logins for callers with inventory:history; others
     * are left out.
     */
    listAlerts(pid: string, query?: ListAlertsQuery): Promise<t.AlertsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/alerts`, { query });
    }

    /**
     * List activity across all projects (global admin)
     * Same filters as the project listing, plus scope. full_command needs
     * inventory:history among the scopes of a token.
     */
    listAllActivities(query?: ListAllActivitiesQuery): Promise<t.ListActivitiesResponse> {
        return this.#http.json("GET", `/api/v1/activities`, { query });
    }

    /**
     * List the file transfers of all projects
     * Newest first. Needs files:read on the server.
     */
    listAllTransfers(query?: ListAllTransfersQuery): Promise<t.TransferListResponse> {
        return this.#http.json("GET", `/api/v1/transfers`, { query });
    }

    /**
     * List archived hosts
     * Needs hosts:read.
     */
    listArchivedHosts(pid: string, query?: ListArchivedHostsQuery): Promise<{ hosts?: t.HostResponse[]; next_cursor?: string }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/archived`, { query });
    }

    /**
     * Host login timeline
     * One page of the host's logins, failed logins, sudo, su, boots and
     * shutdowns, newest first. An event that two logs have is listed once,
     * with both in sources. coverage, on the first page, says since when the
     * timeline is complete. Names typed in failed logins that are no account
     * may be passwords and are hidden unless the caller holds
     * inventory:secrets; commands are masked as in the command history.
     */
    listAuthEvents(pid: string, hid: string, query?: ListAuthEventsQuery): Promise<t.HostAuthEvents> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/auth-events`, { query });
    }

    /**
     * Hosts of a backup check
     * One page of the hosts that the check applies to and how it went there, those with a problem
     * first.
     */
    listBackupCheckHosts(pid: string, cid: string, query?: ListBackupCheckHostsQuery): Promise<t.BackupCheckHosts> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/backup-checks/${encodeURIComponent(cid)}/hosts`, { query });
    }

    /**
     * Backup checks of a project
     * What backups the project expects, on which hosts, and on how many of them each check is good,
     * has a problem or could not be checked.
     */
    listBackupChecks(pid: string): Promise<t.BackupChecks> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/backup-checks`);
    }

    /**
     * Host command history
     * One page of the command history recorded on the host, newest first,
     * redacted under the host's policy. Filter by user, shell or substring.
     */
    listCommandHistory(pid: string, hid: string, query?: ListCommandHistoryQuery): Promise<t.CommandHistoryResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/command-history`, { query });
    }

    /**
     * List the configuration auditors of a host
     * What an audit of this host can run. Needs hosts:read.
     */
    listConfigAuditors(pid: string, hid: string): Promise<{ auditors?: t.AvailableAuditorResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/config-auditors`);
    }

    /**
     * List the configuration audits of a host
     * Newest first, without what they found. Needs hosts:read.
     */
    listConfigAudits(pid: string, hid: string, query?: ListConfigAuditsQuery): Promise<{ audits?: t.AuditSummaryResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/config-audits`, { query });
    }

    /**
     * List the links for displays of a project
     * Needs projects:settings.
     */
    listDisplays(pid: string): Promise<{ displays?: t.DisplayLinkJSON[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/displays`);
    }

    /**
     * List enrollment tokens
     * Newest first, without the tokens themselves. Needs hosts:enroll.
     */
    listEnrollmentTokens(pid: string, query?: ListEnrollmentTokensQuery): Promise<{ next_cursor?: string; tokens?: t.EnrollmentTokenListItem[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/pat-tokens`, { query });
    }

    /**
     * Changes of the watched files of a host
     * One page of the changes, the last first, with the state before and after. A change
     * happened between after_at_unix and seen_at_unix; who made it is not known. With a
     * path, also the file as the first scan found it. Checksums need files:read, the rest
     * inventory:read.
     */
    listFileChanges(pid: string, hid: string, query?: ListFileChangesQuery): Promise<t.FileChanges> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/file-integrity/changes`, { query });
    }

    /**
     * Changed files on the hosts of a project
     * The changes of watched files that nobody has reviewed. The same new state of the
     * same path on several hosts is one, those on the most hosts first; at most 200.
     * Needs inventory:read.
     */
    listFileGroups(pid: string, query?: ListFileGroupsQuery): Promise<t.FileGroups> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/file-changes`, { query });
    }

    /**
     * List the roles a user can have on the server
     * assignable says whether the caller may give the role. Needs admin:users.
     */
    listGlobalRoles(): Promise<{ roles?: t.RoleChoice[] }> {
        return this.#http.json("GET", `/api/v1/users/roles`);
    }

    /**
     * Host autostart entries
     * One page of what starts by itself on the host (cron, at, systemd, init,
     * shell startup files, SSH rc files, desktop autostart) and of the sudoers
     * rules, as collected. Startup files and scripts come without their text:
     * flags name the lines that look suspicious. Commands are masked unless
     * the caller holds inventory:secrets.
     */
    listHostAutostart(pid: string, hid: string, query?: ListHostAutostartQuery): Promise<t.HostAutostartEntries> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/autostart/entries`, { query });
    }

    /**
     * What a backup check found over time
     * One page of the newest files, the last first: path, size and time of each new one, or of
     * each good run of a unit. Files that were deleted since are in it too.
     */
    listHostBackups(pid: string, hid: string, cid: string, query?: ListHostBackupsQuery): Promise<t.BackupFiles> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/backups/${encodeURIComponent(cid)}`, { query });
    }

    /**
     * Changes on a host
     * What appeared, went or changed in the host's inventory
     * between two collections, the last seen first. It happened between after_at_unix
     * and seen_at_unix; who did it is not known. The first collection of a kind is what
     * later ones are compared with (since_unix). Commands are masked without
     * inventory:secrets. Needs inventory:read.
     */
    listHostChanges(pid: string, hid: string, query?: ListHostChangesQuery): Promise<t.HostInventoryChanges> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/changes`, { query });
    }

    /**
     * Host container images
     * One page of the host's images by tag, those without one last, with size,
     * digests and how many containers of the host use them.
     */
    listHostContainerImages(pid: string, hid: string, query?: ListHostContainerImagesQuery): Promise<t.HostContainerImages> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/images`, { query });
    }

    /**
     * Host containers
     * One page of the host's containers, running ones first, with ports, mounts,
     * networks, restart policy, labels, what weakens their isolation, and flags for
     * the rules that apply. Environment variables are not collected, and labels come
     * without their values but for a few. Commands are masked unless the caller holds
     * inventory:secrets.
     */
    listHostContainers(pid: string, hid: string, query?: ListHostContainersQuery): Promise<t.HostContainerList> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/list`, { query });
    }

    /**
     * Files that hold credentials
     * One page of the files that tools keep credentials in, in the homes and in the
     * system: path, owner, mode, size, time and flags for who can get at them. The
     * server has no content of them.
     */
    listHostCredentialFiles(pid: string, hid: string, query?: ListHostCredentialFilesQuery): Promise<t.AuditItemsCredentialfilesFile> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/credential-files/files`, { query });
    }

    /**
     * Versions of developer tools on a host
     * One page of the versions of runtimes and tools, those of the system first: where
     * each is, what installed it, whose home it is in, and whether its plain name leads
     * to it. version is empty when no file says it. Needs inventory:read.
     */
    listHostDeveloperTools(pid: string, hid: string, query?: ListHostDeveloperToolsQuery): Promise<t.AuditItemsTool> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/developer-tools/items`, { query });
    }

    /**
     * Git repositories on a host
     * One page of the repositories in homes, /srv, /opt and /var/www: path, owner,
     * branch, commit, upstream, remotes, and when HEAD last moved. Addresses of remotes
     * come without user name, password and query. Whether files are changed and who made
     * the last commit is not known. Needs inventory:read.
     */
    listHostGitRepositories(pid: string, hid: string, query?: ListHostGitRepositoriesQuery): Promise<t.AuditItemsGitreposRepository> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/git-repositories/items`, { query });
    }

    /**
     * Parts of a host's hardware and kernel
     * One page of the parts: the machine, processors, memory, devices, disks, loaded
     * kernel modules and the running kernel. The field named by type has the part.
     * Serial numbers, UUIDs, module parameters and the kernel command line are masked
     * without inventory:secrets; redaction and masked_values say so. No filter looks
     * into them.
     */
    listHostHardware(pid: string, hid: string, query?: ListHostHardwareQuery): Promise<t.AuditItemsPart> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/hardware/items`, { query });
    }

    /**
     * What the host listens on
     * Asks the host's agent for its listening TCP and UDP sockets, by port, each
     * with the processes that have it, their user, systemd service and container.
     * Needs rpc:invoke. Nothing is stored. exposure says whether an address is loopback; the firewall is
     * not considered. Command lines are masked under the host's policy, and names of
     * containers need inventory:read. owners_supported is false when the host's plugin
     * cannot tell the process: before sys-net-linux 1.1.0, on macOS and on Windows.
     */
    listHostListeners(pid: string, hid: string, query?: ListHostListenersQuery): Promise<t.HostListeners> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/listeners`, { query });
    }

    /**
     * Machines on the networks of a host
     * One page of the machines the host spoke to on its networks, by MAC, who answered
     * last first: addresses, the host's interface, whether it is a router, and what the
     * project knows of it, such as the host that has this MAC. Needs inventory:read.
     */
    listHostNeighbours(pid: string, hid: string, query?: ListHostNeighboursQuery): Promise<t.AuditItemsNeighbour> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/neighbours/items`, { query });
    }

    /**
     * Listeners, firewall, resolvers and certificates
     * One page of what listens for others, what the firewall does with the rest, who
     * answers DNS questions, and the TLS certificates in the usual places of servers.
     * Each item has a type and the field of that name.
     */
    listHostNetworkSecurity(pid: string, hid: string, query?: ListHostNetworkSecurityQuery): Promise<t.AuditItemsNetworksecurityItem> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/network-security/items`, { query });
    }

    /**
     * Pending updates, repositories and trusted keys
     * One page of the pending updates, their numbers and how old they are, whether the
     * host updates by itself or needs a restart, its repositories and the keys it trusts.
     * Each item has a type and the field of that name. A number that is absent is not
     * known, which is not zero.
     */
    listHostPackageAudit(pid: string, hid: string, query?: ListHostPackageAuditQuery): Promise<t.AuditItemsPackageauditItem> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/package-audit/items`, { query });
    }

    /**
     * List a host's reports
     * The stored reports, the newest first, without their data.
     */
    listHostReports(pid: string, hid: string, query?: ListHostReportsQuery): Promise<t.HostReportsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/reports`, { query });
    }

    /**
     * Services and timers of a host
     * One page of the services and timers by name, as the last collection found them: the
     * state, how and when the last run ended, when it last ended well, and the automatic
     * restarts. Command lines and environments are not collected. Of a host with OpenRC
     * only the state and the number of restarts are known.
     */
    listHostServices(pid: string, hid: string, query?: ListHostServicesQuery): Promise<t.AuditItemsService> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/services/items`, { query });
    }

    /**
     * List the connections of a host
     * Newest first. next_cursor is "" on the last page. Needs hosts:read.
     */
    listHostSessions(pid: string, hid: string, query?: ListHostSessionsQuery): Promise<{ next_cursor?: string; sessions?: t.SessionView[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/sessions`, { query });
    }

    /**
     * Host SSH keys
     * One page of the public keys of the host's SSH audit: its own host keys,
     * then the authorized keys by user. Values of options such as command=
     * are masked unless the caller holds inventory:secrets.
     */
    listHostSshKeys(pid: string, hid: string, query?: ListHostSshKeysQuery): Promise<t.HostSSHKeys> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/ssh-keys`, { query });
    }

    /**
     * Timeline of a host
     * What happened on the host and to it, newest first: changes, logins, commands,
     * connections of its agent, alerts, and what people did through Platypus. Needs
     * hosts:read; each source also needs its own permission. sources lists them all, and
     * what each needs. One that the caller may not read is left out, or refused when asked
     * for by name. Rows are as in the source's own list, masked in the same way.
     */
    listHostTimeline(pid: string, hid: string, query?: ListHostTimelineQuery): Promise<t.HostTimeline> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/timeline`, { query });
    }

    /**
     * List the file transfers of a host
     * Newest first. Needs files:read.
     */
    listHostTransfers(pid: string, hid: string, query?: ListHostTransfersQuery): Promise<t.TransferListResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/transfers`, { query });
    }

    /**
     * Who works on the hosts now
     * Open terminals, desktops and tunnels, running transfers and tasks, and commands
     * that run for more than 2 seconds, the longest first, at most 500. Look before you
     * restart something. It never says which command, file or port. Needs activity:read.
     */
    listHostWork(pid: string, query?: ListHostWorkQuery): Promise<t.HostWorkList> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/host_work`, { query });
    }

    /**
     * List a project's hosts
     * One page of the project's live (unarchived) hosts, with their tags
     * and latest security-scan summary, in hostname order unless sort says
     * otherwise; ties are in hostname order. A page
     * holds limit hosts (default 50, at most 200); pass next_cursor
     * back as cursor for the next page (absent on the last page), with the
     * same filters and order.
     * total counts the matching hosts over all pages.
     * Repeat tag to filter: tag=key keeps hosts
     * with that tag (any value), tag=key=value those with exactly that
     * value; several tags mean all of them. Keys and values match as
     * stored (case-sensitive). The other filters may be repeated too and
     * keep the hosts with any of the values; hosts/filters lists the values.
     * Sorting by last_seen puts all online hosts together, as they were
     * when the first page was read. Answers 304 when If-None-Match names the
     * current ETag. Needs hosts:read.
     */
    listHosts(pid: string, query?: ListHostsQuery): Promise<t.HostListResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts`, { query });
    }

    /**
     * List the results of a run
     * One per host and check, by the name of the host. unknown means that the stored
     * data does not say. change compares with the run before. Checks whose source the
     * caller may not read are left out (hidden_checks).
     */
    listInspectionResults(pid: string, id: string, query?: ListInspectionResultsQuery): Promise<t.InspectionResultsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inspection_runs/${encodeURIComponent(id)}/results`, { query });
    }

    /**
     * List the runs of an inspection
     * The latest first, with the number of hosts by result for each check.
     */
    listInspectionRuns(pid: string, id: string, query?: ListInspectionRunsQuery): Promise<t.InspectionRunsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inspections/${encodeURIComponent(id)}/runs`, { query });
    }

    /**
     * List inspections
     * The oldest first, each with its latest run. A run leaves out the checks whose
     * source the caller may not read (hidden_checks).
     */
    listInspections(pid: string, query?: ListInspectionsQuery): Promise<t.InspectionsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inspections`, { query });
    }

    /**
     * List install links
     * Newest first, without the links themselves. Needs hosts:enroll.
     */
    listInstallArtifacts(pid: string, query?: ListInstallArtifactsQuery): Promise<{ install_artifacts?: t.InstallListItem[]; next_cursor?: string }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/install-artifacts`, { query });
    }

    /** Agent platforms the active release channel provides */
    listInstallPlatforms(): Promise<t.InstallPlatformsResponse> {
        return this.#http.json("GET", `/api/v1/install/platforms`);
    }

    /**
     * Changes on the hosts of a project
     * As the changes on a host, for all hosts of the project but archived ones. Needs
     * inventory:read.
     */
    listInventoryChanges(pid: string, query?: ListInventoryChangesQuery): Promise<t.InventoryChanges> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/changes`, { query });
    }

    /**
     * List the certificates of agents
     * Highest serial number first. Needs projects:pki.
     */
    listIssuedCerts(pid: string, query?: ListIssuedCertsQuery): Promise<{ certs?: t.IssuedCertItem[]; next_cursor?: string }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/certs`, { query });
    }

    /**
     * List join keys
     * Those that can be used, newest first, without the keys themselves. Needs hosts:enroll.
     */
    listJoinKeys(pid: string, query?: ListJoinKeysQuery): Promise<{ keys?: t.JoinKey[]; next_cursor?: string }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/join-keys`, { query });
    }

    /**
     * List your permissions
     * Every permission the caller holds in at least one project or on the
     * server: what a token of theirs may have as scopes.
     */
    listMyPermissions(): Promise<{ permissions?: string[] }> {
        return this.#http.json("GET", `/api/v1/account/permissions`);
    }

    /**
     * Machines on the networks of a project's hosts
     * One page of the machines that hosts of the project spoke to on their networks, by
     * MAC: addresses, when and by which host it was seen, and its state, the first that
     * applies of agent (a host of the project has the MAC), expected (someone marked it),
     * on_server (the server knows it as a host, but not in this project), router, host_address (a host has
     * its address but another MAC) and no_agent. Machines that did not speak to a host
     * lately are not in it. Needs inventory:read.
     */
    listNetworkMachines(pid: string, query?: ListNetworkMachinesQuery): Promise<t.NetworkMachines> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/network-machines`, { query });
    }

    /**
     * List your personal access tokens
     * Without the tokens themselves.
     */
    listPats(query?: ListPatsQuery): Promise<{ tokens?: t.AccountPATListItem[] }> {
        return this.#http.json("GET", `/api/v1/account/pat`, { query });
    }

    /**
     * List hosts that wait for approval
     * Needs hosts:read.
     */
    listPendingHosts(pid: string, query?: ListPendingHostsQuery): Promise<{ hosts?: t.HostResponse[]; next_cursor?: string }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/pending`, { query });
    }

    /**
     * List all permissions
     * Every permission a role can have. Needs admin:roles.
     */
    listPermissions(): Promise<{ permissions?: t.PermissionDTO[] }> {
        return this.#http.json("GET", `/api/v1/admin/permissions`);
    }

    /**
     * List plugin publisher keys
     * The system publisher key first, then every key the server has seen
     * (in an install, or reported by an agent) or the marketplace index
     * lists, by key id. status is system, trusted, marketplace (listed by
     * the index for the plugins in marketplace_plugins) or unknown.
     * pubkey is empty for a key known only by id. Paged (?limit=, default 50,
     * at most 200; ?cursor=next_cursor). Needs admin:settings.
     */
    listPluginPublishers(query?: ListPluginPublishersQuery): Promise<t.PluginPublishersJSON> {
        return this.#http.json("GET", `/api/v1/plugins/publishers`, { query });
    }

    /**
     * List the plugins of a host
     * Needs plugins:read.
     */
    listPlugins(pid: string, agentId: string): Promise<{ plugins?: t.InstalledPlugin[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins`);
    }

    /**
     * Hosts whose plugins the server installed
     * The newest round of each host that has one, the last written first.
     */
    listPreparations(pid: string, query?: ListPreparationsQuery): Promise<t.PreparedHosts> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/preparations`, { query });
    }

    /**
     * What is broken on a project's hosts
     * One page of the problems that the last collections found, one for each thing and what
     * is wrong with it, the worst first: a RAID without a disk, for example. coverage says
     * of how many hosts nothing is known, which does not mean that they are well. Security
     * findings are not here. Needs inventory:read.
     */
    listProblems(pid: string, query?: ListProblemsQuery): Promise<t.Problems> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/problems`, { query });
    }

    /**
     * List the processes of a host
     * What the agent reports now, at most 500 processes. Needs hosts:read.
     */
    listProcesses(pid: string, hid: string, query?: ListProcessesQuery): Promise<t.ProcessListResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/processes`, { query });
    }

    /**
     * List the members of a project
     * Needs projects:read.
     */
    listProjectMembers(pid: string): Promise<{ members?: t.MemberResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/members`);
    }

    /**
     * List the roles a member can have
     * assignable says whether the caller may give the role. Needs projects:read.
     */
    listProjectRoles(pid: string): Promise<{ roles?: t.RoleChoice[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/roles`);
    }

    /**
     * List secrets
     * Newest first and with revoked ones, without the values. Needs
     * projects:secrets.
     */
    listProjectSecrets(pid: string): Promise<{ secrets?: t.ProjectSecretItem[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/secrets`);
    }

    /**
     * List projects
     * The projects the caller may see: every one for a global admin, for others
     * those they are a member of.
     */
    listProjects(): Promise<{ projects?: t.ProjectResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects`);
    }

    /**
     * List the recordings of terminals and desktops
     * total counts all that match. recording_enabled and retention_days tell how
     * the server records now. Needs recordings:read.
     */
    listRecordings(pid: string, query?: ListRecordingsQuery): Promise<t.RecordingPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings`, { query });
    }

    /**
     * List resumable plugin jobs
     * Newest first, without results. Optional filters: agent_id, host_id,
     * plugin_id, method, state; limit defaults to 50 (max 500). Without
     * inventory:history the request of a job that runs a command is shortened.
     */
    listResumableJobs(pid: string, query?: ListResumableJobsQuery): Promise<Record<string, t.ResumableJobResponse[]>> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-jobs`, { query });
    }

    /**
     * List resumable-job schedules
     * Optional agent_id narrows to that agent's schedules plus the
     * project-wide ones. Without inventory:history the request of a schedule
     * that runs a command is shortened.
     */
    listResumableSchedules(pid: string, query?: ListResumableSchedulesQuery): Promise<Record<string, t.ResumableScheduleResponse[]>> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-job-schedules`, { query });
    }

    /**
     * List roles
     * Without their permissions; get one role for those. Needs admin:roles.
     */
    listRoles(query?: ListRolesQuery): Promise<{ roles?: t.RoleDTO[] }> {
        return this.#http.json("GET", `/api/v1/admin/roles`, { query });
    }

    /**
     * List the security checks of a host
     * What a scan of this host can run. Needs hosts:read.
     */
    listSecurityChecks(pid: string, hid: string): Promise<{ checks?: t.AvailableCheckResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/security-checks`);
    }

    /**
     * List the security findings of a project
     * From the newest scan of each host. Needs hosts:read.
     */
    listSecurityFindings(pid: string, query?: ListSecurityFindingsQuery): Promise<t.FindingsPageResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/security-findings`, { query });
    }

    /**
     * List the security scans of a host
     * Newest first, without what they found. Needs hosts:read.
     */
    listSecurityScans(pid: string, hid: string, query?: ListSecurityScansQuery): Promise<{ scans?: t.ScanSummaryResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/security-scans`, { query });
    }

    /**
     * List the messages to an alert channel of the server
     * Needs admin:settings. The latest first.
     */
    listServerChannelDeliveries(id: string, query?: ListServerChannelDeliveriesQuery): Promise<t.AlertChannelDeliveriesPage> {
        return this.#http.json("GET", `/api/v1/admin/alert_channels/${encodeURIComponent(id)}/deliveries`, { query });
    }

    /**
     * List the alert channels of the server
     * Needs admin:settings. These channels are told of all projects. The oldest first, without the values
     * of the settings.
     */
    listServerChannels(query?: ListServerChannelsQuery): Promise<t.AlertChannelsPage> {
        return this.#http.json("GET", `/api/v1/admin/alert_channels`, { query });
    }

    /**
     * List the connections of the hosts of a project
     * Newest first unless sort says otherwise. next_cursor is "" on the last
     * page. Needs hosts:read.
     */
    listSessions(pid: string, query?: ListSessionsQuery): Promise<{ next_cursor?: string; sessions?: t.SessionView[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/sessions`, { query });
    }

    /**
     * List server settings
     * Each with its value, default and where the value comes from. Needs
     * admin:settings.
     */
    listSettings(): Promise<{ settings?: t.SettingDescriptor[] }> {
        return this.#http.json("GET", `/api/v1/admin/settings`);
    }

    /**
     * Hosts whose stored inventory is no longer updated
     * The look-only hosts that do not provide data that is stored of them, with the
     * time of the newest of it. Needs inventory:read.
     */
    listStoppedInventory(pid: string, query?: ListStoppedInventoryQuery): Promise<t.StoppedInventory> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/stopped`, { query });
    }

    /** List the plugins that come with the server */
    listSystemPlugins(): Promise<t.SystemPluginsResponse> {
        return this.#http.json("GET", `/api/v1/system-plugins`);
    }

    /**
     * List your open terminals
     * The terminals that you opened with keep=true, on all devices and in all projects
     * where you have hosts:exec, the oldest first. For an access token there are none.
     */
    listTerminals(): Promise<t.KeptTerminals> {
        return this.#http.json("GET", `/api/v1/terminals`);
    }

    /**
     * List the file transfers of a project
     * Newest first. Needs files:read.
     */
    listTransfers(pid: string, query?: ListTransfersQuery): Promise<t.TransferListResponse> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/transfers`, { query });
    }

    /**
     * List open tunnels
     * The caller's own; with projects:settings those of everyone in the project.
     */
    listTunnels(pid: string): Promise<{ tunnels?: t.TunnelResponse[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/tunnels`);
    }

    /**
     * List users
     * With their roles in the projects the caller can see; other_projects counts
     * the others. Needs admin:users.
     */
    listUsers(): Promise<{ users?: t.UserListing[] }> {
        return this.#http.json("GET", `/api/v1/users`);
    }

    /**
     * Known vulnerabilities of a project's hosts
     * One page of the vulnerabilities that the installed packages have according to their
     * distribution, one for each CVE and package, the worst first. Repairs that a distribution
     * took over into an older version count. states says of how many hosts nothing is known.
     * Packages that are not of the distribution are never compared. Needs inventory:read.
     */
    listVulnerabilities(pid: string, query?: ListVulnerabilitiesQuery): Promise<t.Vulnerabilities> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/vulnerabilities`, { query });
    }

    /**
     * Hosts with a vulnerability
     * One page of the hosts that have a vulnerability in a package, with the installed version
     * and the one that repairs it. Needs inventory:read.
     * @param vulnerability Id of the vulnerability
     * @param package_ Package
     */
    listVulnerabilityHosts(pid: string, vulnerability: string, package_: string, query?: ListVulnerabilityHostsQuery): Promise<t.VulnerableHosts> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/vulnerabilities/hosts`, { query: { vulnerability: vulnerability, package: package_, ...query } });
    }

    /**
     * List the watched files of a host
     * One page of the watched files by path, each in its last known state. One that is
     * known not to exist has the type missing. Checksums need files:read, the rest
     * inventory:read.
     */
    listWatchedFiles(pid: string, hid: string, query?: ListWatchedFilesQuery): Promise<t.WatchedFiles> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/file-integrity/files`, { query });
    }

    /**
     * Sign in with a password
     * Answers a session token for a person. Programs use a personal access token
     * instead. For a user with a second factor, the right password without
     * a right code answers second_factor_required: send all three again.
     */
    login(body: t.LoginRequest): Promise<t.LoginResponse> {
        return this.#http.json("POST", `/api/v1/auth/login`, { body });
    }

    /**
     * Sign out
     * Ends the session or the personal access token the request was made with, and
     * nothing else.
     */
    logout(): Promise<void> {
        return this.#http.none("POST", `/api/v1/auth/logout`);
    }

    /**
     * See what a link is for
     * That does not use it up. The secret is the credential.
     */
    lookAtAccountLink(body: t.LinkRequest): Promise<t.LinkPurpose> {
        return this.#http.json("POST", `/api/v1/auth/link`, { body });
    }

    /**
     * Look on at a terminal or desktop that somebody shares
     * A WebSocket for the web UI, with the token as for open_terminal. A binary message
     * from the server is output, first the screen as it is; one to the server is what
     * the guest types, which is dropped unless the owner allowed it. A text message is
     * JSON: the server sends "about" (whose terminal it is), "size" and "state" (who
     * types, and what you may do); the guest sends {"type": "ask"} to ask to type and
     * {"type": "stop"} to give that back, and {"type": "redraw"} for the whole screen
     * again. It closes with code 4010 and the reason
     * "ended", "unshared", "behind" (you read too slowly) or "unseen" (you were not
     * invited, and the page of the owner is gone), and with 4004 when your access ends.
     * Without a WebSocket it says why you may not look on.
     * Of a desktop, a binary message is one update of the picture: messages of RFB,
     * each after its length in 32 bits (little-endian), as one frame of zstd. What the
     * guest sends is input in RFB or in the fast path of RDP, whichever "about" names;
     * {"type": "pointer"} is where the owner's pointer is, or that of the guest "name", and
     * {"type": "alive"} comes every 5 seconds as long as the agent answers.
     * Needs hosts:read and recordings:read, and with uninvited=true projects:settings.
     * To type needs hosts:exec too, and at a desktop desktops:open instead.
     */
    lookOnTerminal(pid: string, id: string, query?: LookOnTerminalQuery): Promise<void> {
        return this.#http.none("GET", `/api/v1/projects/${encodeURIComponent(pid)}/shared/${encodeURIComponent(id)}/ws`, { query });
    }

    /**
     * Say that a machine is expected
     * Marks a machine as expected, with a note of what it is, or takes the mark away. A
     * marked machine is not deleted by the retention. Needs hosts:annotate.
     */
    markNetworkMachine(pid: string, mac: string, body: t.MarkNetworkMachineRequest): Promise<void> {
        return this.#http.none("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/network-machines/${encodeURIComponent(mac)}`, { body });
    }

    /**
     * Say when the marketplace was last refreshed
     * status is the text never_synced before the first time. configured is false
     * on a server without a marketplace address. official says that it is the official
     * directory, official_available that the setting plugins.official_index can turn it on.
     */
    marketplaceStatus(): Promise<{ configured?: boolean; official?: boolean; official_available?: boolean; status?: unknown }> {
        return this.#http.json("GET", `/api/v1/marketplace/status`);
    }

    /** List the versions of a marketplace plugin */
    marketplaceVersions(id: string): Promise<{ versions?: t.PluginRow[] }> {
        return this.#http.json("GET", `/api/v1/marketplace/plugins/${encodeURIComponent(id)}/versions`);
    }

    /**
     * Change when a mute ends
     * Needs alerts:ack. It must not be over.
     */
    moveAlertMuteEnd(pid: string, id: string, body: t.MoveAlertMuteEndRequest): Promise<t.AlertMuteView> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/alert_mutes/${encodeURIComponent(id)}`, { body });
    }

    /**
     * List the scripts that ran on a new host
     * The first one first, each with how it ended. A script with new_hosts runs once on
     * each host that is approved after that was turned on. Needs hosts:exec.
     */
    newHostRuns(pid: string, hid: string): Promise<t.NewHostRuns> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/new_host_runs`);
    }

    /**
     * Give a personal access token a new secret
     * The answer has the token with its new secret, only this once. Its ID
     * and permissions stay, and its end without expires_in_days. The old secret works
     * for another day, or as long as old_secret_seconds says, but not longer than it
     * would have without this; one from before that ends now. Needs a signed-in session.
     * Answers confirmation_required without the header X-Platypus-Confirmation: see
     * confirm_identity.
     */
    newPatSecret(tid: string, body?: t.NewSecretRequest): Promise<t.IssueAccountPATResponse> {
        return this.#http.json("POST", `/api/v1/account/pat/${encodeURIComponent(tid)}/secret`, { body });
    }

    /**
     * Make new recovery codes
     * The old ones stop working. Answers the new ones, only once. Needs a browser
     * session, not a token.
     */
    newRecoveryCodes(body: t.ProofBody): Promise<t.RecoveryCodes> {
        return this.#http.json("POST", `/api/v1/account/second-factor/recovery-codes`, { body });
    }

    /**
     * Make a secret for an authenticator app
     * Stores nothing: send the secret back with a code of the app to turn the
     * second factor on. Needs a browser session, not a token.
     */
    newSecondFactor(): Promise<t.NewSecondFactor> {
        return this.#http.json("POST", `/api/v1/account/second-factor/new`);
    }

    /**
     * Open the desktop of a host
     * A WebSocket that speaks RFB, the protocol of VNC, or RDP beginning with
     * RDCleanPath, with a desktop on a port of the host itself. A program sends its token in the Authorization header; a browser
     * cannot, and sends it as the subprotocol "Bearer.<token>" next to "desktop".
     * Both switches must be on, and the project must list the port. Whoever opens it
     * signs in at the desktop as with any VNC viewer; the server never learns the password.
     * Close codes: 1012 the server restarts, 4001 the desktop ended or did not answer,
     * 4002 the agent connected again, 4003 the connection to the host was lost, 4004
     * the access ended. The reason says more.
     * Desktops are in the activity log. Needs desktops:open.
     * @param protocol The protocol
     * @param port The port on the host
     */
    openDesktop(pid: string, agentId: string, protocol: "vnc" | "rdp" | (string & {}), port: number, query?: OpenDesktopQuery): Promise<void> {
        return this.#http.none("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/desktop/ws`, { query: { protocol: protocol, port: port, ...query } });
    }

    /**
     * Download the recording of a desktop
     * What the desktop showed, as messages of VNC in packed blocks with an index at the end.
     * Takes a Range header. What was typed is not in it, beyond what the screen shows: see
     * desktop_input. Needs recordings:read.
     */
    openDesktopRecording(pid: string, id: string): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}/desktop`);
    }

    /**
     * Get what was typed in the recording of a desktop
     * As desktop_pointer, and also: [ms, who, "down", key, text], where key is the number of an
     * X11 keysym and the text is left out if the key writes none; [ms, who, "up", key]; and
     * [ms, who, "paste", text]. They can hold passwords. A text over 64 kB is {bytes, sha256}.
     * Each call is in the activity log. Needs recordings:read and recordings:read-input.
     */
    openDesktopRecordingInput(pid: string, id: string): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}/desktop_input`);
    }

    /**
     * Get the pointer in the recording of a desktop
     * A line of JSON for each event: [ms, who, "move", x, y] or [ms, who, "buttons", x, y,
     * bits of the buttons that are down]. Needs recordings:read.
     */
    openDesktopRecordingPointer(pid: string, id: string): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}/desktop_pointer`);
    }

    /**
     * Download a recording
     * An asciinema v2 file with what the terminal showed. What was typed is not in it:
     * see cast_with_input. Always the whole file, a Range header changes nothing.
     * Needs recordings:read.
     */
    openRecordingCast(pid: string, id: string): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}/cast`);
    }

    /**
     * Download a recording with what was typed
     * The complete asciinema v2 file, with input events ("i"). They can hold passwords
     * that the terminal did not show. Takes a Range header. Each call is in the activity
     * log. Needs recordings:read and recordings:read-input.
     */
    openRecordingCastWithInput(pid: string, id: string): Promise<Answer> {
        return this.#http.send("GET", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}/cast_with_input`);
    }

    /**
     * Open an SSH connection to a host
     * A WebSocket that speaks SSH in binary messages, with the agent as the SSH server.
     * It is what "platypus-cli ssh proxy" gives to ssh, scp, rsync and editors. SSH asks
     * for no key and no password. Shells, commands and files are those of the user that
     * the role of the caller names on the host. Ports can be forwarded to localhost of
     * the host only.
     * Close codes: 1000 it ended, 1012 the server restarts, 4002 the agent connected
     * again, 4003 the connection to the host was lost, 4004 the access ended, with the
     * reason "turned_off" if a project admin turned ssh off.
     * The activity log has the connection, each command, and that a shell, files or a port
     * were opened. What has a terminal is recorded if the server records terminals; if
     * the recording cannot begin, it starts all the same, and the activity log has "shell.unrecorded". Needs hosts:exec.
     */
    openSsh(pid: string, agentId: string, query?: OpenSshQuery): Promise<void> {
        return this.#http.none("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/ssh/ws`, { query });
    }

    /**
     * Open a tunnel
     * Forwards ports through a host. The answer has a code that connects the
     * tunnel once, within a minute, at /api/v1/tunnels/{id}/ws. Needs tunnels:open.
     */
    openTunnel(pid: string, body: t.OpenTunnelRequest): Promise<t.OpenTunnelResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/tunnels`, { body });
    }

    /**
     * Check for package updates
     * Refreshes the package lists of each host and says what an update would change;
     * it installs nothing. Linux hosts with apt or dnf, whose agent runs as root. The
     * answer is a bulk task of kind package_check: read its hosts for the packages. For a known
     * vulnerability a host has a code: updatable, repaired, needs_restart, needs_service_restart or
     * not_known; or it failed with held, blocked, needs_pro, no_repair, no_kernel_package,
     * unsupported or not_root. Needs hosts:exec.
     */
    packageUpdatesCheck(pid: string, body: t.PackageCheck): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/package_updates/check`, { body });
    }

    /**
     * Install package updates
     * On the hosts where the check found updates: 5 at a time, and none is begun after
     * one failed. Each host works out again what to install, by the rule of the check, and
     * its result has what changed. For a known vulnerability it says in code what became of it:
     * repaired, needs_restart, needs_service_restart, still_there or not_known. The answer is a
     * bulk task of kind package_install. Needs hosts:exec.
     */
    packageUpdatesInstall(pid: string, body: t.PackageInstall): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/package_updates/install`, { body });
    }

    /**
     * Plugin compatibility of an agent
     * What the agent advertised it can run (host functions, feature flags) and
     * the plugin versions the server holds back from it, with the reason.
     */
    pluginCompat(pid: string, agentId: string): Promise<t.PluginCompatJSON> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugin_compat`);
    }

    /**
     * Read the log of a plugin
     * What the agent keeps in memory, oldest first. Needs hosts:logs.
     */
    pluginLogs(pid: string, agentId: string, pluginId: string, query?: PluginLogsQuery): Promise<{ entries?: t.PluginLogEntryJSON[] }> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}/logs`, { query });
    }

    /**
     * List the plugins of an agent that have a report
     * The enabled plugins with a method "report". It needs the permission to call
     * plugins, as the report itself does, and not the one to see all plugins.
     */
    pluginReports(pid: string, agentId: string): Promise<t.PluginReports> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugin_reports`);
    }

    /**
     * List available plugin updates
     * Per plugin and publisher key, from the server's snapshot of what the
     * project's agents reported installed (refreshed on connect and whenever the
     * server lists or changes an agent's plugins): the versions installed and on
     * how many hosts, the newest version the marketplace index lists signed by the
     * same key (versions compared by semver), and how many hosts run an older
     * one. A version signed by another key is never offered. Paged by plugin id
     * (?limit=, default 50, at most 200; ?cursor=next_cursor).
     */
    pluginUpdates(pid: string, query?: PluginUpdatesQuery): Promise<t.PluginUpdates> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/plugins/updates`, { query });
    }

    /**
     * Preview a plugin upgrade or rollback
     * Fetches the version from the marketplace, or from the server for a plugin that comes with it, and compares it with the plugin
     * the agent runs now (a live list): the scope change over the grant the
     * upgrade would keep (granted families the new version still requests, plus
     * granted_capabilities), whether it needs approval, the publisher key's status
     * and whether the agent can run it. An older version previews a rollback. An
     * agent that does not report declared scopes gives scope_change.known false.
     */
    pluginUpgradePreview(pid: string, agentId: string, pluginId: string, body: t.PluginUpgradePreviewRequest): Promise<t.PluginUpgradePreview> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}/upgrade_preview`, { body });
    }

    /**
     * Preview a message about a host
     * Needs alerts:manage, and with host_id also hosts:read, inventory:read and, for people,
     * activity:read. Sends and stores nothing. A template that cannot be used is no error of
     * the request: the answer has the problem with its line. fields are those that a template
     * may have with these settings.
     */
    previewHostMessage(pid: string, body: t.PreviewHostMessageFields): Promise<t.HostPreview> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels/preview`, { body });
    }

    /**
     * Preview a message about a host for a channel of the server
     * Needs admin:settings, and with host_id the permissions of the preview of a project's
     * channel in all projects.
     */
    previewServerHostMessage(body: t.PreviewHostMessageFields): Promise<t.HostPreview> {
        return this.#http.json("POST", `/api/v1/admin/alert_channels/preview`, { body });
    }

    /**
     * Read what a big screen shows of a project
     * Its hosts by place, the open alerts and what the hosts use, in one small answer:
     * no addresses, no titles of alerts and no people. It counts the hosts and alerts
     * that the caller may see, and is up to 10 seconds old. Needs hosts:read.
     */
    projectDisplay(pid: string): Promise<t.Display> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/display`);
    }

    /**
     * Change which files a project watches
     * Replaces the project's own paths, at most 50, and the defaults that are off. The
     * next scan of each host uses it. Needs inventory:policy.
     */
    putFileWatch(pid: string, body: t.PutFileWatchRequest): Promise<t.FileWatchView> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/file-watch`, { body });
    }

    /**
     * Read what a display on a wall shows
     * The bearer token is the secret of a link for a display (create_display). The hosts
     * are named only if the link says so. The code display_ended says that the link does
     * not work, or not any more; every other error may pass. A link may ask 30 times a minute.
     */
    readDisplay(): Promise<t.Display> {
        return this.#http.json("GET", `/api/v1/display`);
    }

    /**
     * Read packages, services or listening ports for a comparison
     * Reads one of the lists that are not collected automatically from the agents
     * of up to 10 hosts, and stores it in place of the host's last one. Answers
     * with the outcome of each host: one that is offline, lacks the plugin or has
     * collection disabled by its policy keeps what was stored. Rate limited.
     */
    readHostLists(pid: string, body: t.ReadHostListsBody): Promise<t.HostListsRead> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/compare/read`, { body });
    }

    /**
     * List the ready-made scripts
     * They come with the server, each with its text and, in English and Chinese, what it
     * does. To run one, save a copy of it as a script with the interpreter sh. Needs hosts:exec.
     */
    readyScriptList(pid: string): Promise<t.ReadyScripts> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/ready_scripts`);
    }

    /**
     * Collect the host's login events now
     * Reads what is new in the host's login records and logs and answers with
     * the number of new events, since when the timeline is complete, and what
     * could not be read. Rate limited.
     */
    refreshAuthEvents(pid: string, hid: string): Promise<t.AuthEventsRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/auth-events/refresh`);
    }

    /**
     * Collect the host command history now
     * Runs the command-history collector on the host and reports how many
     * entries were recorded. Rate limited.
     */
    refreshCommandHistory(pid: string, hid: string): Promise<t.RefreshHistoryResult | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/command-history/refresh`);
    }

    /**
     * Collect the host autostart inventory now
     * Runs the autostart collector on the host, stores the result and answers
     * with the number of entries, the number of findings by severity and what
     * could not be read. Rate limited.
     */
    refreshHostAutostart(pid: string, hid: string): Promise<t.AutostartRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/autostart/refresh`);
    }

    /**
     * Look for the host's backups now
     * Lists the directories of the checks on the host, stores the result and answers with it. No
     * file is opened. Rate limited.
     */
    refreshHostBackups(pid: string, hid: string): Promise<t.HostBackups | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/backups/refresh`);
    }

    /**
     * Collect the host's containers now
     * Asks the container runtimes on the host, stores the result and answers with
     * the number of containers and images, the number of findings by severity and
     * what could not be read. Rate limited.
     */
    refreshHostContainers(pid: string, hid: string, query?: RefreshHostContainersQuery): Promise<t.ContainersRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/refresh`, { query });
    }

    /**
     * Look for the host's credential files now
     * Runs the collector on the host, stores the result and answers with the number
     * of files, the number of findings by severity and what could not be looked at.
     * Rate limited.
     */
    refreshHostCredentialFiles(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/credential-files/refresh`);
    }

    /**
     * Look for the host's developer tools now
     * Runs the collector on the host, stores the result and answers with the number
     * of versions and what could not be read. Rate limited. Needs inventory:refresh.
     */
    refreshHostDeveloperTools(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/developer-tools/refresh`);
    }

    /**
     * Collect the host environment now
     * Runs the environment collector on the host and returns the fresh
     * snapshot, redacted for the caller. Rate limited.
     */
    refreshHostEnvironment(pid: string, hid: string): Promise<t.HostEnvironmentResult | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/env/refresh`);
    }

    /**
     * Scan the watched files of a host now
     * Looks at the watched files, records what changed and answers as the read does.
     * Rate limited. Needs inventory:refresh.
     */
    refreshHostFileIntegrity(pid: string, hid: string): Promise<t.HostFileIntegrity | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/file-integrity/refresh`);
    }

    /**
     * Look for the host's Git repositories now
     * Runs the collector on the host, stores the result and answers with the number
     * of repositories, the number of findings by severity and what could not be looked
     * at. Rate limited. Needs inventory:refresh.
     */
    refreshHostGitRepositories(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/git-repositories/refresh`);
    }

    /**
     * Collect the host's hardware now
     * Runs the collector on the host, stores the result and answers with the number
     * of parts, the number of findings by severity and what could not be read. Rate
     * limited.
     */
    refreshHostHardware(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/hardware/refresh`);
    }

    /**
     * Ask a host for its neighbours now
     * Reads the host's table of neighbours, stores it, adds the machines to the project's
     * list and answers with their number. Nothing is sent into the network. Refused
     * unless the inventory policy of the host switches the collection on. Rate limited.
     * Needs inventory:refresh.
     */
    refreshHostNeighbours(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/neighbours/refresh`);
    }

    /**
     * Collect the host's network security now
     * Runs the collector on the host, stores the result and answers with the number
     * of items, the number of findings by severity and what could not be looked at.
     * Rate limited.
     */
    refreshHostNetworkSecurity(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/network-security/refresh`);
    }

    /**
     * Collect the host's updates and package trust now
     * Runs the collector on the host, stores the result and answers with the number
     * of items, the number of findings by severity and what could not be looked at.
     * Rate limited.
     */
    refreshHostPackageAudit(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/package-audit/refresh`);
    }

    /**
     * Look at the host's services now
     * Runs the collector on the host, stores the result and answers with the number of
     * services and timers and the number of findings by severity. Rate limited.
     */
    refreshHostServices(pid: string, hid: string): Promise<t.AuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/services/refresh`);
    }

    /**
     * Collect the host SSH audit now
     * Runs the SSH collector on the host, stores the audit and answers with
     * its counts, the number of findings by severity and what could not be
     * read. Rate limited.
     */
    refreshHostSshAudit(pid: string, hid: string): Promise<t.SSHAuditRefreshed | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/ssh-audit/refresh`);
    }

    /**
     * Read the host's packages now
     * Reads the list of installed packages from the host. The server compares it with the known
     * vulnerabilities within a minute; the answer is how the last comparison went. Rate limited.
     */
    refreshHostVulnerabilities(pid: string, hid: string): Promise<t.HostVulnerabilityCheck | t.StillReadingJSON> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/vulnerabilities/refresh`);
    }

    /**
     * Refresh the marketplace now
     * Needs plugins:manage on the server.
     */
    refreshMarketplace(): Promise<{ plugin_count?: number }> {
        return this.#http.json("POST", `/api/v1/marketplace/refresh`);
    }

    /**
     * Reject a host
     * Its agent may not connect again. A connection that is open stays open;
     * revoke the certificate to end it. Needs hosts:manage.
     */
    rejectHost(pid: string, hid: string, body?: t.ApprovalDecisionRequest): Promise<{ status?: string }> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/reject`, { body });
    }

    /**
     * Give alerts back
     * Needs alerts:ack. Nobody works on these alerts any more, and channels that
     * were told of them hear so, with the urgency of the alert. Only open alerts that
     * the caller has are changed and counted. An id that names no alert is a 404, as
     * when taking them.
     */
    releaseAlerts(pid: string, body: t.ReleaseAlertsRequest): Promise<t.ReleasedAlerts> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alerts/release`, { body });
    }

    /**
     * Remove a host and its agent
     * The agent deletes what it made on the host and ends. Its certificates are
     * revoked and the host is archived, also when the agent is offline or too old
     * to clean up: agent says so. left names what is still on the host. The host's
     * history stays. Needs hosts:manage.
     */
    removeHost(pid: string, hid: string, body?: t.ApprovalDecisionRequest): Promise<t.RemovedHost> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/remove`, { body });
    }

    /**
     * Remove the passkeys of a user
     * For somebody who lost a device. Signs them out everywhere; tokens stay. The
     * caller must hold every permission that the user has. Needs admin:users and a
     * signed-in session, for an administrator with account_password (and code). For anybody
     * else it answers confirmation_required without the header X-Platypus-Confirmation: see
     * confirm_identity.
     */
    removePasskeys(id: string, body: t.ProofBody): Promise<void> {
        return this.#http.none("POST", `/api/v1/users/${encodeURIComponent(id)}/passkeys/remove`, { body });
    }

    /**
     * Remove a member
     * The caller must hold every permission of the role the member has. Needs
     * projects:settings.
     */
    removeProjectMember(pid: string, uid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/members/${encodeURIComponent(uid)}`);
    }

    /**
     * Remove the second factor of a user
     * For somebody who lost the phone. Signs them out everywhere; tokens stay. The
     * caller must hold every permission that the user has. Needs admin:users and a
     * signed-in session, for an administrator with account_password (and code). For anybody
     * else it answers confirmation_required without the header X-Platypus-Confirmation: see
     * confirm_identity.
     */
    removeSecondFactor(id: string, body: t.ProofBody): Promise<void> {
        return this.#http.none("POST", `/api/v1/users/${encodeURIComponent(id)}/second-factor/remove`, { body });
    }

    /**
     * Let a new host take over an old one
     * For a host that is marked as conflicting with replace_host_id: its agent
     * takes over the id, name, tags and history of that host, the certificates
     * of the old agent are revoked, and the entry of the new host goes away.
     * If the new host works already, its sessions, recordings, transfers and jobs
     * move along, and the rest of its data is deleted; its connection closes
     * once. To keep both, approve the host. Needs hosts:manage.
     */
    replaceHost(pid: string, hid: string, body: t.ReplaceHostRequest): Promise<{ host?: t.HostResponse; removed_host_id?: string; status?: string }> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/replace`, { body });
    }

    /**
     * Replace a role
     * The body is a document of kind role (/api/v1/access/schema.json) with the slug
     * of this role. A built-in role keeps its name and where it can be given. Needs
     * admin:roles. To add an admin permission to a role that somebody has on the
     * server, or take one out, sign in and send {"document": the document, "account_password": …, "code": …}.
     * For a permission more in another role, or another host_user, a signed-in session sends the
     * header X-Platypus-Confirmation: see confirm_identity.
     */
    replaceRole(slug: string, body: Record<string, unknown>, query?: ReplaceRoleQuery): Promise<t.RoleDetail> {
        return this.#http.json("PUT", `/api/v1/admin/roles/${encodeURIComponent(slug)}`, { body, query, headers: ["If-Match"] });
    }

    /**
     * Reset a server setting
     * The value of the configuration file or the default applies again. Needs
     * admin:settings, and for auth.require_second_factor a signed-in session.
     */
    resetSetting(key: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/admin/settings/${encodeURIComponent(key)}`);
    }

    /**
     * Restart a container
     * Restarts a container of Docker or Podman and collects the host's containers again.
     * What depends on it is not restarted. Needs hosts:exec. Rate limited.
     */
    restartContainer(pid: string, hid: string, cid: string): Promise<t.ContainerActionResult> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/${encodeURIComponent(cid)}/restart`);
    }

    /**
     * Restore an archived host
     * Needs hosts:manage.
     */
    restoreHost(pid: string, hid: string, body?: t.ApprovalDecisionRequest): Promise<{ status?: string }> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/restore`, { body });
    }

    /**
     * Send a failed alert message again
     * Needs alerts:manage. The ids are in the deliveries of an alert. The message goes out
     * within seconds, with all its attempts.
     */
    retryAlertDelivery(pid: string, id: string): Promise<t.RetriedAlertDelivery> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alert_deliveries/${encodeURIComponent(id)}/retry`);
    }

    /**
     * Install the missing plugins of a host again
     * Installs the plugins of the server that the host lacks or has in another
     * version, and does not wait for it: GET preparation tells how far it is. Does
     * nothing while they are being installed already. Needs plugins:manage.
     */
    retryPreparation(pid: string, hid: string): Promise<void> {
        return this.#http.none("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/preparation/retry`);
    }

    /**
     * Send a failed message of the server again
     * Needs admin:settings. The message goes out within seconds, with all its attempts.
     */
    retryServerDelivery(id: string): Promise<t.RetriedAlertDelivery> {
        return this.#http.json("POST", `/api/v1/admin/alert_deliveries/${encodeURIComponent(id)}/retry`);
    }

    /**
     * Revoke an enrollment token
     * Revoking it again changes nothing. Needs hosts:enroll.
     */
    revokeEnrollmentToken(pid: string, tid: string, query?: RevokeEnrollmentTokenQuery): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/pat-tokens/${encodeURIComponent(tid)}`, { query });
    }

    /**
     * Revoke an install link
     * Revoking it again changes nothing. Needs hosts:enroll.
     */
    revokeInstallArtifact(pid: string, did: string, query?: RevokeInstallArtifactQuery): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/install-artifacts/${encodeURIComponent(did)}`, { query });
    }

    /**
     * Revoke a certificate of an agent
     * Its agent cannot connect with it again. Revoking it again changes nothing.
     * Needs projects:pki.
     */
    revokeIssuedCert(pid: string, serial: string, query?: RevokeIssuedCertQuery): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/certs/${encodeURIComponent(serial)}`, { query });
    }

    /**
     * Revoke a join key
     * No host can join with it any more; those that did stay. Needs hosts:enroll.
     */
    revokeJoinKey(pid: string, kid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/join-keys/${encodeURIComponent(kid)}`);
    }

    /**
     * Revoke one of your personal access tokens
     * Also answers 204 when there is no such token. Needs a signed-in session: a
     * token can revoke only itself.
     */
    revokePat(tid: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/account/pat/${encodeURIComponent(tid)}`);
    }

    /**
     * Revoke a secret
     * Revoking it again changes nothing. Needs projects:secrets.
     */
    revokeProjectSecret(pid: string, sid: string, query?: RevokeProjectSecretQuery): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/secrets/${encodeURIComponent(sid)}`, { query });
    }

    /**
     * Make a new control proof
     * Saves a new token. If the agent is connected it is written at once;
     * last_error says why that failed. Needs hosts:exec.
     */
    rotateControlProof(pid: string, hid: string): Promise<t.HostControlProofResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/control-proof/rotate`);
    }

    /**
     * Run an inspection
     * Judges the data stored for the hosts in scope, also of offline ones; nothing is
     * collected and no host is asked. The answer is the run, which goes on by itself.
     * Needs hosts:scan.
     */
    runInspection(pid: string, id: string): Promise<t.InspectionRunView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/inspections/${encodeURIComponent(id)}/run`);
    }

    /**
     * Save the settings of a plugin
     * Replaces all settings of this plugin on this host and sends them to it; {} takes them away.
     * The plugin, and whoever controls the host, can read the value of each secret named here.
     * not_sent says why the host does not have them yet: it gets them when it connects.
     * Needs plugins:manage; to name a secret, also projects:secrets.
     */
    savePluginSettings(pid: string, agentId: string, pluginId: string, body: t.PluginSettingsRequest): Promise<t.PluginSettings> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}/settings`, { body });
    }

    /**
     * Create a script
     * With a schedule it also runs by itself, with the right of who saved it last. With
     * new_hosts it runs once on each host that is approved from then on.
     * Needs hosts:exec.
     */
    scriptCreate(pid: string, body: t.ScriptFields): Promise<t.ScriptView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/scripts`, { body });
    }

    /**
     * Delete a script
     * Its runs stay, and those under way go on. Needs hosts:exec.
     */
    scriptDelete(pid: string, id: string): Promise<t.DeletedScript> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/scripts/${encodeURIComponent(id)}`);
    }

    /**
     * Get a script
     * With its text and its latest run. Needs hosts:exec.
     */
    scriptGet(pid: string, id: string): Promise<t.ScriptView> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/scripts/${encodeURIComponent(id)}`);
    }

    /**
     * Count the hosts of a script
     * Those in scope now that have the interpreter's system, and the others, which a
     * run leaves out. Needs hosts:exec.
     * @param interpreter sh, bash, python3 or powershell
     */
    scriptHosts(pid: string, interpreter: string, query?: ScriptHostsQuery): Promise<t.ScriptHosts> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/script_hosts`, { query: { interpreter: interpreter, ...query } });
    }

    /**
     * List scripts
     * The oldest first, each with its latest run, without their text. Needs hosts:exec.
     */
    scriptList(pid: string, query?: ScriptListQuery): Promise<t.ScriptsPage> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/scripts`, { query });
    }

    /**
     * Run a script
     * On its own hosts, or on those named. Hosts of another system than the
     * interpreter's are left out. The answer is the bulk task that runs it, as the caller.
     * Needs hosts:exec.
     */
    scriptRun(pid: string, id: string, body?: t.ScriptRun): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/scripts/${encodeURIComponent(id)}/run`, { body });
    }

    /**
     * Change a script
     * Absent fields stay; scope and schedule are replaced as a whole. From then on the
     * schedule runs with the right of the caller, whatever was changed, and starts again
     * if it had turned itself off. Runs under way keep the text they have. Needs hosts:exec.
     */
    scriptUpdate(pid: string, id: string, body: t.ScriptChange): Promise<t.ScriptView> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/scripts/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Search login events across a project
     * The login events of the project's hosts that are not archived, newest
     * first, hidden and masked as in the per-host timeline. A hidden name is
     * not found by the user filter either.
     */
    searchAuthEvents(pid: string, query?: SearchAuthEventsQuery): Promise<t.AuthEventSearchResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/auth-events/search`, { query });
    }

    /**
     * Search command history across a project
     * Matches command history over the project's live hosts, newest first,
     * under inventory:history and each host's redaction. Text that is masked
     * is not searched.
     */
    searchCommandHistory(pid: string, query?: SearchCommandHistoryQuery): Promise<t.HistorySearchResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/command-history/search`, { query });
    }

    /**
     * Search environment variables across a project
     * Matches environment variables over the project's live hosts, under
     * the same permissions and redaction as the per-host view. Matching
     * runs on the redacted text, so it never reveals more than the caller
     * could read on the host.
     */
    searchEnvironment(pid: string, query?: SearchEnvironmentQuery): Promise<t.EnvSearchResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/env/search`, { query });
    }

    /**
     * Search what uses the space of a file system
     * The agent reads the names and sizes of all files of the file system, for at
     * most 10 minutes. The answer has a line of JSON every second with progress; the
     * last line has result, or error and code. A search that fails before the first
     * line answers with a status as usual. Closing the request cancels the search,
     * and the result of the last one is kept. One search runs per host. Needs
     * files:read. Rate limited.
     */
    searchHostDiskSpace(pid: string, hid: string, body: t.DiskSpaceSearchBody): Promise<t.DiskSpaceEvent> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/disk-space/search`, { body });
    }

    /**
     * Search the logs of many hosts
     * Looks for a text, upper and lower case alike, in the journal, in a file with its
     * rotated files, or in the log of a container by name, on up to 100 Linux hosts and
     * over at most 7 days. The logs are read on the hosts now, and nothing of them is
     * stored. The answer has a line of JSON with host for each host as it is done; the
     * last line has result, or error and code. A search that fails before the first line
     * answers with a status as usual. Closing the request ends it on the hosts too. A
     * host reads for at most 30 seconds and 256 MiB of files, and all hosts together
     * give at most 5000 entries; stopped says when there is more. Secrets are masked by
     * the inventory policy before the text is compared. The text is kept in the activity
     * log, for those with inventory:history. One search runs per person. Needs files:read.
     * Rate limited.
     */
    searchLogs(pid: string, body: t.LogSearchBody): Promise<t.LogSearchEvent> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/logs/search`, { body });
    }

    /**
     * List the plugins of the marketplace
     * By name, each in its newest version.
     */
    searchMarketplace(query?: SearchMarketplaceQuery): Promise<{ plugins?: t.PluginRow[] }> {
        return this.#http.json("GET", `/api/v1/marketplace/plugins`, { query });
    }

    /**
     * Search SSH keys across a project
     * Every place a key is in over the project's hosts that are not archived,
     * by fingerprint or comment, or without either every key, as of each
     * host's last collection. Option values are masked as in the per-host list.
     */
    searchSshKeys(pid: string, query?: SearchSshKeysQuery): Promise<t.SSHKeySearchResult> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/ssh-keys/search`, { query });
    }

    /**
     * Count the users without a second factor
     * Of all users and of the administrators, as auth.require_second_factor means
     * them. Needs admin:settings.
     */
    secondFactorCoverage(): Promise<t.SecondFactorCoverage> {
        return this.#http.json("GET", `/api/v1/admin/second-factor`);
    }

    /**
     * Scan a host for security problems
     * Starts a resumable job with the checks, and answers it: get_resumable_job says
     * how it goes, and get_security_scan has the result once it is done. Naming checks or
     * categories runs only those and keeps what the others found last. Needs
     * hosts:scan.
     */
    securityScan(pid: string, hid: string, body?: t.RescanRequest): Promise<t.ResumableJobResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/security-scan`, { body });
    }

    /**
     * Change the remote desktop settings of a project
     * Replaces all of them, also for open desktops: one that is not allowed any more
     * ends. A desktop is named by protocol and port, such as vnc:5900 or rdp:3389. Needs
     * projects:settings.
     */
    setDesktopPolicy(pid: string, body: t.DesktopPolicyRequest): Promise<t.DesktopPolicyResponse> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/desktop_policy`, { body });
    }

    /**
     * Let files of a project go directly between hosts and computers
     * Switched off, copies go on through the server. Needs projects:settings.
     */
    setDirectPolicy(pid: string, body: t.DirectPolicyRequest): Promise<t.DirectPolicy> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/direct_policy`, { body });
    }

    /**
     * Set the inventory policy of a host
     * Replaces the host's inventory policy. {"inherit": true} removes it, so
     * that the project's applies. Needs inventory:policy.
     */
    setHostInventoryPolicy(pid: string, hid: string, body: t.SetInventoryPolicyRequest): Promise<t.InventoryPolicyView> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/inventory/policy`, { body });
    }

    /**
     * Set a host's note
     * Replaces the host's free-form note. Needs hosts:annotate.
     */
    setHostNote(pid: string, hid: string, body: t.SetHostNoteBody): Promise<t.HostNoteView> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/note`, { body });
    }

    /**
     * Say whether a host carries the connections of others
     * A host marked with never carries nobody, whatever the project says. It may
     * still reach the server through others. Needs projects:settings.
     */
    setHostRelay(pid: string, hid: string, body: t.HostRelayRequest): Promise<void> {
        return this.#http.none("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/relay`, { body });
    }

    /**
     * Add or update a host tag
     * Adds a tag, or replaces the value of an existing key. Needs
     * hosts:annotate. A key is a short label (letters, digits and - _ . : /);
     * the value may be empty for a bare key.
     */
    setHostTag(pid: string, hid: string, body: t.SetHostTagBody): Promise<t.HostTagView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/tags`, { body });
    }

    /**
     * Set the inventory policy
     * Replaces the project's inventory policy. {"inherit": true} removes it, so
     * that the default applies. Needs inventory:policy.
     */
    setInventoryPolicy(pid: string, body: t.SetInventoryPolicyRequest): Promise<t.InventoryPolicyView> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/policy`, { body });
    }

    /**
     * Let hosts join a project with a key
     * Switching it off refuses all join keys; they work again when it is switched on.
     * Needs projects:settings.
     */
    setJoinPolicy(pid: string, body: t.JoinPolicyRequest): Promise<t.JoinPolicy> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/join_policy`, { body });
    }

    /**
     * Let hosts of a project reach the server through others
     * Switching it off cuts off the hosts that need others. Needs projects:settings.
     */
    setRelayPolicy(pid: string, body: t.RelayPolicyRequest): Promise<t.RelayPolicy> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/relay_policy`, { body });
    }

    /**
     * Turn your second factor on, or change the app
     * Signs out all other sessions of the caller; tokens stay. Answers new recovery
     * codes, only once. Needs a browser session, not a token.
     */
    setSecondFactor(body: t.SetSecondFactorRequest): Promise<t.RecoveryCodes> {
        return this.#http.json("PUT", `/api/v1/account/second-factor`, { body });
    }

    /**
     * Change a server setting
     * Needs admin:settings, and for auth.require_second_factor a signed-in session.
     */
    setSetting(key: string, body: { value?: unknown }): Promise<void> {
        return this.#http.none("PUT", `/api/v1/admin/settings/${encodeURIComponent(key)}`, { body });
    }

    /**
     * Turn ssh on or off in a project
     * Off ends the open connections. It is on by default. Needs projects:settings.
     */
    setSshPolicy(pid: string, body: t.SshPolicyRequest): Promise<t.SshPolicyResponse> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/ssh_policy`, { body });
    }

    /**
     * Change the port forwarding settings of a project
     * Replaces the switch and the targets, also for open tunnels. A target is
     * ports with an address range (10.0.3.0/24:443,8000-8100), a name
     * (db.internal:5432, *.internal:443) or host for the host itself (host:80).
     * Needs projects:settings.
     */
    setTunnelPolicy(pid: string, body: t.TunnelPolicyRequest): Promise<t.TunnelPolicyResponse> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/tunnel_policy`, { body });
    }

    /**
     * Share the usage statistics, or not
     * The answer for the whole server, now and after upgrades, until what is sent changes: then
     * nothing is sent before a new yes. After a yes the first message is sent a day later. A no
     * applies at once. Needs admin:settings and a signed-in session.
     */
    setUsageStatistics(body: t.ShareUsageRequest): Promise<t.Statistics> {
        return this.#http.json("PUT", `/api/v1/admin/usage-statistics`, { body });
    }

    /**
     * Share your terminal or desktop
     * A WebSocket for the page of the web UI that opened the terminal or desktop, with the same
     * sign-in. All messages are JSON. The server sends "state": whether it is shared,
     * who looks on, asks to type and may type. The page sends {"type": "share"},
     * "unshare", "take_back", and "allow" or "refuse" with the "guest". While it is
     * not open, nobody else can type.
     */
    shareTerminal(id: string): Promise<void> {
        return this.#http.none("GET", `/api/v1/shared/${encodeURIComponent(id)}/owner/ws`);
    }

    /**
     * Add SSH keys on hosts
     * Adds public keys to the first authorized keys file of one user on each host. A key that
     * is there already stays as it is. Linux hosts whose agent runs as root. The answer is a
     * bulk task of kind ssh_key_add: its hosts say which file was changed. Needs hosts:exec.
     */
    sshKeysAdd(pid: string, body: t.SSHKeysAdd): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/ssh_keys/add`, { body });
    }

    /**
     * Remove SSH keys from hosts
     * Removes every copy of the keys from the authorized keys files that sshd reads, for all
     * accounts of each host. The old file stays beside the new one. A host where nobody could
     * sign in by SSH afterwards stays as it is, with the code needs_approval; last_way_in
     * removes them there too. Open sessions are not ended. The answer is a bulk task of kind
     * ssh_key_remove. Needs hosts:exec.
     */
    sshKeysRemove(pid: string, body: t.SSHKeysRemove): Promise<t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/ssh_keys/remove`, { body });
    }

    /**
     * Start a container
     * Starts a container of Docker or Podman and collects the host's containers again. Needs
     * hosts:exec. Rate limited. Goes on when the client leaves; get_inventory_status shows it.
     */
    startContainer(pid: string, hid: string, cid: string): Promise<t.ContainerActionResult> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/${encodeURIComponent(cid)}/start`);
    }

    /**
     * Start a resumable plugin job
     * Starts a server-driven, segmented plugin job on one agent. The server
     * invokes the plugin repeatedly, passing the continuation token the
     * previous segment returned, until a segment returns no continuation.
     * At most one running/paused job may exist per (agent, plugin, method).
     * Needs rpc:invoke, and for a method of a system plugin the permission of
     * the matching operation too (docs/permissions.md).
     */
    startResumableJob(pid: string, body: t.StartResumableJobRequest): Promise<t.ResumableJobResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/resumable-jobs`, { body });
    }

    /**
     * Upgrade many agents
     * Starts the single-host agent upgrade on each listed agent (or every
     * affected host), a bounded number at a time. Offline agents are skipped and
     * reported. Returns the batch at once (202); poll GET .../agent_upgrades/{batch_id}.
     * A batch holds at most 500 agents (after removing duplicates), else 400.
     * selector (e.g. "tag:env=prod") is recorded in the activity log only.
     * The batch is a stored bulk task of kind agent_upgrade with the same id,
     * see /projects/{pid}/bulk_tasks: it goes on when the server stops.
     */
    startUpgradeBatch(pid: string, body: t.StartUpgradeBatchRequest): Promise<t.UpgradeBatch> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agent_upgrades`, { body });
    }

    /**
     * Stop the agent of a host
     * The agent ends and does not start by itself again, also after a reboot.
     * Its files stay. The answer has the command that starts it, to be run
     * on the host. An agent that something else on the host would start again,
     * such as a container, is not stopped (409, with supervisor). Needs hosts:manage.
     */
    stopAgent(pid: string, hid: string, body?: t.ApprovalDecisionRequest): Promise<t.StoppedAgent> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/stop`, { body });
    }

    /**
     * Stop a container
     * Stops a container of Docker or Podman and collects the host's containers again. One
     * made with --rm is deleted when it stops: then nothing is done and the answer is
     * would_delete, unless delete is true. Needs hosts:exec. Rate limited.
     */
    stopContainer(pid: string, hid: string, cid: string, query?: StopContainerQuery): Promise<t.ContainerActionResult> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/containers/${encodeURIComponent(cid)}/stop`, { query });
    }

    /**
     * Take alerts
     * Needs alerts:ack. The caller works on these alerts now, and channels that were
     * told of them hear so. All or none: an id that names no alert of the project, or
     * one of a kind the caller may not read, is a 404. Alerts that are not open or that
     * the caller has already are not counted. One that somebody else has stays theirs
     * and is in others, unless take_over is set.
     */
    takeAlerts(pid: string, body: t.TakeAlertsRequest): Promise<t.TakenAlerts> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alerts/take`, { body });
    }

    /**
     * Test an alert channel
     * Needs alerts:manage. Sends one message without alerts and waits for the answer, at most
     * 10 seconds. A message that did not arrive is a 200 with ok false and the reason.
     */
    testAlertChannel(pid: string, id: string): Promise<t.AlertChannelTest> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels/${encodeURIComponent(id)}/test`);
    }

    /**
     * Send a test message to an alert channel of the server
     * Needs admin:settings. It waits for the answer of the receiver.
     */
    testServerChannel(id: string): Promise<t.AlertChannelTest> {
        return this.#http.json("POST", `/api/v1/admin/alert_channels/${encodeURIComponent(id)}/test`);
    }

    /**
     * Get a project's topology
     * The hosts of the project and how they are connected, live and as last
     * stored. Needs hosts:read.
     */
    topology(pid: string): Promise<t.TopologySnapshot> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/topology`);
    }

    /**
     * Get how a project's hosts were connected
     * The links of the hosts in a time, with the way that each took. Needs
     * hosts:read.
     */
    topologyHistory(pid: string, query?: TopologyHistoryQuery): Promise<t.TopologyHistory> {
        return this.#http.json("GET", `/api/v1/projects/${encodeURIComponent(pid)}/topology/history`, { query });
    }

    /**
     * Trust a plugin publisher key
     * Plugins signed by a trusted key install even when unknown publishers
     * are not allowed (setting plugins.allow_unknown_publishers). pubkey must
     * have key_id; 409 when the server already knows key_id with another key.
     * Needs admin:settings; recorded as plugin.publisher.trust.
     */
    trustPluginPublisher(keyId: string, body: t.TrustPublisherRequest): Promise<t.PluginPublisherView> {
        return this.#http.json("PUT", `/api/v1/plugins/publishers/${encodeURIComponent(keyId)}`, { body });
    }

    /**
     * Turn your second factor off
     * Refused while the server requires one. Needs a browser session, not a token.
     */
    turnOffSecondFactor(body: t.ProofBody): Promise<void> {
        return this.#http.none("POST", `/api/v1/account/second-factor/remove`, { body });
    }

    /**
     * Take back that a problem is expected
     * Removes a mark. If the problem is still there, it opens an alert. host_id is that of
     * the mark: without it, the mark for every host of the project. Needs
     * inventory:accept.
     * @param kind Kind of the problem
     * @param item Thing it is about
     * @param problem What is wrong with it
     */
    unexpectProblem(pid: string, kind: string, item: string, problem: string, query?: UnexpectProblemQuery): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/problems/expected`, { query: { kind: kind, item: item, problem: problem, ...query } });
    }

    /**
     * Remove a plugin from a host
     * Needs plugins:manage.
     */
    uninstallPlugin(pid: string, agentId: string, pluginId: string, body?: t.UninstallRequest): Promise<{ plugin_id?: string; status?: string }> {
        return this.#http.json("DELETE", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}`, { body });
    }

    /**
     * Stop trusting a plugin publisher key
     * The key stays listed, as unknown. Plugins already installed keep
     * running; new installs signed by it are refused unless unknown
     * publishers are allowed. Needs admin:settings; recorded as
     * plugin.publisher.untrust.
     */
    untrustPluginPublisher(keyId: string): Promise<void> {
        return this.#http.none("DELETE", `/api/v1/plugins/publishers/${encodeURIComponent(keyId)}`);
    }

    /**
     * Change an alert channel
     * Needs alerts:manage. Absent fields and settings stay; an empty setting is removed. Turning a
     * channel off gives up the messages that were not sent yet.
     */
    updateAlertChannel(pid: string, id: string, body: t.AlertChannelFields): Promise<t.AlertChannelView> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/alert_channels/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Change an alert rule
     * Needs alerts:manage. Absent fields stay; params and scope are replaced as a
     * whole. Turning a rule on never reports what happened before; turning it off
     * resolves its active alerts. Other changes leave them as they are.
     */
    updateAlertRule(pid: string, id: string, body: t.AlertRuleFields): Promise<t.AlertRuleView> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/alert_rules/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Change a backup check
     * Replaces the check. Its history stays. With another path or unit, what was known on the
     * hosts is forgotten. Needs inventory:policy.
     */
    updateBackupCheck(pid: string, cid: string, body: t.SaveBackupCheckRequest): Promise<t.BackupCheck> {
        return this.#http.json("PUT", `/api/v1/projects/${encodeURIComponent(pid)}/inventory/backup-checks/${encodeURIComponent(cid)}`, { body });
    }

    /**
     * Change an inspection
     * Absent fields stay; checks and scope are replaced as a whole. Earlier runs keep
     * the checks and hosts they had. Needs alerts:manage.
     */
    updateInspection(pid: string, id: string, body: t.InspectionFields): Promise<t.InspectionView> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/inspections/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Change one of your personal access tokens
     * The body is a document of kind token (/api/v1/access/schema.json), without
     * expires_in_days: the token keeps its secret and its end. What it has open is
     * checked again at once. Needs a signed-in session.
     *
     * A permission, a project or an address more answers confirmation_required without the
     * header X-Platypus-Confirmation: see confirm_identity.
     */
    updatePat(tid: string, body: Record<string, unknown>, query?: UpdatePatQuery): Promise<t.AccountPATDetail> {
        return this.#http.json("PUT", `/api/v1/account/pat/${encodeURIComponent(tid)}`, { body, query, headers: ["If-Match"] });
    }

    /**
     * Change the settings of a project
     * ai_summaries_enabled sends terminal output to the AI service of the
     * server. log_forward_level says which log lines of the agents the server
     * gets: off, error, warn, info or debug. Needs projects:settings.
     */
    updateProject(pid: string, body: t.UpdateProjectRequest): Promise<t.ProjectResponse> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}`, { body });
    }

    /**
     * Change the title of a recording
     * Needs recordings:manage.
     */
    updateRecording(pid: string, id: string, body: t.UpdateRecordingRequest): Promise<t.RecordingView> {
        return this.#http.json("PATCH", `/api/v1/projects/${encodeURIComponent(pid)}/recordings/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Change a role
     * permissions, if given, replaces all of them. A built-in role keeps its
     * name and where it can be given. To add an admin permission to a role that
     * somebody has on the server, or take one out, it takes a signed-in session, with account_password
     * (and code). A permission more in another role answers confirmation_required to a signed-in
     * session without the header X-Platypus-Confirmation: see confirm_identity. Needs admin:roles.
     */
    updateRole(slug: string, body: t.UpdateRoleRequest): Promise<t.RoleDetail> {
        return this.#http.json("PATCH", `/api/v1/admin/roles/${encodeURIComponent(slug)}`, { body });
    }

    /**
     * Change an alert channel of the server
     * Needs admin:settings. Absent fields stay.
     * One that tells of accounts and rights takes a confirmation (see confirm_identity) in the
     * header X-Platypus-Confirmation to be turned off, to lose one of these events or to get another address. An access token
     * cannot do it. A last message goes to where the channel sent until now.
     */
    updateServerChannel(id: string, body: t.AlertChannelFields): Promise<t.AlertChannelView> {
        return this.#http.json("PATCH", `/api/v1/admin/alert_channels/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Change the role or password of a user
     * A new password signs the user out everywhere and revokes their tokens. The
     * caller must hold every permission of the roles involved. Needs
     * admin:users. A personal access token cannot change its owner. To make somebody
     * an administrator, or change the role or password of one, it takes a signed-in
     * session, with account_password (and code). So does remove_passkeys, which
     * goes with a new password for somebody else. For anybody else, a password or a wider
     * role answers confirmation_required to a signed-in session without the header
     * X-Platypus-Confirmation: see confirm_identity.
     */
    updateUser(id: string, body: t.UpdateUserRequest): Promise<t.UserBody> {
        return this.#http.json("PATCH", `/api/v1/users/${encodeURIComponent(id)}`, { body });
    }

    /**
     * Upgrade an agent
     * Waits for the agent to install the build and restart. Look at status in
     * the answer: 200 is also given when the agent reports that the upgrade
     * failed. Needs hosts:upgrade.
     */
    upgradeAgent(pid: string, agentId: string, body?: t.UpgradeRequest): Promise<t.UpgradeResponse> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/upgrade`, { body });
    }

    /**
     * Upgrade or roll back a plugin
     * Installs another marketplace version of a plugin the agent has, keeping
     * its grant: granted families the new version still requests, plus
     * granted_capabilities. The publisher key is vetted as for an install. A
     * version that widens what the plugin may do (a family granted, a path,
     * command or host added, another publisher key, or a change the agent cannot
     * describe) is refused with 409 scope_change_needs_approval unless
     * confirm_scope_change is true (and scope_digest, when sent, matches);
     * the system publisher's builds need no approval.
     */
    upgradePlugin(pid: string, agentId: string, pluginId: string, body: t.PluginUpgradeRequest): Promise<t.PluginUpgradeResponse | t.BulkTaskView> {
        return this.#http.json("POST", `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentId)}/plugins/${encodeURIComponent(pluginId)}/upgrade`, { body });
    }

    /**
     * Create your account with an invitation
     * Uses the link up, and gives no session: sign in afterwards.
     */
    useInvitation(body: t.LinkAccountRequest): Promise<t.UserBody> {
        return this.#http.json("POST", `/api/v1/auth/link/account`, { body });
    }

    /**
     * Set your new password with a link
     * Uses the link up, signs you out everywhere and revokes your tokens. It gives no
     * session: sign in afterwards, with the code if you have a second factor.
     */
    usePasswordLink(body: t.LinkPasswordRequest): Promise<t.UserBody> {
        return this.#http.json("POST", `/api/v1/auth/link/password`, { body });
    }
}

/** What buildCrl can be asked for. */
export interface BuildCrlQuery {
    /** pem for PEM; DER without it */
    format?: "pem" | (string & {});
}

/** What bulkTaskHosts can be asked for. */
export interface BulkTaskHostsQuery {
    /** only these states, separated by commas; failed:needs_approval is failed with that code, failed:!needs_approval with any other, and | separates several codes */
    state?: string;
    /** only these codes, separated by commas */
    code?: string;
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What bulkTaskList can be asked for. */
export interface BulkTaskListQuery {
    /** only these kinds, separated by commas: exec, connect_check, agent_upgrade, plugin_install, plugin_upgrade, package_check, package_install, ssh_key_add, ssh_key_remove, ssh_key_restore, file_send, file_restore, file_delete, file_trash, host_report */
    kind?: string;
    /** unfinished tasks only */
    active?: boolean;
    /** only the runs of this script */
    script_id?: string;
    /** only the tasks of this host */
    host_id?: string;
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What checkAccessDocument can be asked for. */
export interface CheckAccessDocumentQuery {
    /** What a new one must be */
    kind?: "role" | "token" | (string & {});
    /** Slug of the role to change */
    role?: string;
    /** ID of the token to change */
    token?: string;
}

/** What compareHosts can be asked for. */
export interface CompareHostsQuery {
    /** Only rows of these statuses: different | missing | hidden | unknown | same (repeatable) */
    status?: string[];
    /** Substring of the row's group or name */
    q?: string;
    /** The key of a row whose values are cut: only that row, with whole values */
    row?: string;
    /** Rows per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What containerLogs can be asked for. */
export interface ContainerLogsQuery {
    /** How many lines at most (default 200, max 5000) */
    lines?: number;
    /** Only lines from this time on, RFC 3339 */
    since?: string;
}

/** What diffFileChange can be asked for. */
export interface DiffFileChangeQuery {
    /** accepted (the default) or previous */
    against?: string;
}

/** What exportActivities can be asked for. */
export interface ExportActivitiesQuery {
    /** File format (default jsonl) */
    format?: "jsonl" | "csv" | (string & {});
    /** From this time (RFC3339) */
    from?: string;
    /** Until this time (RFC3339) */
    to?: string;
    /** Only these categories, separated by commas */
    category?: string;
    /** Only these actions, separated by commas */
    action?: string;
    /** User name or ID */
    actor?: string;
    /** user, api_token, agent, system or anonymous, separated by commas */
    actor_type?: string;
    /** human, agent or system, separated by commas */
    source?: string;
    /** success, denied or error */
    outcome?: string;
    /** Session ID */
    session_id?: string;
    /** ID of the personal access token used */
    token?: string;
    /** Target type */
    target_type?: string;
    /** Target ID */
    target_id?: string;
    /** Words in the entry */
    q?: string;
    /** Also entries of no project: all of them for a global admin, the caller's own otherwise */
    include_global?: boolean;
}

/** What exportAllActivities can be asked for. */
export interface ExportAllActivitiesQuery {
    /** File format (default jsonl) */
    format?: "jsonl" | "csv" | (string & {});
    /** From this time (RFC3339) */
    from?: string;
    /** Until this time (RFC3339) */
    to?: string;
    /** Only these categories, separated by commas */
    category?: string;
    /** Only these actions, separated by commas */
    action?: string;
    /** User name or ID */
    actor?: string;
    /** user, api_token, agent, system or anonymous, separated by commas */
    actor_type?: string;
    /** human, agent or system, separated by commas */
    source?: string;
    /** success, denied or error */
    outcome?: string;
    /** Session ID */
    session_id?: string;
    /** ID of the personal access token used */
    token?: string;
    /** Target type */
    target_type?: string;
    /** Target ID */
    target_id?: string;
    /** Words in the entry */
    q?: string;
}

/** What exportAuthEvents can be asked for. */
export interface ExportAuthEventsQuery {
    /** csv (default) | json */
    format?: string;
    /** Limit to these host IDs (repeatable) */
    host?: string[];
    /** Only this kind of event, e.g. login, login_failed or sudo */
    kind?: string;
    /** success | failure */
    result?: string;
    /** Exact user name */
    user?: string;
    /** Exact remote address or host name */
    remote?: string;
    /** wtmp | btmp | journal | auth_log; lists every record of that log */
    source?: string;
    /** Exact SHA256 fingerprint of the SSH key used */
    fingerprint?: string;
    /** Only events at or after this Unix time */
    since?: number;
    /** Only events at or before this Unix time */
    until?: number;
    /** Max rows (default and cap: 10000) */
    limit?: number;
    /** X-Inventory-Next-Cursor of the previous export */
    cursor?: string;
}

/** What exportCommandHistory can be asked for. */
export interface ExportCommandHistoryQuery {
    /** csv (default) | json */
    format?: string;
    /** Limit to these host IDs (repeatable) */
    host?: string[];
    /** Only this user's history */
    user?: string;
    /** Only this shell */
    shell?: string;
    /** Match a command substring */
    q?: string;
    /** Only entries at or after this Unix time */
    since?: number;
    /** Only entries at or before this Unix time */
    until?: number;
    /** Rows to skip (default 0) */
    offset?: number;
    /** Max rows (default and cap: the search maximum) */
    limit?: number;
}

/** What exportEnvironment can be asked for. */
export interface ExportEnvironmentQuery {
    /** csv (default) | json */
    format?: string;
    /** Limit to these host IDs (repeatable) */
    host?: string[];
    /** Match variable name (substring unless exact) */
    name?: string;
    /** Match value (substring unless exact) */
    value?: string;
    /** Require exact matches */
    exact?: boolean;
    /** process | file */
    source?: string;
    /** Max rows (default and cap: the search maximum) */
    limit?: number;
}

/** What exportHostComparison can be asked for. */
export interface ExportHostComparisonQuery {
    /** csv (default) | json */
    format?: string;
    /** Only rows of these statuses (repeatable) */
    status?: string[];
    /** Substring of the row's group or name */
    q?: string;
    /** Max rows (default and cap 10000) */
    limit?: number;
    /** X-Inventory-Next-Cursor of the previous export */
    cursor?: string;
}

/** What exportInspectionResults can be asked for. */
export interface ExportInspectionResultsQuery {
    /** only these results, separated by commas: failed, warning, unknown, passed, not_applicable */
    result?: string;
    /** only these checks, separated by commas */
    check?: string;
    /** only these changes, separated by commas: newly_failed, still_failing, fixed, no_longer_known, first */
    change?: string;
    /** only this host */
    host_id?: string;
    /** only hosts whose name contains this */
    q?: string;
}

/** What fsDownload can be asked for. */
export interface FsDownloadQuery {
    /** Start at this byte */
    offset?: number;
    /** At most this many bytes; 0 for all */
    length?: number;
    /** From fs_preview_token */
    user?: string;
    /** From fs_preview_token */
    exp?: number;
    /** From fs_preview_token */
    preview_token?: string;
    /** One range of bytes, such as bytes=100- */
    Range?: string;
    /** The download to go on with, from the header of its first answer */
    "X-Transfer-Id"?: string;
}

/** What fsList can be asked for. */
export interface FsListQuery {
    /** Page size */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
    /** Read from a snapshot */
    browse?: boolean;
    /** snapshot of the previous page; one that has expired is made anew */
    snapshot?: string;
    /** Start of the page in the snapshot */
    offset?: number;
    /** Order in the snapshot */
    sort?: "name" | "size" | "mtime" | "mode" | "type" | (string & {});
    /** Reverse the order */
    desc?: boolean;
    /** Directories before files */
    dirs_first?: boolean;
    /** Without names that start with a dot */
    hide_hidden?: boolean;
    /** Text in the name */
    q?: string;
    /** In the order of the file system, not sorted */
    fs_order?: boolean;
}

/** What fsMkdir can be asked for. */
export interface FsMkdirQuery {
    /** Permissions as a decimal number: 493 is 0755 */
    mode?: number;
    /** Also the directories above it */
    mkdirs?: boolean;
}

/** What fsRemove can be asked for. */
export interface FsRemoveQuery {
    /** Also a directory that is not empty */
    recursive?: boolean;
}

/** What fsUpload can be asked for. */
export interface FsUploadQuery {
    /** Add to the end of the file instead of replacing it */
    append?: boolean;
    /** Create missing directories */
    mkdirs?: boolean;
    /** Size of the file, for the progress */
    total_bytes?: number;
}

/** What fsUploadPart can be asked for. */
export interface FsUploadPartQuery {
    /** sha-256=:<base64>: */
    "Content-Digest"?: string;
}

/** What fsWrite can be asked for. */
export interface FsWriteQuery {
    /** Add to the end of the file instead of replacing it */
    append?: boolean;
    /** Create missing directories */
    mkdirs?: boolean;
}

/** What getAccess can be asked for. */
export interface GetAccessQuery {
    /** Project ID; only the server without it */
    project?: string;
}

/** What getAuthEventsSummary can be asked for. */
export interface GetAuthEventsSummaryQuery {
    /** Days to count, today included (default 30, max 365) */
    days?: number;
}

/** What getConfigAudit can be asked for. */
export interface GetConfigAuditQuery {
    /** ID of an audit of this host */
    audit_id?: string;
}

/** What getHostDiskSpace can be asked for. */
export interface GetHostDiskSpaceQuery {
    /** Mount point of a file system */
    mountpoint?: string;
    /** Only this directory of the tree */
    path?: string;
}

/** What getHostEnvironmentSummary can be asked for. */
export interface GetHostEnvironmentSummaryQuery {
    /** Rows of each list (default: all) */
    limit?: number;
}

/** What getHostReport can be asked for. */
export interface GetHostReportQuery {
    /** html (default) | pdf | json */
    format?: string;
    /** Language of a PDF or HTML file: en-US (default) | zh-CN. JSON is always as stored */
    lang?: string;
    /** It is saved, not looked at: for the activity log */
    download?: boolean;
}

/** What getHostSshAudit can be asked for. */
export interface GetHostSshAuditQuery {
    /** Accounts per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What getSecurityScan can be asked for. */
export interface GetSecurityScanQuery {
    /** ID of a scan of this host */
    scan_id?: string;
}

/** What hostLogs can be asked for. */
export interface HostLogsQuery {
    /** Max lines (default 200) */
    limit?: number;
    /** Only lines from this plugin */
    plugin?: string;
    /** agent | plugin */
    source?: string;
}

/** What hostMetrics can be asked for. */
export interface HostMetricsQuery {
    /** Unix time the series begins at (default: an hour before until) */
    since?: number;
    /** Unix time the series ends at (default: now) */
    until?: number;
    /** Points at most (default 500, max 2000) */
    max?: number;
}

/** What hostPreparation can be asked for. */
export interface HostPreparationQuery {
    /** Only plugins that changed after this next */
    after?: number;
}

/** What listActivities can be asked for. */
export interface ListActivitiesQuery {
    /** RFC3339 lower bound (inclusive) */
    from?: string;
    /** RFC3339 upper bound (inclusive) */
    to?: string;
    /** Comma-separated categories */
    category?: string;
    /** Action (repeatable, comma-separated) */
    action?: string;
    /** Actor: username or ID, exact match */
    actor?: string;
    /** Comma-separated: user, api_token, agent, system, anonymous */
    actor_type?: string;
    /** Comma-separated: human, agent, system */
    source?: string;
    /** success | denied | error */
    outcome?: string;
    /** Session ID */
    session_id?: string;
    /** ID of the personal access token used */
    token?: string;
    /** Target type */
    target_type?: string;
    /** Target ID */
    target_id?: string;
    /** Full-text search, prefix match per term */
    q?: string;
    /** Default 50, max 200 */
    limit?: number;
    /** Opaque keyset cursor */
    cursor?: string;
    /** Include a total count (capped at 10,000) */
    include_total?: boolean;
    /** Merge global (project-less) rows: all of them for a global admin, the caller's own otherwise */
    include_global?: boolean;
}

/** What listAlertChannelDeliveries can be asked for. */
export interface ListAlertChannelDeliveriesQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listAlertChannels can be asked for. */
export interface ListAlertChannelsQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listAlertMutes can be asked for. */
export interface ListAlertMutesQuery {
    /** leave out those that are over */
    current?: boolean;
    /** only those for this host, also by a tag or for all hosts */
    host_id?: string;
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listAlertRules can be asked for. */
export interface ListAlertRulesQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listAlerts can be asked for. */
export interface ListAlertsQuery {
    /** only these states, separated by commas: open, acknowledged, resolved */
    state?: string;
    /** only these severities, separated by commas: critical, high, medium, low, info */
    severity?: string;
    /** only these kinds, separated by commas: ssh_key_added, login_after_failures, finding_new, login_failures, host_offline, host_indirect, usage_high, disk_filling, host_health, service_failed, backup_problem, vulnerability_new, oom_kill, item_new, file_changed, machine_changed, script_failed */
    kind?: string;
    /** only alerts about this host */
    host_id?: string;
    /** only alerts of this rule */
    rule_id?: string;
    /** last seen at this time or later, Unix milliseconds */
    seen_from_ms?: number;
    /** last seen before this time, Unix milliseconds */
    seen_before_ms?: number;
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listAllActivities can be asked for. */
export interface ListAllActivitiesQuery {
    /** RFC3339 lower bound (inclusive) */
    from?: string;
    /** RFC3339 upper bound (inclusive) */
    to?: string;
    /** Comma-separated categories */
    category?: string;
    /** Action (repeatable, comma-separated) */
    action?: string;
    /** Actor: username or ID, exact match */
    actor?: string;
    /** Comma-separated: user, api_token, agent, system, anonymous */
    actor_type?: string;
    /** Comma-separated: human, agent, system */
    source?: string;
    /** success | denied | error */
    outcome?: string;
    /** Session ID */
    session_id?: string;
    /** ID of the personal access token used */
    token?: string;
    /** Target type */
    target_type?: string;
    /** Target ID */
    target_id?: string;
    /** Full-text search, prefix match per term */
    q?: string;
    /** Default 50, max 200 */
    limit?: number;
    /** Opaque keyset cursor */
    cursor?: string;
    /** Include a total count (capped at 10,000) */
    include_total?: boolean;
    /** Only this entry */
    id?: number;
    /** global (project-less rows only) | project (with project_id) */
    scope?: string;
    /** Project ID, with scope=project */
    project_id?: string;
}

/** What listAllTransfers can be asked for. */
export interface ListAllTransfersQuery {
    /** Only this host */
    host_id?: string;
    /** Only with this status */
    status?: string;
    /** Only this direction */
    direction?: "upload" | "download" | (string & {});
    /** Text in the paths */
    q?: string;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listArchivedHosts can be asked for. */
export interface ListArchivedHostsQuery {
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listAuthEvents can be asked for. */
export interface ListAuthEventsQuery {
    /** Only this kind of event, e.g. login, login_failed or sudo */
    kind?: string;
    /** success | failure */
    result?: string;
    /** Exact user name */
    user?: string;
    /** Exact remote address or host name */
    remote?: string;
    /** wtmp | btmp | journal | auth_log; lists every record of that log */
    source?: string;
    /** Only events at or after this Unix time */
    since?: number;
    /** Only events at or before this Unix time */
    until?: number;
    /** Events per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listBackupCheckHosts can be asked for. */
export interface ListBackupCheckHostsQuery {
    /** good | problem | unchecked | absent | stale | none */
    state?: string;
    /** Per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listCommandHistory can be asked for. */
export interface ListCommandHistoryQuery {
    /** Only this user's history */
    user?: string;
    /** Only this shell */
    shell?: string;
    /** Match a command substring */
    q?: string;
    /** Rows to skip (default 0) */
    offset?: number;
    /** Max rows (default 200) */
    limit?: number;
}

/** What listConfigAudits can be asked for. */
export interface ListConfigAuditsQuery {
    /** At most this many (default 10, max 50) */
    limit?: number;
}

/** What listEnrollmentTokens can be asked for. */
export interface ListEnrollmentTokensQuery {
    /** Also revoked, used up and expired ones */
    include_inactive?: boolean;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listFileChanges can be asked for. */
export interface ListFileChangesQuery {
    /** Exact path of a file */
    path?: string;
    /** open | accepted | package | undone | superseded | unwatched | baseline; may be repeated */
    review?: string[];
    /** Changes per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listFileGroups can be asked for. */
export interface ListFileGroupsQuery {
    /** Substring of the path */
    q?: string;
}

/** What listHostAutostart can be asked for. */
export interface ListHostAutostartQuery {
    /** cron | at | systemd | init | shell | ssh | desktop | sudo; may be repeated */
    kind?: string[];
    /** system | user */
    scope?: string;
    /** Exact user it runs as; for sudo, who may use it */
    user?: string;
    /** Only entries with this flag, e.g. reverse_shell */
    flag?: string;
    /** Only entries with any flag */
    flagged?: boolean;
    /** Substring of the user, name, path or schedule, and of the commands if they are not masked */
    q?: string;
    /** Entries per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostBackups can be asked for. */
export interface ListHostBackupsQuery {
    /** Per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostChanges can be asked for. */
export interface ListHostChangesQuery {
    /** autostart | containers | ssh_audit; may be repeated */
    kind?: string[];
    /** added | removed | changed | many; may be repeated */
    change?: string[];
    /** critical | high | medium | low | info: the worst flag of the item; may be repeated */
    severity?: string[];
    /** Exact name of the user the item belongs to */
    user?: string;
    /** Substring of the title, path or user */
    q?: string;
    /** Seen at this time or later, Unix seconds */
    since?: number;
    /** Seen before this time, Unix seconds */
    until?: number;
    /** Changes per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostContainerImages can be asked for. */
export interface ListHostContainerImagesQuery {
    /** docker | podman | cri */
    runtime?: string;
    /** used | unused | dangling */
    use?: string;
    /** Substring of a tag or the ID */
    q?: string;
    /** Images per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostContainers can be asked for. */
export interface ListHostContainersQuery {
    /** docker | podman | cri */
    runtime?: string;
    /** Exact state, e.g. running or exited */
    state?: string;
    /** Only containers with this flag, e.g. privileged */
    flag?: string;
    /** Only containers with any flag */
    flagged?: boolean;
    /** Substring of the name, pod, image or ID, and of the command if it is not masked */
    q?: string;
    /** Containers per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostCredentialFiles can be asked for. */
export interface ListHostCredentialFilesQuery {
    /** cloud | cluster | registry | git | database | gpg | mail | tls_key | network | env_file; may be repeated */
    type?: string[];
    /** Exact name of the user whose home it is in */
    user?: string;
    /** Only files with this flag, e.g. readable_by_everyone */
    flag?: string;
    /** Only files with any flag */
    flagged?: boolean;
    /** Substring of the path or the user */
    q?: string;
    /** Files per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostDeveloperTools can be asked for. */
export interface ListHostDeveloperToolsQuery {
    /** Name of a tool: python | node | go | rust | java | dotnet | ruby | php | perl | git | docker | podman | kubectl | helm | terraform | gcc | clang | make | cmake | ninja; may be repeated */
    type?: string[];
    /** Exact name of the user whose home it is in */
    user?: string;
    /** Substring of the path, tool, version or user */
    q?: string;
    /** Versions per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostGitRepositories can be asked for. */
export interface ListHostGitRepositoriesQuery {
    /** normal | bare | worktree; may be repeated */
    type?: string[];
    /** Exact name of the user whose home it is in */
    user?: string;
    /** Only repositories with this flag, e.g. credential_in_config */
    flag?: string;
    /** Only repositories with any flag */
    flagged?: boolean;
    /** Substring of the path, branch, address of a remote, or user */
    q?: string;
    /** Repositories per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostHardware can be asked for. */
export interface ListHostHardwareQuery {
    /** boot | cpu | dimm | memory | node | system | pci | usb | array | disk | module; may be repeated */
    type?: string[];
    /** Only parts with this flag, e.g. raid_degraded */
    flag?: string;
    /** Only parts with any flag */
    flagged?: boolean;
    /** Substring of the name: a model, address, disk or module */
    q?: string;
    /** Parts per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostListeners can be asked for. */
export interface ListHostListenersQuery {
    /** Only this port */
    port?: number;
    /** loopback | any | address */
    exposure?: string;
}

/** What listHostNeighbours can be asked for. */
export interface ListHostNeighboursQuery {
    /** Part of the MAC or of an address */
    q?: string;
    /** Machines per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostNetworkSecurity can be asked for. */
export interface ListHostNetworkSecurityQuery {
    /** firewall | listener | resolver | resolver_file | setting | certificate; may be repeated */
    type?: string[];
    /** Only items with this flag, e.g. no_firewall */
    flag?: string;
    /** Only items with any flag */
    flagged?: boolean;
    /** Substring of an address and port, a program, a path or a name in a certificate */
    q?: string;
    /** Items per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostPackageAudit can be asked for. */
export interface ListHostPackageAuditQuery {
    /** updates | automatic_updates | restart | patch | update | repository | key | file; may be repeated */
    type?: string[];
    /** Only items with this flag, e.g. repository_not_signed */
    flag?: string;
    /** Only items with any flag */
    flagged?: boolean;
    /** Substring of a package, version, advisory, repository, address, path, or the name or fingerprint of a key */
    q?: string;
    /** Items per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostReports can be asked for. */
export interface ListHostReportsQuery {
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostServices can be asked for. */
export interface ListHostServicesQuery {
    /** service | timer; may be repeated */
    type?: string[];
    /** Only those with this flag: service_failed or service_looping */
    flag?: string;
    /** Only those with any flag */
    flagged?: boolean;
    /** Substring of the name */
    q?: string;
    /** Services per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostSessions can be asked for. */
export interface ListHostSessionsQuery {
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostSshKeys can be asked for. */
export interface ListHostSshKeysQuery {
    /** authorized | host */
    kind?: string;
    /** Only this user's authorized keys */
    user?: string;
    /** Keys per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostTimeline can be asked for. */
export interface ListHostTimelineQuery {
    /** changes | logins | failed_logins | commands | connections | alerts | platypus; may be repeated. Default: all that may be read but failed_logins */
    source?: string[];
    /** critical | high | medium | low | info; may be repeated. Leaves only changes and alerts */
    severity?: string[];
    /** autostart | containers | environment | ssh_audit; may be repeated. Leaves only changes */
    kind?: string[];
    /** added | removed | changed | many; may be repeated. Leaves only changes */
    change?: string[];
    /** Exact name: the account of a login or command, the owner of a changed item, or a Platypus user. Leaves out connections and alerts */
    user?: string;
    /** Substring. Looks at the 30 days before until unless since is given */
    q?: string;
    /** At this time or later, Unix seconds */
    since?: number;
    /** Before this time, Unix seconds (default: 5 minutes from now) */
    until?: number;
    /** Events per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostTransfers can be asked for. */
export interface ListHostTransfersQuery {
    /** Only with this status */
    status?: string;
    /** Only this direction */
    direction?: "upload" | "download" | (string & {});
    /** Text in the paths */
    q?: string;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listHostWork can be asked for. */
export interface ListHostWorkQuery {
    /** Only on this host */
    host_id?: string;
}

/** What listHosts can be asked for. */
export interface ListHostsQuery {
    /** Tag filter, key or key=value (repeatable; all must match) */
    tag?: string[];
    /** Case-insensitive substring of hostname, alias, id, agent id, primary IP, OS or platform; with inventory:secrets also of the hardware ID and serial number */
    q?: string;
    /** online, offline, pending or rejected (repeatable) */
    status?: string[];
    /** Platform, or the OS of a host without one, such as ubuntu (repeatable) */
    os?: string[];
    /** Machine type, such as vm (repeatable) */
    machine_type?: string[];
    /** outdated keeps the hosts agent_upgrades/summary lists; such a page has no ETag */
    agent?: "outdated" | (string & {});
    /** shared keeps the hosts whose machine has several hosts, at most one of them online */
    machine?: "shared" | (string & {});
    /** Keep the hosts at this place: an id of hosts/places, or no_address or unknown */
    place?: string;
    /** Order by this column (default hostname) */
    sort?: "hostname" | "os" | "first_seen" | "last_seen" | "cpu" | "memory" | (string & {});
    /** Reverse the order */
    desc?: boolean;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listInspectionResults can be asked for. */
export interface ListInspectionResultsQuery {
    /** only these results, separated by commas: failed, warning, unknown, passed, not_applicable */
    result?: string;
    /** only these checks, separated by commas */
    check?: string;
    /** only these changes, separated by commas: newly_failed, still_failing, fixed, no_longer_known, first */
    change?: string;
    /** only this host */
    host_id?: string;
    /** only hosts whose name contains this */
    q?: string;
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listInspectionRuns can be asked for. */
export interface ListInspectionRunsQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listInspections can be asked for. */
export interface ListInspectionsQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listInstallArtifacts can be asked for. */
export interface ListInstallArtifactsQuery {
    /** Also revoked ones */
    include_inactive?: boolean;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listInventoryChanges can be asked for. */
export interface ListInventoryChangesQuery {
    /** autostart | containers | ssh_audit; may be repeated */
    kind?: string[];
    /** added | removed | changed | many; may be repeated */
    change?: string[];
    /** critical | high | medium | low | info: the worst flag of the item; may be repeated */
    severity?: string[];
    /** Exact name of the user the item belongs to */
    user?: string;
    /** Substring of the title, path or user */
    q?: string;
    /** Seen at this time or later, Unix seconds */
    since?: number;
    /** Seen before this time, Unix seconds */
    until?: number;
    /** Changes per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listIssuedCerts can be asked for. */
export interface ListIssuedCertsQuery {
    /** false: also revoked and expired ones (default true) */
    active?: boolean;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listJoinKeys can be asked for. */
export interface ListJoinKeysQuery {
    /** Also revoked, used up and expired ones */
    include_inactive?: boolean;
    /** Host id: only keys that it joined with */
    host?: string;
    /** User id: only keys that they made */
    made_by?: string;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listNetworkMachines can be asked for. */
export interface ListNetworkMachinesQuery {
    /** agent | expected | on_server | router | host_address | no_agent; may be repeated */
    state?: string[];
    /** Part of the MAC, of an address or of the note */
    q?: string;
    /** last_seen (default) | first_seen */
    sort?: string;
    /** Largest first, with sort */
    desc?: boolean;
    /** Machines per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listPats can be asked for. */
export interface ListPatsQuery {
    /** Also the revoked ones */
    include_revoked?: boolean;
}

/** What listPendingHosts can be asked for. */
export interface ListPendingHostsQuery {
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listPluginPublishers can be asked for. */
export interface ListPluginPublishersQuery {
    /** Page size */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listPreparations can be asked for. */
export interface ListPreparationsQuery {
    /** Most hosts (default 50, max 200) */
    limit?: number;
}

/** What listProblems can be asked for. */
export interface ListProblemsQuery {
    /** Only those of this host */
    host_id?: string;
    /** hardware | services | backups; may be repeated */
    kind?: string[];
    /** critical | high | medium | low | info; may be repeated */
    severity?: string[];
    /** Only hosts with this tag: a key, or key=value */
    tag?: string;
    /** Part of the thing, the title, the detail or the host's name */
    q?: string;
    /** Only with q, at most 100: kind and problem, such as hardware.raid_degraded, that match as well as the text; may be repeated */
    problem?: string[];
    /** Also those that somebody marked as expected */
    expected?: boolean;
    /** severity (default) | since */
    sort?: string;
    /** Largest first, with sort */
    desc?: boolean;
    /** Problems per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listProcesses can be asked for. */
export interface ListProcessesQuery {
    /** Only this many (default and most 500) */
    top?: number;
    /** Order (default cpu) */
    sort?: "cpu" | "mem" | "rss" | "pid" | (string & {});
}

/** What listRecordings can be asked for. */
export interface ListRecordingsQuery {
    /** Only this host */
    host_id?: string;
    /** Only of this user */
    user_id?: string;
    /** Only this agent */
    agent_id?: string;
    /** Only with this status */
    status?: string;
    /** Only of terminals or of desktops */
    kind?: "terminal" | "desktop" | (string & {});
    /** Text in the title, shell, host or agent */
    q?: string;
    /** Order by this column (default: newest first) */
    sort?: "started_at" | "duration" | "size" | (string & {});
    /** Reverse the order */
    desc?: boolean;
    /** Page size (default 24, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listResumableJobs can be asked for. */
export interface ListResumableJobsQuery {
    /** Agent ID */
    agent_id?: string;
    /** Host ID */
    host_id?: string;
    /** Plugin ID */
    plugin_id?: string;
    /** Plugin method */
    method?: string;
    /** running | paused | done | failed | cancelled */
    state?: string;
    /** Max rows */
    limit?: number;
}

/** What listResumableSchedules can be asked for. */
export interface ListResumableSchedulesQuery {
    /** Agent ID */
    agent_id?: string;
}

/** What listRoles can be asked for. */
export interface ListRolesQuery {
    /** Only roles that can (true) or cannot (false) be given on the server */
    is_global?: boolean;
    /** Only roles that can (true) or cannot (false) be given in a project */
    is_project?: boolean;
}

/** What listSecurityFindings can be asked for. */
export interface ListSecurityFindingsQuery {
    /** Only these severities, separated by commas */
    severity?: string;
    /** Only these categories, separated by commas */
    category?: string;
    /** Only this host */
    host_id?: string;
    /** Text in the title or evidence */
    q?: string;
    /** Only with q: finding IDs that match as well as the text, separated by commas, at most 100. A part of an ID may be * */
    finding_id?: string;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listSecurityScans can be asked for. */
export interface ListSecurityScansQuery {
    /** At most this many (default 10, max 50) */
    limit?: number;
}

/** What listServerChannelDeliveries can be asked for. */
export interface ListServerChannelDeliveriesQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listServerChannels can be asked for. */
export interface ListServerChannelsQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listSessions can be asked for. */
export interface ListSessionsQuery {
    /** Only open (true) or closed (false) ones */
    live?: boolean;
    /** Only those opened at or after this time (RFC3339) */
    since?: string;
    /** Text in the id, user, address, alias or host name */
    q?: string;
    /** Only this host */
    host_id?: string;
    /** Only this user on the host */
    user?: string;
    /** Order by this column */
    sort?: "connected_at" | (string & {});
    /** Reverse the order */
    desc?: boolean;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listStoppedInventory can be asked for. */
export interface ListStoppedInventoryQuery {
    /** Only these inventory kinds */
    kind?: string[];
}

/** What listTransfers can be asked for. */
export interface ListTransfersQuery {
    /** Only this host */
    host_id?: string;
    /** Only with this status */
    status?: string;
    /** Only this direction */
    direction?: "upload" | "download" | (string & {});
    /** Text in the paths */
    q?: string;
    /** Page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listVulnerabilities can be asked for. */
export interface ListVulnerabilitiesQuery {
    /** Only those of this host */
    host_id?: string;
    /** Only in this package */
    package?: string;
    /** critical | high | medium | low; may be repeated */
    severity?: string[];
    /** Only those that a version repairs */
    repaired?: boolean;
    /** Without the Linux kernel */
    no_kernel?: boolean;
    /** Only hosts with this tag: a key, or key=value */
    tag?: string;
    /** Part of the CVE or the package */
    q?: string;
    /** Also those that are marked as expected on every host */
    expected?: boolean;
    /** severity (default) | hosts | since */
    sort?: string;
    /** Largest first, with sort */
    desc?: boolean;
    /** Per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listVulnerabilityHosts can be asked for. */
export interface ListVulnerabilityHostsQuery {
    /** Only hosts with this tag: a key, or key=value */
    tag?: string;
    /** Per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What listWatchedFiles can be asked for. */
export interface ListWatchedFilesQuery {
    /** Substring of the path */
    q?: string;
    /** Files per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What lookOnTerminal can be asked for. */
export interface LookOnTerminalQuery {
    /** Also if it is not shared; the owner sees your name */
    uninvited?: boolean;
}

/** What openDesktop can be asked for. */
export interface OpenDesktopQuery {
    /** What the user was told about the recording: another value than it is ends the desktop */
    recorded?: boolean;
    /** With true, a text message {type: alive} comes every 5 seconds as long as the agent answers; those of the desktop are binary */
    alive?: boolean;
    /** Also send one text message, {id}, with the ID by which the desktop can be shared: see share_terminal */
    tell_id?: boolean;
    /** For RDP: the SHA-256 in hex of the certificate that the user accepts. One that nobody accepted ends the desktop with desktop_certificate: new:<SHA-256>, or changed:<SHA-256> */
    certificate?: string;
}

/** What openSsh can be asked for. */
export interface OpenSshQuery {
    /** The user that was given to ssh. Another one than the role decides is refused */
    user?: string;
}

/** What pluginLogs can be asked for. */
export interface PluginLogsQuery {
    /** Only this many of the newest entries; 0 for all */
    tail?: number;
}

/** What pluginUpdates can be asked for. */
export interface PluginUpdatesQuery {
    /** Page size */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What refreshHostContainers can be asked for. */
export interface RefreshHostContainersQuery {
    /** A page that was opened asks: no row in the activity log */
    opened?: boolean;
}

/** What replaceRole can be asked for. */
export interface ReplaceRoleQuery {
    /** ETag of the role the change was made from */
    "If-Match"?: string;
}

/** What revokeEnrollmentToken can be asked for. */
export interface RevokeEnrollmentTokenQuery {
    /** Why, for the activity log */
    reason?: string;
}

/** What revokeInstallArtifact can be asked for. */
export interface RevokeInstallArtifactQuery {
    /** Why, for the activity log */
    reason?: string;
}

/** What revokeIssuedCert can be asked for. */
export interface RevokeIssuedCertQuery {
    /** Why, for the activity log */
    reason?: string;
}

/** What revokeProjectSecret can be asked for. */
export interface RevokeProjectSecretQuery {
    /** Why, for the activity log */
    reason?: string;
}

/** What scriptHosts can be asked for. */
export interface ScriptHostsQuery {
    /** only hosts with this tag */
    tag?: string;
    /** only hosts without this tag */
    not_tag?: string;
}

/** What scriptList can be asked for. */
export interface ScriptListQuery {
    /** page size (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What searchAuthEvents can be asked for. */
export interface SearchAuthEventsQuery {
    /** Limit to these host IDs (repeatable) */
    host?: string[];
    /** Only this kind of event, e.g. login, login_failed or sudo */
    kind?: string;
    /** success | failure */
    result?: string;
    /** Exact user name */
    user?: string;
    /** Exact remote address or host name */
    remote?: string;
    /** wtmp | btmp | journal | auth_log; lists every record of that log */
    source?: string;
    /** Exact SHA256 fingerprint of the SSH key used */
    fingerprint?: string;
    /** Only events at or after this Unix time */
    since?: number;
    /** Only events at or before this Unix time */
    until?: number;
    /** Events per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What searchCommandHistory can be asked for. */
export interface SearchCommandHistoryQuery {
    /** Limit to these host IDs (repeatable) */
    host?: string[];
    /** Only this user's history */
    user?: string;
    /** Only this shell */
    shell?: string;
    /** Match a command substring */
    q?: string;
    /** Only entries at or after this Unix time */
    since?: number;
    /** Only entries at or before this Unix time */
    until?: number;
    /** Rows to skip (default 0) */
    offset?: number;
    /** Max rows (default 200) */
    limit?: number;
}

/** What searchEnvironment can be asked for. */
export interface SearchEnvironmentQuery {
    /** Limit to these host IDs (repeatable) */
    host?: string[];
    /** Match variable name (substring unless exact) */
    name?: string;
    /** Match value (substring unless exact) */
    value?: string;
    /** Require exact matches */
    exact?: boolean;
    /** process | file */
    source?: string;
    /** Rows per page (default 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What searchMarketplace can be asked for. */
export interface SearchMarketplaceQuery {
    /** Text in the name, ID or description */
    q?: string;
}

/** What searchSshKeys can be asked for. */
export interface SearchSshKeysQuery {
    /** Exact SHA256 fingerprint */
    fingerprint?: string;
    /** Substring of the key's comment */
    comment?: string;
    /** authorized | host */
    kind?: string;
    /** Keys per page (default 50, max 200) */
    limit?: number;
    /** next_cursor of the previous page */
    cursor?: string;
}

/** What stopContainer can be asked for. */
export interface StopContainerQuery {
    /** Stop it even if that deletes it */
    delete?: boolean;
}

/** What topologyHistory can be asked for. */
export interface TopologyHistoryQuery {
    /** RFC3339; default: a day before to */
    from?: string;
    /** RFC3339; default: now. At most 400 days after from */
    to?: string;
}

/** What unexpectProblem can be asked for. */
export interface UnexpectProblemQuery {
    /** Host of the mark */
    host_id?: string;
}

/** What updatePat can be asked for. */
export interface UpdatePatQuery {
    /** ETag of the token the change was made from */
    "If-Match"?: string;
}
