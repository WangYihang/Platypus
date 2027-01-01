// Written by scripts/api_types from docs/swagger.json; DO NOT EDIT.
// Is a type wrong, correct it in Go and run `task gen -- swagger`.

export interface AcceptFileChangesRequest {
    ids: string[];
    note?: string;
}

export interface AcceptFileGroupRequest {
    note?: string;
    path: string;
    state_hash: string;
}

export interface AccessCheckJSON {
    /**
     * Added and Removed are the permissions that change, for a new role or
     * token all of them.
     */
    added: string[];
    /**
     * AddressesAdded and AddressesRemoved are where a token may be used
     * from, or "anywhere".
     */
    addresses_added: string[];
    addresses_removed: string[];
    /**
     * Document is what would be saved, with files:* and the like written
     * out; absent while there are problems.
     */
    document?: Record<string, unknown>;
    problems: DocProblem[];
    /** ProjectsAdded and ProjectsRemoved are slugs, or "all". */
    projects_added: string[];
    projects_removed: string[];
    removed: string[];
    /**
     * SeenAddress is where this request came from, as the server sees it:
     * behind a proxy that it does not trust, the address of the proxy.
     */
    seen_address: string;
    /**
     * SeenRange is what to allow for it: an IPv6 address changes within its
     * network.
     */
    seen_range: string;
    warnings: DocProblem[];
}

export interface AccessLevel {
    change: string[];
    kind: string;
    view: string[];
}

export interface AccessLevelsJSON {
    levels: AccessLevel[];
    /** OneByOne are permissions that no level gives. */
    one_by_one: string[];
    /**
     * Server are permissions for the whole server: only a global role
     * gives them, and no token for chosen projects has them.
     */
    server: string[];
    /** Unused permissions are in older roles and allow nothing. */
    unused: string[];
}

export interface AccessResponse {
    /**
     * HostTags: the caller sees only the hosts of the project with all of these
     * tags. Left out for every host.
     */
    host_tags?: string[];
    permissions: PermissionAccess[];
}

export interface Account {
    /** AuthorizedKeys counts the account's keys that were kept. */
    authorized_keys: number;
    authorized_keys_files?: SshauditFile[];
    client_configs?: ClientFile[];
    client_hosts?: ClientHost[];
    gid?: number;
    home: string;
    home_dir: DirState;
    /** Incomplete: some of the account's items were left out. */
    incomplete?: boolean;
    invalid_key_lines?: InvalidKeys[];
    known_hosts?: KnownHosts[];
    login_shell: boolean;
    private_keys?: PrivateKey[];
    shell: string;
    /**
     * Source is "passwd", or "home_dir" for a directory in /home of no
     * account in /etc/passwd.
     */
    source: string;
    ssh_dir: DirState;
    uid?: number;
    user: string;
    warnings?: SshauditWarning[];
}

export interface AccountPATDetail {
    /** Addresses is where it may be used from; absent for anywhere. */
    addresses?: string[];
    /**
     * AllProjects: the token works in every project of its owner; else
     * only in Projects, by their slugs.
     */
    all_projects: boolean;
    created_at: string;
    description?: string;
    document: Record<string, unknown>;
    expires_at: string;
    last_used_at?: string;
    last_used_ip?: string;
    /**
     * MCPClient is the AI client that last connected with the token over
     * MCP: absent for an ordinary token, "" for one made for an AI agent
     * that has not connected yet.
     */
    mcp_client?: string;
    name: string;
    /** OldSecret is there while the secret before the current one works, too. */
    old_secret?: OldSecretJSON;
    /**
     * PermissionUse is how the token used its permissions; only in the
     * answer of GET.
     */
    permission_use?: PermissionUseJSON;
    projects?: string[];
    revoked: boolean;
    revoked_at?: string;
    scopes: string[];
    token_id: string;
}

export interface AccountPATListItem {
    /** Addresses is where it may be used from; absent for anywhere. */
    addresses?: string[];
    /**
     * AllProjects: the token works in every project of its owner; else
     * only in Projects, by their slugs.
     */
    all_projects: boolean;
    created_at: string;
    description?: string;
    expires_at: string;
    last_used_at?: string;
    last_used_ip?: string;
    /**
     * MCPClient is the AI client that last connected with the token over
     * MCP: absent for an ordinary token, "" for one made for an AI agent
     * that has not connected yet.
     */
    mcp_client?: string;
    name: string;
    /** OldSecret is there while the secret before the current one works, too. */
    old_secret?: OldSecretJSON;
    projects?: string[];
    revoked: boolean;
    revoked_at?: string;
    scopes: string[];
    token_id: string;
}

export interface AcknowledgedAlerts {
    acknowledged: number;
}

export interface Acting {
    action: "start" | "stop" | "restart" | "enable" | "disable" | (string & {});
    kind: "container" | "service" | (string & {});
    since_unix: number;
    /** Target is the full ID of a container, or the name of a service. */
    target: string;
}

export interface ActiveJobJSON {
    active_job_id?: string;
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
}

export interface ActivityView {
    action: string;
    actor_ip?: string;
    /**
     * ActorName is what to call the actor: the username of a user or of
     * an API token's owner, the host's name of an agent. It is ActorUser
     * when that no longer exists, and ActorType when there is none.
     */
    actor_name: string;
    actor_token_id?: string;
    actor_type: string;
    actor_ua?: string;
    actor_user?: string;
    at: string;
    category: string;
    /**
     * Count, FirstAt and LastAt describe coalesced read rows (#427):
     * repeated allow-listed reads by the same actor on the same host
     * and target within a short window share one row. Count is 1 and
     * FirstAt == LastAt == At on an ordinary row.
     */
    count: number;
    duration_ms?: number;
    error?: string;
    first_at: string;
    /**
     * FullCommand is the complete command when Meta has it shortened, up to
     * 64 KiB. Without inventory:history FullCommandHidden is set instead.
     */
    full_command?: string;
    full_command_hidden?: boolean;
    id: number;
    last_at: string;
    meta?: unknown;
    outcome: "success" | "denied" | "error" | (string & {});
    project_id: string | null;
    request_id?: string;
    session_id?: string;
    target_id?: string;
    target_label?: string;
    target_type?: string;
}

export interface AddMemberRequest {
    /** AllHosts takes the limit to chosen hosts away. */
    all_hosts?: boolean;
    /**
     * EndsAt is when the access ends by itself. Without it, a member keeps the
     * end they have, and a new one has none.
     */
    ends_at?: string;
    /**
     * HostTags let the member see only hosts that have all of these tags, each
     * "key" or "key=value". Without them, a member keeps the ones they have, and a
     * new one sees every host.
     */
    host_tags?: string[];
    /** NoEnd takes the end away. */
    no_end?: boolean;
    role: string;
    user_id?: string;
    username?: string;
}

export interface AddPasskeyRequest {
    /** Credential is what the browser answered (PublicKeyCredential.toJSON). */
    credential: Record<string, unknown>;
    name: string;
}

export interface Address {
    address: string;
    last_seen_unix: number;
}

export interface AgentLeftover {
    message?: string;
    path: string;
    /**
     * Reason: not_ours, the agent did not make it; program, the agent's
     * program, which somebody else put there; restart, Windows deletes it at
     * its next restart; failed, with why in message.
     */
    reason: "not_ours" | "program" | "restart" | "failed" | (string & {});
}

export interface AgentSupervisor {
    kind: "container" | "systemd" | "systemd_user" | "launchd" | (string & {});
    /** Name is the unit or job, if it is known. */
    name?: string;
}

export interface AgentSupport {
    /**
     * Protocol features that are not host functions, e.g.
     * "plugin_continuation" (the #404 continuation field on typed RPCs).
     */
    features?: string[];
    /**
     * Names of the host functions the agent registers in the wasm
     * import namespace "platypus" (e.g. "host_fs_listdir_page"). Derived
     * from the agent's registration table, never hand-maintained.
     */
    host_functions?: string[];
}

export interface AgentSupportJSON {
    features: string[];
    host_functions: string[];
    /**
     * Legacy: the agent advertised nothing (built before #406); the
     * lists are the assumed legacy defaults.
     */
    legacy: boolean;
}

export interface AlertAcknowledgeRequest {
    /** IDs are 1 to 200 alert ids. */
    ids: string[];
}

export interface AlertChannelCreateRequest {
    enabled?: boolean;
    /**
     * Events are the other events the channel is told of, [] for none. To
     * add one also needs activity:read, and enrollment_token.created
     * hosts:enroll.
     */
    events?: ("host.pending" | "host.approved" | "bulk_task.ended" | "terminal.opened" | "plugin.installed" | "plugin.upgraded" | "enrollment_token.created" | "inspection.ended" | "server.disk_low" | "account.new_admin" | "account.protection_removed" | "account.wide_token" | "account.new_network" | "account.failed_sign_ins" | (string & {}))[];
    /**
     * HostEvents has the channel told of hosts that go online or offline, with
     * what is known of them. To turn it on also needs hosts:read and
     * inventory:read.
     */
    host_events?: boolean;
    /**
     * HostTemplate has the words of messages about one or two hosts that went
     * online or offline, in place of the built-in ones; {} for those. Title and
     * text are templates as in Go, with fields, if, and, or, not, eq and ne; the
     * preview has the fields. json has none.
     */
    host_template?: HostTemplate;
    kind: "json" | "slack" | "feishu" | "telegram" | "wecom" | "dingtalk" | "email" | "ntfy" | "gotify" | "bark" | "discord" | (string & {});
    /**
     * Language is that of the messages, en-US for a new channel that names
     * none. json has no other: it is for programs.
     */
    language?: "en-US" | "zh-CN" | (string & {});
    /**
     * LeastSeverity is only for channels of the server, which no rule names:
     * they get all alerts from this severity on, "" for none.
     */
    least_severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    name?: string;
    /**
     * Settings depend on the kind. All but telegram and email have url;
     * json, feishu and dingtalk may have signing_key: the key of the HMAC,
     * and the bot's signing secret. json may have host_details, "true" for
     * messages with the addresses, tags and system of their hosts, which also
     * needs hosts:read. All may have people, note and addresses: "true" for
     * messages about a host with the names of the people who worked on it, its
     * note and its IP addresses, and about a sign-in with the address it came
     * from; people needs activity:read, the others hosts:read. In json people
     * and note add to host_details. telegram has bot_token, chat_id and
     * optionally topic_id, ntfy topic and optionally token, gotify token,
     * bark device_key, and email recipients, separated by commas. email may
     * have weekly_report, "true" for a weekly summary with a PDF that names
     * all hosts concerned; it needs what weekly_summary needs. In a change ""
     * removes one, and those that are absent stay.
     */
    settings?: Record<string, string>;
    /**
     * TimeZone is that of the times in the messages and of the weekly summary,
     * a name of the IANA database such as Europe/Berlin. A new channel that
     * names none has that of the server.
     */
    time_zone?: string;
    /**
     * WeeklySummary has the channel told once a week of disks that are
     * nearly full, security updates, alerts and hosts that are gone; every is
     * week, {} for never. It has no time_zone: that of the channel counts. To turn it on also needs hosts:read and
     * inventory:read.
     */
    weekly_summary?: Schedule;
}

export interface AlertChannelDeliveriesPage {
    deliveries: AlertChannelDelivery[];
    next_cursor?: string;
}

export interface AlertChannelDelivery {
    attempts: number;
    created_at_ms: number;
    error?: string;
    events: number;
    finished_at_ms?: number;
    hosts_offline: number;
    hosts_online: number;
    id: string;
    /** NextAttemptAtMs is when a pending one is sent, at the earliest. */
    next_attempt_at_ms?: number;
    /**
     * Opened, Resolved, Taken and Released count alerts, without those deleted
     * since. Released ones were given back.
     */
    opened: number;
    released: number;
    resolved: number;
    state: "pending" | "sent" | "failed" | (string & {});
    taken: number;
    /** WeeklySummary: it is the weekly summary, which counts none of these. */
    weekly_summary: boolean;
}

export interface AlertChannelFields {
    enabled?: boolean;
    /**
     * Events are the other events the channel is told of, [] for none. To
     * add one also needs activity:read, and enrollment_token.created
     * hosts:enroll.
     */
    events?: ("host.pending" | "host.approved" | "bulk_task.ended" | "terminal.opened" | "plugin.installed" | "plugin.upgraded" | "enrollment_token.created" | "inspection.ended" | "server.disk_low" | "account.new_admin" | "account.protection_removed" | "account.wide_token" | "account.new_network" | "account.failed_sign_ins" | (string & {}))[];
    /**
     * HostEvents has the channel told of hosts that go online or offline, with
     * what is known of them. To turn it on also needs hosts:read and
     * inventory:read.
     */
    host_events?: boolean;
    /**
     * HostTemplate has the words of messages about one or two hosts that went
     * online or offline, in place of the built-in ones; {} for those. Title and
     * text are templates as in Go, with fields, if, and, or, not, eq and ne; the
     * preview has the fields. json has none.
     */
    host_template?: HostTemplate;
    /**
     * Language is that of the messages, en-US for a new channel that names
     * none. json has no other: it is for programs.
     */
    language?: "en-US" | "zh-CN" | (string & {});
    /**
     * LeastSeverity is only for channels of the server, which no rule names:
     * they get all alerts from this severity on, "" for none.
     */
    least_severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    name?: string;
    /**
     * Settings depend on the kind. All but telegram and email have url;
     * json, feishu and dingtalk may have signing_key: the key of the HMAC,
     * and the bot's signing secret. json may have host_details, "true" for
     * messages with the addresses, tags and system of their hosts, which also
     * needs hosts:read. All may have people, note and addresses: "true" for
     * messages about a host with the names of the people who worked on it, its
     * note and its IP addresses, and about a sign-in with the address it came
     * from; people needs activity:read, the others hosts:read. In json people
     * and note add to host_details. telegram has bot_token, chat_id and
     * optionally topic_id, ntfy topic and optionally token, gotify token,
     * bark device_key, and email recipients, separated by commas. email may
     * have weekly_report, "true" for a weekly summary with a PDF that names
     * all hosts concerned; it needs what weekly_summary needs. In a change ""
     * removes one, and those that are absent stay.
     */
    settings?: Record<string, string>;
    /**
     * TimeZone is that of the times in the messages and of the weekly summary,
     * a name of the IANA database such as Europe/Berlin. A new channel that
     * names none has that of the server.
     */
    time_zone?: string;
    /**
     * WeeklySummary has the channel told once a week of disks that are
     * nearly full, security updates, alerts and hosts that are gone; every is
     * week, {} for never. It has no time_zone: that of the channel counts. To turn it on also needs hosts:read and
     * inventory:read.
     */
    weekly_summary?: Schedule;
}

export interface AlertChannelTest {
    /** Error is why it did not arrive. */
    error?: string;
    ok: boolean;
}

export interface AlertChannelView {
    created_at_ms: number;
    enabled: boolean;
    /** Events are the other events it is told of. */
    events: ("host.pending" | "host.approved" | "bulk_task.ended" | "terminal.opened" | "plugin.installed" | "plugin.upgraded" | "enrollment_token.created" | "inspection.ended" | "server.disk_low" | "account.new_admin" | "account.protection_removed" | "account.wide_token" | "account.new_network" | "account.failed_sign_ins" | (string & {}))[];
    /** HostEvents: it is told of hosts that go online or offline. */
    host_events: boolean;
    /**
     * HostTemplate has its words for the message about one host, absent for the
     * built-in ones.
     */
    host_template?: HostTemplate;
    id: string;
    kind: "json" | "slack" | "feishu" | "telegram" | "wecom" | "dingtalk" | "email" | "ntfy" | "gotify" | "bark" | "discord" | (string & {});
    /** Language is that of its messages. Those of json are always in English. */
    language: "en-US" | "zh-CN" | (string & {});
    /**
     * LastError is why the last message did not arrive, absent once one
     * arrived again.
     */
    last_error?: string;
    last_error_at_ms?: number;
    last_ok_at_ms?: number;
    /**
     * LeastSeverity is from which severity on a channel of the server gets
     * alerts, absent for none.
     */
    least_severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    name: string;
    /** ProjectID is absent for a channel of the server. */
    project_id?: string;
    /**
     * SameAddress are channels that send to the same address, in the answer to
     * a change only: of the server for one of a project, else all others.
     */
    same_address?: SameAddress[];
    /**
     * Settings are the names of the settings that are stored. Their values
     * are never returned.
     */
    settings: string[];
    /**
     * Target says where it sends to: the host of a URL, a chat id,
     * or the recipients of mails.
     */
    target: string;
    /**
     * TimeZone is that of the times in its messages and of its weekly
     * summary, a name of the IANA database.
     */
    time_zone: string;
    updated_at_ms: number;
    updated_by?: string;
    updated_by_name?: string;
    /**
     * WeeklySummary is when it is told what the project needs, in the time zone of
     * the channel; absent for never.
     */
    weekly_summary?: Schedule;
}

export interface AlertChannelsPage {
    /**
     * AskAccountEvents, in the list of the server's: no channel is told of accounts
     * and rights, and nobody has answered yet whether one should be.
     */
    ask_account_events?: boolean;
    channels: AlertChannelView[];
    next_cursor?: string;
    /**
     * OldBotSettings, in the list of the server's: these settings of the Feishu
     * bot that v2.8.0 removed are still there. They do nothing.
     */
    old_bot_settings?: string[];
    /**
     * ServerChannels are those of the server that also tell of the project;
     * absent in the list of the server's.
     */
    server_channels?: ServerChannelView[];
    /**
     * TimeZone is that of a new channel that names none, absent when nobody
     * chose one for the server; then it is UTC.
     */
    time_zone?: string;
    /** Unavailable are the kinds this server cannot send to, with the reason. */
    unavailable: Record<string, string>;
}

export interface AlertCollecting {
    /** Kinds are inventory kinds, without those the policy turns off. */
    kinds: ("environment" | "command_history" | "ssh_audit" | "auth_events" | "autostart" | "containers" | "credential_files" | "network_security" | "package_audit" | "hardware" | "developer_tools" | "git_repositories" | "file_integrity" | "neighbours" | "services" | "backups" | "vulnerabilities" | (string & {}))[];
    until_ms: number;
}

export interface AlertCommentView {
    body: string;
    created_at_ms: number;
    id: string;
    user_id: string;
    /** UserName is absent when the user is deleted. */
    user_name?: string;
}

export interface AlertDeliveryView {
    attempts: number;
    channel_id: string;
    channel_name: string;
    error?: string;
    event: "opened" | "resolved" | "taken" | "released" | (string & {});
    finished_at_ms?: number;
    /** ID is absent while it waits to join a message. */
    id?: string;
    /** NextAttemptAtMs is when a pending one is sent, at the earliest. */
    next_attempt_at_ms?: number;
    /**
     * OfServer is whether the channel is one of the server. Its error is left
     * out, as it may say where it sends to.
     */
    of_server?: boolean;
    state: "pending" | "sent" | "failed" | (string & {});
}

export interface AlertHolder {
    id: string;
    taken_by: string;
    /** TakenByName is absent when the user is deleted. */
    taken_by_name?: string;
}

export interface AlertLastTime {
    comments: AlertCommentView[];
    /** FinishedAtMs is absent while it is not over. */
    finished_at_ms?: number;
    id: string;
    last_seen_at_ms: number;
    opened_at_ms: number;
    taken_by?: string;
    taken_by_name?: string;
}

export interface AlertMuteView {
    created_at_ms: number;
    created_by: string;
    created_by_name?: string;
    /** DefaultName: the rule has the name that its kind gives it. */
    default_name?: boolean;
    /** EndedBy is who ended it early. */
    ended_by?: string;
    ended_by_name?: string;
    ends_at_ms: number;
    /**
     * HostID or Tag, a key or key=value, says which hosts it is for; without
     * both it is for all.
     */
    host_id?: string;
    /** Hostname is absent when the host is deleted. */
    hostname?: string;
    id: string;
    reason?: string;
    /** RuleID is absent for all rules. */
    rule_id?: string;
    rule_kind?: string;
    /** RuleName and RuleKind are absent when the rule is deleted. */
    rule_name?: string;
    starts_at_ms: number;
    tag?: string;
}

export interface AlertMutesPage {
    mutes: AlertMuteView[];
    next_cursor?: string;
}

export interface AlertRuleChannel {
    id: string;
    name: string;
}

export interface AlertRuleCreateRequest {
    /**
     * ChannelIDs are where the rule sends its alerts, replaced as a
     * whole.
     */
    channel_ids?: string[];
    /**
     * Enabled turns the rule on, for what happens from now on, or off,
     * which resolves its active alerts.
     */
    enabled?: boolean;
    kind: "ssh_key_added" | "login_after_failures" | "finding_new" | "login_failures" | "host_offline" | "host_indirect" | "usage_high" | "disk_filling" | "host_health" | "service_failed" | "backup_problem" | "vulnerability_new" | "oom_kill" | "item_new" | "file_changed" | "machine_changed" | "script_failed" | (string & {});
    name?: string;
    /** Params and Scope are replaced as a whole. */
    params?: Params;
    scope?: AlertScope;
    /**
     * Severity of the rule's alerts. A rule on findings has none: its
     * alerts have the severity of their finding.
     */
    severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface AlertRuleFields {
    /**
     * ChannelIDs are where the rule sends its alerts, replaced as a
     * whole.
     */
    channel_ids?: string[];
    /**
     * Enabled turns the rule on, for what happens from now on, or off,
     * which resolves its active alerts.
     */
    enabled?: boolean;
    name?: string;
    /** Params and Scope are replaced as a whole. */
    params?: Params;
    scope?: AlertScope;
    /**
     * Severity of the rule's alerts. A rule on findings has none: its
     * alerts have the severity of their finding.
     */
    severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface AlertRulePreviewRequest {
    kind: "ssh_key_added" | "login_after_failures" | "finding_new" | "login_failures" | "host_offline" | "host_indirect" | "usage_high" | "disk_filling" | "host_health" | "service_failed" | "backup_problem" | "vulnerability_new" | "oom_kill" | "item_new" | "file_changed" | "machine_changed" | "script_failed" | (string & {});
    params?: Params;
    scope?: AlertScope;
}

export interface AlertRuleView {
    /** ActiveFromMs: what happened before does not open an alert. */
    active_from_ms: number;
    /** Builtin rules cannot be deleted. */
    builtin: boolean;
    /** Channels are where it sends its alerts. */
    channels: AlertRuleChannel[];
    /**
     * CooldownSec: what comes back this soon after its alert finished
     * opens the same alert again.
     */
    cooldown_sec: number;
    /** DefaultName: Name is the one that the kind gives a rule. */
    default_name?: boolean;
    enabled: boolean;
    id: string;
    kind: "ssh_key_added" | "login_after_failures" | "finding_new" | "login_failures" | "host_offline" | "host_indirect" | "usage_high" | "disk_filling" | "host_health" | "service_failed" | "backup_problem" | "vulnerability_new" | "oom_kill" | "item_new" | "file_changed" | "machine_changed" | "script_failed" | (string & {});
    /**
     * LastAlertAtMs is when its latest alert was last seen; absent
     * without one.
     */
    last_alert_at_ms?: number;
    name: string;
    params: Params;
    project_id: string;
    scope: AlertScope;
    /**
     * Severity of the rule's alerts; those of finding_new and host_health have the
     * severity of their finding.
     */
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    updated_at_ms: number;
    updated_by?: string;
    updated_by_name?: string;
}

export interface AlertRulesPage {
    /**
     * CollectionIntervalSec is how often logins and the SSH audit are
     * collected on a schedule; 0 when they are not.
     */
    collection_interval_sec: number;
    next_cursor?: string;
    rules: AlertRuleView[];
}

export interface AlertScope {
    not_tag?: string;
    tag?: string;
}

export interface AlertTexts {
    detail?: Sentence[];
    resolved_reason?: Sentence[];
    title?: Sentence[];
}

export interface AlertView {
    acknowledged_at_ms?: number;
    acknowledged_by?: string;
    acknowledged_by_name?: string;
    /** Collecting is set while the alert has its host collected every hour. */
    collecting?: AlertCollecting;
    /**
     * Comments are what people wrote about it, the oldest first. A list of
     * alerts has only their number.
     */
    comments?: AlertCommentView[];
    comments_total?: number;
    /** Count is how often it happened. */
    count: number;
    /** DefaultName: the rule had the name that its kind gives it. */
    default_name?: boolean;
    /**
     * Deliveries are what channels were told about it, or will be: the last
     * 50, the latest first. DeliveriesTotal counts all. A list of alerts
     * leaves them out.
     */
    deliveries?: AlertDeliveryView[];
    /** Of these, deliveries has the last 50. */
    deliveries_total?: number;
    detail?: string;
    /** HostID is empty for an alert about no host (script_failed). */
    host_id: string;
    /** The host's name when the alert opened. */
    hostname: string;
    id: string;
    kind: "ssh_key_added" | "login_after_failures" | "finding_new" | "login_failures" | "host_offline" | "host_indirect" | "usage_high" | "disk_filling" | "host_health" | "service_failed" | "backup_problem" | "vulnerability_new" | "oom_kill" | "item_new" | "file_changed" | "machine_changed" | "script_failed" | (string & {});
    last_seen_at_ms: number;
    /**
     * LastTime is the newest earlier alert of the same rule about the same thing
     * that has comments. A list of alerts leaves it out.
     */
    last_time?: AlertLastTime;
    /** MutedUntilMs is set while messages about the alert are held back. */
    muted_until_ms?: number;
    opened_at_ms: number;
    project_id: string;
    resolved_at_ms?: number;
    resolved_reason?: string;
    rule_id: string;
    /** RuleName and Hostname are the names when the alert opened. */
    rule_name: string;
    /** ScriptID is the script that an alert script_failed is about. */
    script_id?: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    /**
     * State is open until someone acknowledges the alert or what it is
     * about ends (resolved).
     */
    state: "open" | "acknowledged" | "resolved" | (string & {});
    taken_at_ms?: number;
    /**
     * TakenBy works on it since TakenAtMs, absent for nobody. Both stay when
     * the alert ends.
     */
    taken_by?: string;
    taken_by_name?: string;
    /**
     * Texts are title, detail and resolved_reason by code, for the web UI in
     * other languages; absent for an alert that an older server stored.
     */
    texts?: AlertTexts;
    title: string;
}

export interface AlertsPage {
    alerts: AlertView[];
    next_cursor?: string;
}

export interface AlertsSummary {
    /** BySeverity has only the severities that occur. */
    by_severity: Record<string, number>;
    /**
     * FailingChannels counts the channels that are on and whose last
     * message did not arrive.
     */
    failing_channels: number;
    open: number;
}

export interface AnswerAccountEventsRequest {
    on: boolean;
}

export interface AnsweredAccountEvents {
    changed: number;
}

export interface ApprovalDecisionRequest {
    reason?: string;
}

export interface ArchiveRequestBody {
    compression_level?: number;
    follow_symlinks?: boolean;
    format?: string;
    paths: string[];
}

export interface Array {
    action?: string;
    devices?: number;
    kind: string;
    level?: string;
    members?: ArrayMember[];
    mismatches?: number;
    missing?: number;
    name: string;
    progress_percent?: number;
    state?: string;
    uuid?: string;
}

export interface ArrayMember {
    errors?: number;
    name: string;
    state?: string;
}

export interface Attempt {
    /** Arrived: the receiver confirmed it. */
    arrived: boolean;
    at: string;
    message: Message;
}

export interface Attribute {
    id?: number;
    name: string;
    value: string;
}

export interface AuditFlag {
    flag: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface AuditItemsCredentialfilesFile {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: CredentialfilesFile[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsGitreposRepository {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: GitreposRepository[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsNeighbour {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: Neighbour[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsNetworksecurityItem {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: NetworksecurityItem[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsPackageauditItem {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: PackageauditItem[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsPart {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: Part[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsService {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: Service[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditItemsTool {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: Tool[];
    masked_values?: number;
    next_cursor?: string;
    /**
     * As in ValueRedaction, for a kind whose items have private values. An
     * embedded one would be required in the schema of the MCP tools.
     */
    redaction?: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface AuditRefreshed {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    findings: SeverityCounts;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items: number;
    /**
     * Warnings: what the collection could not read or left out, as in
     * the collection status.
     */
    warnings?: string[];
}

export interface AuditResponse {
    /**
     * Auditors travels as the raw JSON the storage layer keeps; the
     * shape (id/category/status/error/elapsed_ms/leak_count/coverage,
     * see configAuditorRow) matches the agent's AuditorResult proto.
     */
    auditors: (Record<string, unknown>)[];
    elapsed_ms: number;
    error?: string;
    host_id: string;
    id: string;
    leaks: LeakResponse[];
    project_id: string;
    risk_counts: RiskCounts;
    started_at_unix: number;
}

export interface AuditSummaryResponse {
    elapsed_ms: number;
    error?: string;
    id: string;
    risk_counts: RiskCounts;
    started_at_unix: number;
}

export interface AuthCoverageView {
    /**
     * CompleteFromUnix: every event from then to CompleteToUnix that a
     * readable log had is stored. Absent when not known.
     */
    complete_from_unix?: number;
    complete_to_unix?: number;
    gaps?: AuthGapView[];
    sources: AuthSourceView[];
}

export interface AuthDay {
    counts: Record<string, number>;
    day: string;
}

export interface AuthEventSearchResult {
    events: AuthEventView[];
    /** MaskedValues counts masked parts of commands, and hidden names. */
    masked_values?: number;
    /** NamesHidden: names that may be passwords read [redacted]. */
    names_hidden: boolean;
    names_hidden_by_mcp?: boolean;
    next_cursor?: string;
    /** Redaction of commands: none, or policy. */
    redaction: Redaction;
}

export interface AuthEventView {
    command?: string;
    /** Count is how many times it happened, when that is more than once. */
    count?: number;
    cwd?: string;
    /**
     * DuplicateOf is the id of the event that this record is part of;
     * only with a source filter, which lists records as they are.
     */
    duplicate_of?: string;
    flags?: string[];
    host_id: string;
    hostname: string;
    id: string;
    key_fingerprint?: string;
    key_type?: string;
    kind: "login" | "login_failed" | "logout" | "invalid_user" | "login_denied" | "max_attempts" | "disconnect" | "session_opened" | "session_closed" | "pam_auth_failed" | "sudo" | "su" | "boot" | "shutdown" | (string & {});
    log_host?: string;
    method?: string;
    pid?: number;
    reason?: string;
    remote_host?: string;
    remote_ip?: string;
    remote_port?: number;
    service?: string;
    session?: AuthSessionView;
    /** Sources are the logs that have the event. */
    sources: string[];
    success?: boolean;
    /**
     * SumFromUs is set on a sum: count failed logins with this user from this
     * address in one hour, the first at sum_from_us and the last at ts_us.
     * Those older than a month are kept so.
     */
    sum_from_us?: number;
    target_group?: string;
    target_user?: string;
    /** Truncated: names or texts were cut for a bounded (MCP) caller. */
    truncated?: boolean;
    /** TsInferred: the log has no year or zone and they were worked out. */
    ts_inferred?: boolean;
    ts_us: number;
    tty?: string;
    user?: string;
    /**
     * UserHidden: User reads [redacted], because it is no account and
     * may be a password.
     */
    user_hidden?: boolean;
    user_known?: boolean;
}

export interface AuthEventsRefreshed {
    coverage: AuthCoverageView;
    host_id: string;
    new_events: number;
    /**
     * Warnings: what the collection could not read or left out, as in
     * the collection status.
     */
    warnings?: string[];
}

export interface AuthEventsSummary {
    /**
     * Counts are the events by kind, Days the same per day in UTC. A day
     * without events is left out; an event counts as often as its log
     * says it happened, and once if two logs have it.
     */
    counts: Record<string, number>;
    coverage: AuthCoverageView;
    days: AuthDay[];
    /** HiddenNameFailures are failed logins with a hidden name. */
    hidden_name_failures?: number;
    host_id: string;
    /** LastLogins has each user's newest login in the whole timeline. */
    last_logins: AuthLogin[];
    last_logins_truncated?: boolean;
    names_hidden: boolean;
    names_hidden_by_mcp?: boolean;
    /**
     * Sessions are who was logged in at SessionsAtUnix; null when that
     * could not be read.
     */
    sessions: AuthLogin[] | null;
    sessions_at_unix?: number;
    sessions_truncated?: boolean;
    since_unix: number;
    /** The addresses and names with the most failed logins. */
    top_failed_remotes: AuthTally[];
    top_failed_users: AuthTally[];
    /** Truncated: names were cut for a bounded (MCP) caller. */
    truncated?: boolean;
}

export interface AuthGapView {
    from_unix: number;
    log: string;
    /** Open: the next collection goes on there. False: it stays. */
    open: boolean;
    reason: string;
    to_unix: number;
}

export interface AuthInfo {
    admin_bootstrapped: boolean;
    /**
     * CanRestore is true while the server takes a backup instead of a first
     * administrator.
     */
    can_restore: boolean;
    /** MinPasswordLength is the fewest characters of a new password. */
    min_password_length: number;
    /**
     * Passkeys is true if somebody can sign in with one at the address that the
     * request names.
     */
    passkeys: boolean;
    product: string;
}

export interface AuthLogin {
    remote_host?: string;
    remote_ip?: string;
    ts_us: number;
    tty?: string;
    user: string;
}

export interface AuthSessionItem {
    created_at: string;
    current: boolean;
    expires_at: string;
    for_terminals: boolean;
    idle_expires_at: string;
    last_used_at?: string;
    last_used_ip?: string;
    /**
     * Name is that of a command line which is signed in for terminals only
     * (exchange_terminal_code). A browser has none.
     */
    name?: string;
    token_id: string;
    user_agent?: string;
}

export interface AuthSessionView {
    /**
     * End is logout, session_closed, or boot or shutdown when the
     * machine went down.
     */
    end: string;
    ended_us: number;
    seconds: number;
}

export interface AuthSourceView {
    available: boolean;
    /**
     * CompleteFromUnix is as in AuthCoverageView, for this log. The
     * journal and the text logs count as one.
     */
    complete_from_unix?: number;
    /** CoversFromUnix is how far back the log went when it was read last. */
    covers_from_unix?: number;
    path: string;
    read_at_unix?: number;
    reason?: string;
    source: string;
}

export interface AuthTally {
    failures: number;
    last_us: number;
    value: string;
}

export interface Automatic {
    settings: PackageauditSetting[];
    state: "on" | "lists_only" | "off" | "not_known" | (string & {});
}

export interface AutostartCommand {
    command: string;
    directive: string;
}

export interface AutostartEntry {
    /** When an at job runs. */
    at_unix?: number;
    /** None for startup files and scripts: their text stays on the host. */
    commands: AutostartCommand[];
    enabled: boolean;
    flags?: AutostartFlag[];
    gid?: number;
    kind: "cron" | "at" | "systemd" | "init" | "preload" | "shell" | "ssh" | "desktop" | "sudo" | (string & {});
    line?: number;
    mode: number;
    mtime_unix: number;
    name: string;
    /** Drop-ins, and the service of a timer. */
    other_files?: string[];
    path: string;
    schedule?: string;
    /** user: from the user's own files. */
    scope: "system" | "user" | (string & {});
    /** Seq orders a host's entries as collected. */
    seq: number;
    size: number;
    trigger: string;
    /** Truncated: the collector cut the commands or left some out. */
    truncated?: boolean;
    /** UID and GID are missing when the agent does not report owners. */
    uid?: number;
    /**
     * User it runs as, empty for each user; for a sudoers rule, who may
     * use sudo.
     */
    user: string;
}

export interface AutostartFlag {
    count?: number;
    flag: string;
    /** Lines of the file it was seen in, the first ones; Count is of all. */
    lines?: number[];
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface AutostartRefreshed {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    entries: number;
    findings: SeverityCounts;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    /**
     * Warnings: what the collection could not read or left out, as in
     * the collection status.
     */
    warnings?: string[];
}

export interface AvailableAuditorResponse {
    applicable: boolean;
    category: string;
    description?: string;
    id: string;
    references?: string[];
    title?: string;
}

export interface AvailableCheckResponse {
    applicable: boolean;
    category: string;
    description?: string;
    id: string;
    references?: string[];
    title?: string;
}

export interface Backup {
    description?: string;
    detail?: string;
    /** Files are the newest ones, the newest first. */
    files?: NewestFile[];
    /** Found: the directory or unit was here once. */
    found?: boolean;
    is_dir?: boolean;
    links?: number;
    matched?: number;
    message?: string;
    /** NewestUnix is the time of the newest file or of the last good run. */
    newest_unix?: number;
    problem?: "backup_missing" | "backup_old" | "backup_empty" | "backup_small" | (string & {});
    remediation?: string;
    since_unix: number;
    state: "good" | "problem" | "unchecked" | "absent" | (string & {});
    /** Target is the path or unit that was looked at. */
    target: string;
    /** Title, Description and Remediation are those of Problem's rule. They are not stored. */
    title?: string;
    /** UsualSize is the median of the files before. */
    usual_size?: number;
    why?: "over_limit" | "unreadable" | "invalid" | "future" | "plugin" | "look_only" | "no_services" | "no_results" | "no_run" | (string & {});
}

export interface BackupCheck {
    /** AgeOnly: the size says nothing, as with a file that only marks a run. */
    age_only?: boolean;
    id: string;
    max_age_sec: number;
    min_size?: number;
    name: string;
    /** Path or Unit is set, the other is empty. */
    path?: string;
    /** Tag has the hosts it applies to: a key, or key=value. Empty: all hosts. */
    tag?: string;
    unit?: string;
    updated_at_unix: number;
    updated_by?: string;
}

export interface BackupCheckHost {
    /** CheckedAtUnix is when the host was last looked at. */
    checked_at_unix?: number;
    host_id: string;
    hostname: string;
    result?: Backup;
    state?: "good" | "problem" | "unchecked" | "absent" | "stale" | (string & {});
}

export interface BackupCheckHosts {
    cut?: InventoryCut;
    hosts: BackupCheckHost[];
    next_cursor?: string;
}

export interface BackupCheckPreview {
    hosts: BackupCheckHost[];
    hosts_total: number;
}

export interface BackupCheckView {
    /** AgeOnly: the size says nothing, as with a file that only marks a run. */
    age_only?: boolean;
    hosts: number;
    id: string;
    max_age_sec: number;
    min_size?: number;
    name: string;
    /** Path or Unit is set, the other is empty. */
    path?: string;
    /** States counts them. */
    states: Record<string, number>;
    /** Tag has the hosts it applies to: a key, or key=value. Empty: all hosts. */
    tag?: string;
    unit?: string;
    updated_at_unix: number;
    updated_by?: string;
}

export interface BackupChecks {
    /** CanEdit says whether the caller may change them. */
    can_edit: boolean;
    checks: BackupCheckView[];
    max_checks: number;
}

export interface BackupFile {
    made_at_unix: number;
    path: string;
    size: number;
}

export interface BackupFileJSON {
    job: BackupJobJSON | null;
    /** KeepHours is how long the server keeps the file. */
    keep_hours: number;
    /** MinPassword is how many characters the password of a backup needs. */
    min_password: number;
    /** Supported is false with PostgreSQL, which pg_dump backs up. */
    supported: boolean;
}

export interface BackupFiles {
    check: BackupCheck;
    cut?: InventoryCut;
    files: BackupFile[];
    next_cursor?: string;
}

export interface BackupJobJSON {
    /** Bytes is the size of the file, once it is done. */
    bytes: number;
    /**
     * EndedAt and ExpiresAt are null while it runs. The server forgets it at
     * ExpiresAt.
     */
    ended_at: string | null;
    /** Error says why it failed; NoSpace that the disk was full. */
    error?: string;
    expires_at: string | null;
    no_space: boolean;
    /** Packed of Total bytes are in the file; 0 while the database is copied. */
    packed: number;
    recordings: boolean;
    started_at: string;
    state: "running" | "done" | "failed" | "interrupted" | (string & {});
    total: number;
    /** Username is who started it. */
    username: string;
}

export interface BackupLinkJSON {
    /**
     * Path downloads the file, without a token, as long as the session that
     * asked for it lasts and it is used every five minutes.
     */
    path: string;
}

export interface Body {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
}

export interface Boot {
    boot_id?: string;
    booted_at_unix?: number;
    command_line?: string;
    crash_dumps?: CrashDump[];
    installed_kernels?: string[];
    kernel?: string;
    oom_kills?: number;
    reboot_required_unix?: number;
    taint?: number;
}

export interface BootstrapRequest {
    password: string;
    secret: string;
    username: string;
}

export interface BulkConnectRequest {
    /** Address is one DNS name or one IP address, without a range. */
    address: string;
    agent_ids: string[];
    max_concurrency?: number;
    port: number;
    /** Selector is how the caller chose agent_ids, for the activity log. */
    selector?: string;
    /** TLS also does a TLS handshake and reads the certificate. */
    tls?: boolean;
}

export interface BulkExecRequest {
    agent_ids: string[];
    args?: string[];
    /**
     * Async answers 202 with the stored bulk task at once instead of
     * waiting for the hosts.
     */
    async?: boolean;
    command: string;
    cwd?: string;
    env?: Record<string, string>;
    max_concurrency?: number;
    /**
     * Selector is how the caller chose agent_ids, e.g.
     * "tag:env=prod,tag:role=db". Recorded in the activity log only:
     * the command goes to agent_ids.
     */
    selector?: string;
    /**
     * Shell takes command as a line for the shell of each host:
     * `sh -c`, on Windows `cmd /c`. args must be empty then.
     */
    shell?: boolean;
    /**
     * TimeoutMS bounds the command on each host: 0 means 30 s, and
     * more than 5 min is lowered to 5 min.
     */
    timeout_ms?: number;
}

export interface BulkExecResponse {
    results: BulkExecResult[];
}

export interface BulkExecResult {
    agent_id: string;
    error?: string;
    exit_code?: number;
    ok: boolean;
    stderr?: string;
    stderr_bytes?: number;
    stderr_truncated?: boolean;
    /** Base64, as Go encodes []byte, each cut to 16 KiB. */
    stdout?: string;
    /** Size of the full output. */
    stdout_bytes?: number;
    stdout_truncated?: boolean;
}

export interface BulkInstallReply {
    agent_id: string;
    /**
     * Code is the agent's error code of a failed install,
     * needs_agent_upgrade / unsupported_plugin for an incompatible one,
     * scope_change_needs_approval, publisher_not_trusted /
     * publisher_key_conflict when the key lost its trust while the task
     * ran, or plugin_not_installed for an upgrade of an agent without
     * the plugin.
     */
    code?: string;
    /** Error explains a failed, incompatible or offline outcome. */
    error?: string;
    /** FromVersion is the version the agent had, if any. */
    from_version?: string;
    /** Missing lists what an incompatible agent lacks. */
    missing?: string[];
    progress?: InstallProgress[];
    /**
     * ScopeChange is the change over the installed plugin, if any;
     * approve a needs_approval agent by sending its digest back.
     */
    scope_change?: ScopeChange;
    /**
     * Status is installed, failed, in_progress (the progress stream
     * ended early: outcome unknown), incompatible, offline,
     * needs_approval (the agent has the plugin and the build widens
     * its scope; nothing was sent), for an upgrade up_to_date, or in a
     * dry run ready.
     */
    status: "installed" | "failed" | "in_progress" | "incompatible" | "offline" | "needs_approval" | "up_to_date" | "ready" | (string & {});
    /**
     * WithdrawnReason says, in a dry run, why the plugin index withdrew
     * FromVersion, if it did.
     */
    withdrawn_reason?: string;
}

export interface BulkInstallRequest {
    agent_ids: string[];
    /**
     * Async answers 202 with the stored bulk task at once instead of
     * waiting for the agents.
     */
    async?: boolean;
    /**
     * BuildSHA256 is the build_sha256 of the version as it was shown. If the
     * marketplace now gives other files, the answer is 409 build_changed.
     */
    build_sha256?: string;
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    /**
     * DryRun answers 200 with what would become of each agent and sends
     * nothing. An agent that would get the build is ready.
     */
    dry_run?: boolean;
    granted_capabilities?: CapabilityID[];
    manifest_b64?: string;
    plugin_id: string;
    /** Inline source only. */
    publisher_pubkey?: string;
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    /**
     * Selector is how the caller chose agent_ids, e.g. "tag:env=prod".
     * Recorded in the activity log only: the install goes to agent_ids.
     */
    selector?: string;
    signature_b64?: string;
    /**
     * Source is inline, marketplace, or system for a plugin that comes with the
     * server.
     */
    source: "inline" | "marketplace" | "system" | (string & {});
    version: string;
    wasm_b64?: string;
}

export interface BulkInstallResponse {
    plugin_id: string;
    results: BulkInstallReply[];
    version: string;
}

export interface BulkPluginCallRequest {
    agent_ids: string[];
    max_concurrency?: number;
    method: string;
    payload?: string;
    plugin_id: string;
    timeout_ms?: number;
}

export interface BulkPluginCallResponse {
    results: BulkPluginCallResult[];
}

export interface BulkPluginCallResult {
    agent_id: string;
    error?: string;
    ok: boolean;
    /** Base64. */
    payload?: string;
}

export interface BulkPluginUpgradeRequest {
    agent_ids: string[];
    /**
     * Async answers 202 with the stored bulk task at once instead of
     * waiting for the agents.
     */
    async?: boolean;
    /**
     * BuildSHA256 is the build_sha256 of the version as it was shown. If the
     * marketplace now gives other files, the answer is 409 build_changed.
     */
    build_sha256?: string;
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    granted_capabilities?: string[];
    plugin_id: string;
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    /** Selector is how the caller chose agent_ids; recorded only. */
    selector?: string;
    version: string;
}

export interface BulkSysInfoRequest {
    agent_ids: string[];
    max_concurrency?: number;
    timeout_ms?: number;
}

export interface BulkSysInfoResponse {
    results: BulkSysInfoResult[];
}

export interface BulkSysInfoResult {
    agent_id: string;
    arch?: string;
    error?: string;
    hostname?: string;
    kernel_version?: string;
    load1?: number;
    mem_total?: number;
    mem_used?: number;
    num_cpu?: number;
    ok: boolean;
    os?: string;
    process_count?: number;
    uptime_seconds?: number;
}

export interface BulkTagHostsBody {
    host_ids: string[];
    key: string;
    remove?: boolean;
    value?: string;
}

export interface BulkTagHostsResult {
    changed: number;
    hosts: number;
}

export interface BulkTaskHostResponse {
    agent_id: string;
    /**
     * Code refines state for programs, such as exit_nonzero, not_sent,
     * no_reply, server_stopped, forbidden, host_archived, host_look_only (the
     * host is set to look only: it was left out, or its agent refused it), those of a
     * connection check, busy (another
     * batch is upgrading the agent), needs_approval, incompatible or
     * up_to_date.
     */
    code?: string;
    /** Connection is what a connection check found. */
    connection?: ConnectionCheck;
    error?: string;
    /**
     * ExitCode and Output are those of a host that ran a command: its exit
     * code and the start of what it printed, for a list. A command that
     * failed shows its stderr, if it wrote any.
     */
    exit_code?: number;
    /** File is what sending or restoring a file did on the host. */
    file?: FileChange;
    finished_at_ms?: number;
    host_id: string;
    hostname: string;
    /** Job is how far a scan or an audit is. */
    job?: FollowedJob;
    output?: string;
    /**
     * Packages is what a check for package updates found on the host, or an
     * install did. The packages themselves and the log are on a single host only.
     */
    packages?: PackageUpdates;
    /**
     * Plugin is what a plugin install or upgrade came to on the host:
     * the row of the bulk plugin routes, with the scope change to approve
     * (needs_approval) or what the agent lacks (incompatible). Absent
     * before, and for a host the task did not get to.
     */
    plugin?: BulkInstallReply;
    /**
     * Removed is how far deleting files, or moving them to the trash, got. The
     * failures are on a single host only.
     */
    removed?: PathsRemoved;
    /**
     * Result is what the host answered, in the shape of a bulk exec
     * row; absent for other kinds and for a host that did not run the
     * command.
     */
    result?: BulkExecResult;
    /** Its place in the task. */
    seq: number;
    /** SSHKeys is what an SSH key task changed on the host. */
    ssh_keys?: SSHKeyChanges;
    started_at_ms?: number;
    state: "queued" | "running" | "succeeded" | "failed" | "offline" | "cancelled" | "unknown" | (string & {});
    /**
     * Upgrade is how far the host's agent upgrade got, or how it ended;
     * absent before the agent said anything.
     */
    upgrade?: UpgradeOutcome;
}

export interface BulkTaskHostView {
    agent_id: string;
    /**
     * Code refines state for programs, such as exit_nonzero, not_sent,
     * no_reply, server_stopped, forbidden, host_archived, host_look_only (the
     * host is set to look only: it was left out, or its agent refused it), those of a
     * connection check, busy (another
     * batch is upgrading the agent), needs_approval, incompatible or
     * up_to_date.
     */
    code?: string;
    /** Connection is what a connection check found. */
    connection?: ConnectionCheck;
    error?: string;
    /**
     * ExitCode and Output are those of a host that ran a command: its exit
     * code and the start of what it printed, for a list. A command that
     * failed shows its stderr, if it wrote any.
     */
    exit_code?: number;
    /** File is what sending or restoring a file did on the host. */
    file?: FileChange;
    finished_at_ms?: number;
    host_id: string;
    hostname: string;
    /** Job is how far a scan or an audit is. */
    job?: FollowedJob;
    output?: string;
    /**
     * Packages is what a check for package updates found on the host, or an
     * install did. The packages themselves and the log are on a single host only.
     */
    packages?: PackageUpdates;
    /**
     * Plugin is what a plugin install or upgrade came to on the host:
     * the row of the bulk plugin routes, with the scope change to approve
     * (needs_approval) or what the agent lacks (incompatible). Absent
     * before, and for a host the task did not get to.
     */
    plugin?: BulkInstallReply;
    /**
     * Removed is how far deleting files, or moving them to the trash, got. The
     * failures are on a single host only.
     */
    removed?: PathsRemoved;
    /** Its place in the task. */
    seq: number;
    /** SSHKeys is what an SSH key task changed on the host. */
    ssh_keys?: SSHKeyChanges;
    started_at_ms?: number;
    state: "queued" | "running" | "succeeded" | "failed" | "offline" | "cancelled" | "unknown" | (string & {});
    /**
     * Upgrade is how far the host's agent upgrade got, or how it ended;
     * absent before the agent said anything.
     */
    upgrade?: UpgradeOutcome;
}

export interface BulkTaskHostsResponse {
    hosts: BulkTaskHostView[];
    next_cursor?: string;
}

export interface BulkTaskRetryRequest {
    /**
     * Codes, when given, are the codes a host must have one of, such as
     * needs_approval or incompatible.
     */
    codes?: string[];
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    /**
     * States are the host states to repeat: failed, offline, unknown,
     * cancelled, each alone or narrowed by a code (failed:!needs_approval
     * is failed with any other code). Default: failed and offline.
     */
    states?: string[];
}

export interface BulkTaskView {
    /**
     * CanCancel: something of it can still be stopped. CanRetry: it ended, and
     * it can be started again.
     */
    can_cancel?: boolean;
    can_retry?: boolean;
    cancelled_at_ms?: number;
    cancelled_by?: string;
    /**
     * Codes is how many hosts have each code (BulkTaskHostView.code),
     * such as needs_approval; absent when none has one.
     */
    codes?: Record<string, number>;
    /** Hosts per state. */
    counts: Record<string, number>;
    created_at_ms: number;
    created_by: string;
    created_by_name?: string;
    /**
     * FileUntilMs is until when the file of a finished task that sent one can
     * be sent again; then the server deletes it.
     */
    file_until_ms?: number;
    finished_at_ms?: number;
    /**
     * HostUser is the user of the hosts that it runs as, because of the role of
     * who started it; absent for that of the agent.
     */
    host_user?: string;
    /** Hostname is that of the host, if it is only one. */
    hostname?: string;
    /** Hosts is the number of hosts, Counts how many are in each state. */
    hosts: number;
    id: string;
    /** Items is that in numbers, for files that are deleted or moved to the trash. */
    items?: TaskItems;
    kind: "exec" | "connect_check" | "agent_upgrade" | "plugin_install" | "plugin_upgrade" | "package_check" | "package_install" | "ssh_key_add" | "ssh_key_remove" | "ssh_key_restore" | "file_send" | "file_restore" | "file_delete" | "file_trash" | "host_report" | "security_scan" | "config_audit" | "inventory_read" | "service_action" | "container_action" | (string & {});
    max_concurrency: number;
    /** NewHosts: it runs the script on hosts because they are new. */
    new_hosts?: boolean;
    /**
     * Percent is how far that host is, or was when the task was cancelled.
     * Absent if it does not say.
     */
    percent?: number;
    project_id: string;
    /**
     * Request is what was asked for, on a single task only. For a
     * command: command, args, cwd, timeout_ms, interpreter (of a script,
     * whose text is the command) and env_names (the names
     * of its environment variables; their values are not kept). For a
     * connection check: address, port and tls. For an
     * agent upgrade: target_version and channel. For a plugin install or
     * upgrade: plugin_id, version, source, publisher_key_id, wasm_sha256,
     * granted_capabilities (for an upgrade: beyond each host's own),
     * confirm_scope_change and scope_digest. For package updates:
     * security_only, for a vulnerability that and its packages, and for an
     * install check_id and restart. For SSH keys:
     * fingerprints and names (their comments), to add them user and keys, to
     * remove them last_way_in, to restore files of (a task) and of_kind. For a
     * file: name, path, size, sha256, owner and mode, and to restore of. To
     * delete files or move them to the trash: paths and recursive. For a
     * host report, which has the id of its task: sections, commands and values.
     */
    request?: Record<string, unknown>;
    /**
     * RetriedAs is the task that went on from this one, for files that are
     * deleted or moved to the trash: they are retried only once.
     */
    retried_as?: string;
    /** RetryOf is the task this one repeats for some of its hosts. */
    retry_of?: string;
    scheduled?: boolean;
    /** ScriptID is the script it runs, Scheduled whether its schedule began it. */
    script_id?: string;
    selector?: string;
    /** State is running until every host has an outcome, then finished. */
    state: "running" | "finished" | (string & {});
    /**
     * StopAfter: once that many hosts failed or are unknown, the queued ones
     * are cancelled with the code stopped. Absent: never.
     */
    stop_after?: number;
    /**
     * Title says in one line what the task does. Of an inventory_read it is
     * what is read, as get_inventory_status names it; of an action the action
     * and its target, such as restart nginx.service; of many paths that are
     * deleted how many and where, such as 100 in /srv/uploads/.
     */
    title: string;
}

export interface BulkTasksResponse {
    next_cursor?: string;
    tasks: BulkTaskView[];
}

export interface CPU {
    cores?: number;
    microcode?: string;
    model?: string;
    sockets?: number;
    threads?: number;
    vendor?: string;
    vulnerabilities?: HardwareVulnerability[];
}

export interface CaResponse {
    cert_pem: string;
    created_at: string;
    created_by_user: string;
    project_id: string;
    serial_counter: number;
}

export interface CannotSave {
    /**
     * FreeBytes and TotalBytes are of the disk of the database, for who has
     * admin:settings; absent if the database is PostgreSQL.
     */
    free_bytes?: number;
    problem: "disk_full" | "read_only" | "io_error" | (string & {});
    since: string;
    total_bytes?: number;
}

export type CapabilityID = "log" | "kv" | "sysinfo" | "exec" | "commands" | "fs.read" | "fs.write" | "net.http" | "process" | "net.dial" | "net.listen" | (string & {});

export interface CapabilityScope {
    commands?: string[];
    family: string;
    hosts?: string[];
    paths?: string[];
}

export interface Certificate {
    ca: boolean;
    /** Error says why it could not be read; then nothing else is set. */
    error?: string;
    issuer?: string;
    key?: string;
    /** More certificates are after it in the file. */
    more: number;
    names: string[];
    names_total: number;
    not_after_unix?: number;
    not_before_unix?: number;
    path: string;
    self_signed: boolean;
    signature?: string;
    subject?: string;
}

export interface ChangeDetail {
    after?: string;
    before?: string;
    /** Cut: a text is longer than what is kept of it. */
    cut?: boolean;
    field: string;
    /**
     * Omitted: the texts differ and are not kept, as those of environment
     * variables.
     */
    omitted?: boolean;
    private?: boolean;
}

export interface ChangePasswordRequest {
    new_password: string;
    old_password: string;
    /** RevokeTokens also revokes the caller's personal access tokens. */
    revoke_tokens?: boolean;
}

export interface ChangedFile {
    path: string;
}

export interface CheckedAddress {
    address: string;
    /** What the operating system says to unreachable. */
    detail?: string;
    ms: number;
    result: "open" | "connection_refused" | "timeout" | "unreachable" | (string & {});
}

export interface CheckedCertificate {
    issuer: string;
    more_names?: number;
    /** The names and addresses it is for, at most 20. */
    names?: string[];
    not_after_unix: number;
    not_before_unix: number;
    /** By the clock and the certificate authorities of the host. */
    problems?: ("expired" | "not_yet_valid" | "wrong_name" | "untrusted" | (string & {}))[];
    subject: string;
}

export interface CheckedTLS {
    address: string;
    /** Can be there although the handshake failed. */
    certificate?: CheckedCertificate;
    detail?: string;
    /** Absent when the handshake was done. */
    error?: "not_tls" | "closed" | "timeout" | "failed" | (string & {});
    ms: number;
    version?: string;
}

export interface ClientFile {
    gid?: number;
    hosts: number;
    includes: number;
    invalid_lines: number;
    mode: number;
    other_settings: number;
    path: string;
    sha256?: string;
    size?: number;
    truncated: boolean;
    uid?: number;
}

export interface ClientHost {
    block: string;
    dropped?: Record<string, number>;
    file: string;
    hostname?: string;
    identity_files?: string[];
    line: number;
    patterns: string[] | null;
    port?: string;
    proxy_jump?: string;
    remote_user?: string;
    truncated?: boolean;
}

export type Code = "internal" | "invalid_argument" | "unauthenticated" | "forbidden" | "not_found" | "offline" | "canceled" | "request_timeout" | "conflict" | "gone" | "too_large" | "range_not_satisfiable" | "rate_limited" | "unsupported" | "upstream" | "unavailable" | "not_configured" | "timeout" | "session_required" | "confirmation_required" | "changed_meanwhile" | "already_exists" | "already_running" | "needs_agent_upgrade" | "unsupported_plugin" | "publisher_not_trusted" | "publisher_key_conflict" | "scope_change_needs_approval" | "build_changed" | "manifest_not_signed" | "plugin_not_installed" | "host_preparing" | "not_run" | "would_delete" | "upload_position" | "no_space" | "cannot_save" | "host_user_unavailable" | "second_factor_required" | "second_factor_setup_required" | "display_ended" | (string & {});

export interface CommandHistoryResult {
    entries: HistoryEntry[];
    limit: number;
    masked_values?: number;
    next_cursor?: string;
    offset: number;
    /**
     * Redaction is "policy" when the host's policy masks secrets in
     * commands, else "none".
     */
    redaction: Redaction;
    total: number;
}

export interface CommandHistoryUse {
    commands: number;
    /**
     * LastUnix is the time of the newest command that has one, 0 when
     * none does.
     */
    last_unix?: number;
    shell: string;
    username: string;
}

export interface CommentAlertRequest {
    /** Body is plain text of at most 2,000 characters. */
    body: string;
}

export type CompareState = "present" | "absent" | "unknown" | (string & {});

export type CompareStatus = "different" | "missing" | "hidden" | "unknown" | "same" | (string & {});

export interface ComparedCell {
    /** Count is how many processes of one name the values are from. */
    count?: number;
    /** Incomplete: the collection may have missed some of it. */
    incomplete?: boolean;
    /** Masked: a value, or a part of one, is hidden. */
    masked?: boolean;
    state: CompareState;
    value_truncated?: boolean;
    values?: string[];
    /**
     * ValuesOmitted is how many more values there are, ValueTruncated
     * says that a value is cut. Both only cut the answer: the whole
     * values were compared.
     */
    values_omitted?: number;
}

export interface ComparedHost {
    /**
     * Collected: there is data of the section. A host without it does
     * not count in the rows' statuses.
     */
    collected: boolean;
    collected_at_unix?: number;
    host_id: string;
    hostname: string;
    /**
     * Incomplete: the data does not cover everything on the host; Notes
     * say what is missing.
     */
    incomplete: boolean;
    /**
     * NotUpdated: the host is set to look only and does not provide this, so
     * the data stays as it was.
     */
    not_updated?: boolean;
    notes?: string[];
    os?: string;
    /** ReadingSinceUnix: somebody asked for the section and it is not done. */
    reading_since_unix?: number;
    /** Source is where the data is from, such as the package manager. */
    source?: string;
}

export interface ComparedRow {
    /** Cells are in the order of Comparison.Hosts. */
    cells: ComparedCell[];
    group?: string;
    /** Key asks for the row with whole values; only where some are cut. */
    key?: string;
    /**
     * Kind and Group say where the item is: an environment variable is of
     * a "process" (Group is its name) or a "file" (its path).
     */
    kind?: string;
    name: string;
    status: CompareStatus;
}

export interface Comparison {
    /**
     * Counts are the rows of each status that match the query, on every
     * page and whatever Status asks for.
     */
    counts: Record<string, number>;
    hosts: ComparedHost[];
    next_cursor?: string;
    /** Redaction is the strongest applied to any host. */
    redaction: Redaction;
    rows: ComparedRow[];
    section: string;
    values_hidden_by_mcp?: boolean;
}

export interface Config {
    /** What applies to an ordinary user, and to root. */
    effective: Effective;
    effective_root: Effective;
    external_key_sources: KeySource[] | null;
    files: SshauditFile[] | null;
    host_keys: HostKey[] | null;
    match_blocks: MatchBlock[] | null;
    private_host_keys: SshauditFile[] | null;
    settings: SshauditSetting[] | null;
    sshd: SSHD;
    truncated: boolean;
    warnings: SshauditWarning[] | null;
}

export interface ConfirmBody {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /** For is what you want to do then. It is only for the activity log, where a refused try has it. */
    for?: "new_token" | "new_secret" | "wider_token" | "cli_code" | "terminal_code" | "channel" | "new_user" | "invitation" | "new_password" | "rights" | "second_factor" | (string & {});
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
}

export interface ConfirmResponse {
    /** Confirmation goes into the header X-Platypus-Confirmation. */
    confirmation: string;
    expires_at: string;
}

export interface ConnectionCheck {
    /** What the name leads to, each address with its result. */
    addresses: CheckedAddress[];
    lookup_detail?: string;
    /** LookupError is why the name led to no address. */
    lookup_error?: "name_not_found" | "name_lookup_failed" | (string & {});
    /** Time to look the name up, 0 for an IP address. */
    lookup_ms: number;
    /** Addresses of the name that were not tried because there are too many. */
    more_addresses?: number;
    /** Only when TLS was asked for and a port is open. */
    tls?: CheckedTLS;
}

export interface Container {
    cap_add: string[] | null;
    cap_drop: string[] | null;
    command: string;
    /** RFC 3339, empty when it has not happened. */
    created: string;
    devices: string[] | null;
    finished: string;
    flags: AuditFlag[];
    host_namespaces: string[] | null;
    id: string;
    image: string;
    image_id: string;
    /** Few come with their value: the others may hold secrets. */
    labels: ContainerLabel[] | null;
    /** The source is the name of a volume, else a path on the host. */
    mounts: ContainerMount[] | null;
    name: string;
    networks: string[] | null;
    /** Pod is namespace/name of its Kubernetes pod. */
    pod?: string;
    /** The host port is 0 when it is not published. */
    ports: ContainerPort[] | null;
    privileged: boolean;
    read_only_rootfs: boolean;
    restart: string;
    runtime: "docker" | "podman" | "cri" | (string & {});
    security: string[] | null;
    /** Seq orders a host's containers: running ones first, by name. */
    seq: number;
    started: string;
    state: string;
    /** Truncated: the collector cut a text or a list. */
    truncated?: boolean;
    /** User is empty for the image's default. */
    user: string;
}

export interface ContainerActionResult {
    /**
     * State is the container's, collected after the action. Empty when it is
     * gone, or could not be collected.
     */
    state: string;
}

export interface ContainerImage {
    /** Containers is how many of the host's containers use it. */
    containers: number;
    created: string;
    digests: string[] | null;
    id: string;
    runtime: "docker" | "podman" | "cri" | (string & {});
    seq: number;
    size: number;
    /** Tags is empty for a dangling image. */
    tags: string[] | null;
    truncated?: boolean;
}

export interface ContainerLabel {
    name: string;
    value?: string;
}

export interface ContainerLogLine {
    /** Cut: it was longer. */
    cut?: boolean;
    /**
     * Stderr: it was written to standard error, which says nothing about how
     * bad it is.
     */
    stderr?: boolean;
    text: string;
    /** Time is when the runtime got it, RFC 3339. */
    time: string;
}

export interface ContainerLogs {
    /**
     * Incomplete: the host was still sending after 30 seconds, so newer lines
     * are missing.
     */
    incomplete: boolean;
    lines: ContainerLogLine[];
    /** MaskedValues is how many secrets the inventory policy masked. */
    masked_values: number;
    /**
     * TooLarge: older lines that were asked for are left out, as together
     * they are too large.
     */
    too_large: boolean;
}

export interface ContainerMount {
    destination: string;
    kind: string;
    source: string;
    writable: boolean;
}

export interface ContainerPort {
    container_port: number;
    host_ip: string;
    host_port: number;
    protocol: string;
}

export interface ContainersRefreshed {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    containers: number;
    findings: SeverityCounts;
    host_id: string;
    images: number;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    /**
     * Warnings: what the collection could not read or left out, as in
     * the collection status.
     */
    warnings?: string[];
}

export interface CrashDump {
    mtime_unix?: number;
    path: string;
}

export interface CreateAlertMuteRequest {
    /** EndsAtMs is at most 30 days after the start. */
    ends_at_ms: number;
    /**
     * HostID or Tag, a key or key=value, says which hosts; without both it is
     * all of the project.
     */
    host_id?: string;
    /** Reason says why, at most 500 bytes. */
    reason?: string;
    /**
     * RuleID is the only rule to mute. Without it all are, except for a login
     * after failed attempts.
     */
    rule_id?: string;
    /** StartsAtMs is now when absent, and at most 30 days ahead. */
    starts_at_ms?: number;
    tag?: string;
}

export interface CreateDisplayRequest {
    /** Addresses is where it may be used from; absent for anywhere. */
    addresses?: string[];
    /** Name says where the display is. Only the list and the activity show it. */
    name: string;
    /** Names: the display names the hosts. */
    names: boolean;
}

export interface CreateHostReportRequest {
    /** Commands: include commands, as the caller may see them. */
    commands?: boolean;
    /**
     * ID, a UUID chosen by the caller, names the task and the report. The same
     * request with it again makes no second report.
     */
    id?: string;
    /** Sections to put in; all when empty. */
    sections?: string[];
    /**
     * Values: include the values of environment variables. Needs
     * inventory:secrets.
     */
    values?: boolean;
}

export interface CreateInvitationRequest {
    projects?: UserProjectRole[];
    /** Recipient says whom it is for. Only the list and the activity log show it. */
    recipient: string;
    role: string;
}

export interface CreateJoinKeyRequest {
    description?: string;
    /** Hosts of the project to ask where the search finds none. */
    hosts?: string[];
    /** Put the address into the key, so that a host that reaches the server needs no other host. */
    include_server?: boolean;
    /** For how many hosts; 0 is 100. */
    max_uses?: number;
    /** Networks that new hosts may be in, as the server sees them; all if empty. */
    networks?: string[];
    /** It has no end: only revoking ends it. Not with ttl_seconds. */
    no_end?: boolean;
    /** For any number of hosts. Not with max_uses. */
    no_limit?: boolean;
    /** Where hosts reach the server. */
    server_endpoint: string;
    /** Tags that new hosts get. */
    tags?: JoinKeyTag[];
    /** How long it can be used; 0 is 30 days. */
    ttl_seconds?: number;
}

export interface CreateProjectRequest {
    name: string;
    slug: string;
}

export interface CreateProjectSecretRequest {
    description?: string;
    name: string;
    /**
     * Value is the plaintext, supplied once at create time. Echoed
     * back nowhere, never persisted in plaintext, and the field is
     * pointedly NOT included in any response shape.
     */
    value: string;
}

export interface CreateResumableScheduleRequest {
    agent_id: string;
    every: "once" | "hourly" | "daily" | "weekly" | (string & {});
    first_run_at_ms?: number;
    method: string;
    pause_ms?: number;
    plugin_id: string;
    request?: Record<string, unknown>;
}

export interface CreateRoleRequest {
    description?: string;
    /**
     * HostUser is the user of the hosts that people with the role work as,
     * without it that of the agent; only for a role in projects. It needs
     * version 1 and kind role: a server before 2.2.0 then refuses it, where it
     * would leave a field out that it does not know.
     */
    host_user?: string;
    is_global?: boolean;
    is_project?: boolean;
    kind?: string;
    name: string;
    permissions?: string[];
    slug: string;
    /** Version and Kind make the body a document. */
    version?: number;
}

export interface CreateUserRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
    password: string;
    /**
     * Projects are the user's roles in single projects. The user is
     * created with all of them or not at all.
     */
    projects?: UserProjectRole[];
    role: string;
    username: string;
}

export interface CreatedJoinKey {
    key: JoinKey;
    /** The key itself, for platypus-agent join. It is not shown again. */
    text: string;
}

export interface CredentialfilesFile {
    /** Certain: the name says it holds a credential; else it only may. */
    certain: boolean;
    /** ClosedBy is the directory that lets no other user in. */
    closed_by?: string;
    /**
     * DirsUnknown: the mode of a directory above is not known, so it may
     * be closed.
     */
    dirs_unknown?: boolean;
    flags: AuditFlag[];
    gid?: number;
    kind: string;
    mode: number;
    mtime_unix: number;
    /** Owner is the account that owns it, empty when there is none. */
    owner: string;
    path: string;
    size: number;
    /** UID and GID are missing when the agent does not report owners. */
    uid?: number;
    /** User is whose home it is in, empty for the files of the system. */
    user: string;
}

export interface DIMM {
    bank?: string;
    kind?: string;
    locator?: string;
    manufacturer?: string;
    part_number?: string;
    serial?: string;
    size_bytes: number;
    speed_mts?: number;
}

export interface DeleteHostTagResult {
    removed: boolean;
}

export interface DeletedAlertChannel {
    deleted: boolean;
}

export interface DeletedAlertRule {
    deleted: boolean;
}

export interface DeletedInspection {
    deleted: boolean;
}

export interface DeletedScript {
    deleted: boolean;
}

export interface DeniedJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /**
     * ConfirmAt goes with confirmation_required if the answer is to go there, and
     * its receipt along with this request. Else the answer goes with the request.
     */
    confirm_at?: string;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    permission?: string;
}

export interface DesktopPolicyRequest {
    clipboard: boolean;
    enabled: boolean;
    ports: string[];
}

export interface DesktopPolicyResponse {
    clipboard: boolean;
    enabled: boolean;
    ports: string[];
    /**
     * Recorded: a desktop that is opened now is recorded with all input. It is not
     * if a server admin has turned recording off.
     */
    recorded: boolean;
    /** ServerEnabled is the switch of the server; both must be on. */
    server_enabled: boolean;
}

export interface DirState {
    gid?: number;
    mode: number;
    status: string;
    uid?: number;
}

export interface DirectAnswerJSON {
    /** Ended is why the connection is over; the last line. */
    ended?: string;
    /** Key of the agent. */
    key?: string;
    own?: string[];
    /** Secret signs the packets that look for a way. */
    secret?: string;
    seen?: string[];
}

export interface DirectPolicy {
    enabled: boolean;
    /** ServerEnabled is the switch of the server. */
    server_enabled: boolean;
}

export interface DirectPolicyRequest {
    enabled: boolean;
}

export interface DirectRequestJSON {
    /** Key is its Ed25519 public key for this connection. */
    key: string;
    /** Own are the addresses of the computer itself. */
    own: string[];
    /** Seen are its addresses (ip:port) as STUN servers see them. */
    seen: string[];
}

export interface Disk {
    health?: Health;
    kind: string;
    mapped_name?: string;
    model?: string;
    name: string;
    partitions?: Partition[];
    raid_level?: string;
    raid_missing?: number;
    read_only?: boolean;
    removable?: boolean;
    rotational?: boolean;
    serial?: string;
    size_bytes?: number;
    state?: string;
    vendor?: string;
}

export interface DiskForecast {
    /** FullOn is a date and no time: the same one for all readers. */
    full_on: string;
    growth_per_day: number;
    mountpoint: string;
    used_percent: number;
}

export interface DiskPartition {
    device?: string;
    fstype?: string;
    /** The volume's name, which only Windows reports. */
    label?: string;
    mountpoint?: string;
    total_bytes?: number;
    used_bytes?: number;
    /**
     * Of what users can have, as in df: used / (used + available), so without
     * the blocks kept for root. Agents before 2.11 leave it out.
     */
    used_percent?: number;
}

export interface DiskSpaceDeleted {
    bytes: number;
    container?: boolean;
    path: string;
    pid: number;
    process: string;
    processes: number;
    service?: string;
}

export interface DiskSpaceDirectory {
    entries: number;
    path: string;
}

export interface DiskSpaceEvent {
    code?: string;
    error?: string;
    progress?: DiskSpaceProgress;
    result?: DiskSpaceResult;
}

export interface DiskSpaceFile {
    bytes: number;
    path: string;
}

export interface DiskSpaceFileSystem {
    device: string;
    inodes: number;
    inodes_used: number;
    mountpoint: string;
    total_bytes: number;
    type: string;
    used_bytes: number;
    /** UsedPercent is left out by agents before 2.11. */
    used_percent?: number;
}

export interface DiskSpaceKnown {
    bytes: number;
    kind: "journal" | "logs" | "package_cache" | "containers" | "container_images" | "container_volumes" | "core_dumps" | "kernels" | (string & {});
    path: string;
}

export interface DiskSpaceProgress {
    bytes: number;
    directories: number;
    elapsed_ms: number;
    files: number;
}

export interface DiskSpaceResult {
    agent_is_root: boolean;
    deleted: DiskSpaceDeleted[];
    deleted_bytes: number;
    deleted_files: number;
    /** Directories counts the mount point too. */
    directories: number;
    duration_ms: number;
    file_system: DiskSpaceFileSystem;
    files: number;
    found_bytes: number;
    known: DiskSpaceKnown[];
    largest_files: DiskSpaceFile[];
    most_entries: DiskSpaceDirectory[];
    searched_at_unix: number;
    /** SharedBlocks: files share blocks, so the sizes can exceed what is used. */
    shared_blocks: boolean;
    stopped_after?: "time" | "directories" | "hard_links" | (string & {});
    /** Tree is the mount point, or the directory a request asked for. */
    tree: DiskSpaceTree;
    unexplained_bytes: number;
    unreadable_directories: number;
}

export interface DiskSpaceSearchBody {
    mountpoint: string;
}

export interface DiskSpaceSearched {
    duration_ms: number;
    searched_at_unix: number;
    stopped_after?: "time" | "directories" | "hard_links" | (string & {});
}

export interface DiskSpaceTree {
    bytes: number;
    cut?: boolean;
    directory?: boolean;
    entries?: DiskSpaceTree[];
    name: string;
    others?: number;
    others_bytes?: number;
}

export interface DispatchReply {
    error?: string;
    host_id: string;
    output: string;
    session_hash: string;
}

export interface DispatchV2Request {
    command: string;
    /** seconds; defaults to 3 */
    timeout?: number;
}

export interface Display {
    alerts: DisplayAlerts;
    /** AtMs is the time of the server, in Unix milliseconds. */
    at_ms: number;
    /** Edition is absent in the open edition. */
    edition?: string;
    elsewhere: HostCount;
    hosts: number;
    /** Names says that the hosts are named. */
    names: boolean;
    online: number;
    /**
     * Places have the most hosts first; Elsewhere counts the hosts without a
     * known place.
     */
    places: HostPlace[];
    project: string;
    usage: DisplayUsage;
    version: string;
}

export interface DisplayAlert {
    host?: string;
    kind: string;
    opened_at_ms: number;
    percent?: number;
    /** Place is the id of the place of its host, if that is known. */
    place?: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    /**
     * What is cpu, memory or disk and Percent how much of it was used, of an
     * alert about that.
     */
    what?: "cpu" | "memory" | "disk" | (string & {});
}

export interface DisplayAlerts {
    by_severity: Record<string, number>;
    open: number;
    worst: DisplayAlert[];
}

export interface DisplayAverage {
    at_ms: number;
    cpu?: number;
    memory?: number;
}

export interface DisplayHostUse {
    host: string;
    percent: number;
}

export interface DisplayLinkJSON {
    addresses: string[];
    created_at: string;
    /** EndsAt is when the link ends if nobody uses it. */
    ends_at: string;
    id: string;
    /** LastUsedAt can be an hour old; absent before the first use. */
    last_used_at?: string;
    last_used_from?: string;
    made_by: string;
    made_by_id: string;
    name: string;
    names: boolean;
    /** Refused: who made it may not have it any more, so it does not work. */
    refused?: boolean;
}

export interface DisplayUsage {
    cpu: DisplayUse;
    /** Disk is of the fullest file system of each host. */
    disk: DisplayUse;
    /** Hour are the averages of the last hour, the oldest first. */
    hour: DisplayAverage[];
    memory: DisplayUse;
}

export interface DisplayUse {
    average: number;
    hosts: number;
    over_80: number;
    over_90: number;
    /** Top are the hosts that use the most; empty without names. */
    top: DisplayHostUse[];
}

export interface DocProblem {
    /** Code says what, for programs; Value is what it is about. */
    code: string;
    /** Line is the line in the text, from 1; 0 if it has none. */
    line?: number;
    /** Message says it in English. */
    message: string;
    /** Path is where, as a JSON pointer: /permissions/3. */
    path: string;
    /** Suggestion is what was probably meant. */
    suggestion?: string;
    value?: string;
}

export interface DropPlaceJSON {
    /** For fs_upload_start: it writes as this user. */
    drop_ticket: string;
    /** Empty if it is not known: ask for it. */
    folder: string;
    /** Empty if the files will be of the user of the agent, or of whom the role names. */
    user: string;
}

export interface DropPlacesJSON {
    agent_id: string;
    /** For fs_upload_start: it writes as this user. */
    drop_ticket: string;
    /** Empty if it is not known: ask for it. */
    folder: string;
    os: string;
    /** Who is signed in at a desktop, to choose from. */
    people?: DropPlaceJSON[];
    /** What runs in the terminal instead of a shell. */
    program?: string;
    /** False: ask the person for the folder. */
    sure: boolean;
    /** Empty if the files will be of the user of the agent, or of whom the role names. */
    user: string;
    /**
     * Why it is not sure: program, container, folder, folder_gone, windows,
     * system, server_of_system, signed_out, old_agent, other_user.
     */
    why?: string;
}

export interface Effective {
    settings: EffectiveSetting[] | null;
    /**
     * sshd: printed by sshd -T. derived: worked out from the files, without
     * the algorithm lists. none: nothing to report.
     */
    source: "sshd" | "derived" | "none" | (string & {});
}

export interface EffectiveSetting {
    keyword: string;
    origin: "sshd" | "config" | "default" | (string & {});
    value: string;
}

export interface EnableRequest {
    enabled: boolean;
}

export interface EnrollmentPresetItem {
    auto_approve: boolean;
    created_at: string;
    created_by_user?: string;
    description?: string;
    /** One of the presets that a new project starts with. */
    is_seed: boolean;
    max_uses?: number;
    name: string;
    pat_description?: string;
    pat_max_uses?: number;
    plugin_specs?: PluginSpec[];
    preset_id: string;
    project_id: string;
    server_endpoint?: string;
    target_arch?: string;
    target_os?: string;
    ttl_seconds?: number;
    updated_at: string;
}

export interface EnrollmentTokenListItem {
    binding_host_alias?: string;
    binding_machine_id?: string;
    description?: string;
    expires_at: string | null;
    issued_at: string;
    issued_by_user: string;
    max_uses: number | null;
    revoked: boolean;
    revoked_at?: string;
    revoked_reason?: string;
    /** derived */
    status: "pending" | "consumed" | "expired" | "revoked" | (string & {});
    token_id: string;
    uses: number;
}

export interface Entry {
    attrs?: Record<string, string>;
    level: string;
    message: string;
    plugin?: string;
    /** "agent" for the agent's own log, "plugin" for a plugin's. */
    source: string;
    time: string;
}

export interface EnvFileSummary {
    kind?: string;
    path: string;
    truncated?: boolean;
    user?: string;
    var_count: number;
}

export interface EnvMatch {
    collected_at_unix: number;
    host_id: string;
    hostname: string;
    name: string;
    path?: string;
    pid?: number;
    process?: string;
    source: "process" | "file" | (string & {});
    user?: string;
    value: string;
    /** ValueTruncated: the value was cut for a bounded (MCP) caller. */
    value_truncated?: boolean;
}

export interface EnvProcessSummary {
    /**
     * Cmdline is masked under the host's policy like the command
     * history.
     */
    cmdline?: string;
    cmdline_truncated?: boolean;
    env_var_count: number;
    environment_error?: string;
    environment_truncated?: boolean;
    exe?: string;
    name: string;
    pid: number;
    ppid: number;
    user?: string;
}

export interface EnvSearchResult {
    hosts_scanned: number;
    limit: number;
    matches: EnvMatch[];
    next_cursor?: string;
    /** Redaction is the strongest redaction applied to any host scanned. */
    redaction: Redaction;
    truncated: boolean;
    /** ValuesHiddenByMCP: see HostEnvironmentResult. */
    values_hidden_by_mcp?: boolean;
}

export interface ErrorJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
}

export interface ExchangeCLICodeRequest {
    code: string;
}

export interface ExchangeCLICodeResponse {
    /** Addresses is where it may be used from; absent for anywhere. */
    addresses?: string[];
    /**
     * AllProjects: it works in every project of its owner; else only in
     * Projects, by their slugs.
     */
    all_projects: boolean;
    created_at: string;
    expires_at: string;
    name: string;
    /** OldSecret is there after a new secret, while the one before works, too. */
    old_secret?: OldSecretJSON;
    projects?: string[];
    scopes: string[];
    /** pat_<id>.<secret> */
    token: string;
    token_id: string;
    username: string;
}

export interface ExecResponse {
    exit_code: number;
    stderr: string;
    stderr_base64?: string;
    stderr_truncated?: boolean;
    stdout: string;
    /** StdoutBase64 and StderrBase64 take the place of stdout and stderr with raw. */
    stdout_base64?: string;
    /**
     * The end of the output is missing: a host sends at most 900 KiB of stdout and
     * 100 KiB of stderr.
     */
    stdout_truncated?: boolean;
}

export interface ExpectProblemRequest {
    /** HostID is empty for the problem on every host of the project. */
    host_id?: string;
    item: string;
    kind: "hardware" | "services" | "backups" | "vulnerabilities" | (string & {});
    /** Note says why, at most 500 bytes. */
    note: string;
    problem: string;
}

export interface FileChange {
    /** Copy is the old file. */
    copy?: string;
    old_sha256?: string;
    /** Path is the file itself, where the path that was asked for is a link. */
    path: string;
    /** SHA256 is of the file that is there now, OldSHA256 of the copy. */
    sha256: string;
    /**
     * State is replaced, new (there was none), same (nothing was changed) or
     * restored.
     */
    state: "replaced" | "new" | "same" | "restored" | (string & {});
}

export interface FileChanges {
    changes: FileVersionView[];
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    next_cursor?: string;
}

export interface FileChangesAccepted {
    accepted: number;
}

export interface FileCheck {
    changed_total: number;
    checked_at_unix: number;
    manager: string;
    not_read: number;
}

export interface FileDiff {
    before_id?: string;
    /** Cut: there are more lines, or longer ones. */
    cut?: boolean;
    id: string;
    lines: Line[];
    path: string;
    /** Reason is why there are no lines; empty when there are. */
    reason?: "private" | "owner_only" | "too_large" | "not_kept" | "binary" | "same_content" | "none" | (string & {});
}

export interface FileGroup {
    first_seen_unix: number;
    /** The first few. */
    hosts: FileGroupHost[];
    hosts_total: number;
    last_seen_unix: number;
    path: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    state: FileState;
    /** StateHash names the new state in AcceptFileGroupRequest. */
    state_hash: string;
}

export interface FileGroupHost {
    host_id: string;
    hostname: string;
}

export interface FileGroups {
    groups: FileGroup[];
    /** Total may be more than are listed. */
    total: number;
}

export interface FileSend {
    agent_ids: string[];
    /** FileID is the id that the server gave the file (files_hold). */
    file_id: string;
    /** Mode is three octal digits. Without it the mode stays; a new file gets 0644. */
    mode?: string;
    /** Name is what the file is called where it comes from. It is shown only. */
    name: string;
    /**
     * Owner is a user or user:group. Without it the owner stays; a new file is
     * that of the agent, root.
     */
    owner?: string;
    /** Path is the full path of the file on the hosts. Its folder must exist. */
    path: string;
    /**
     * Selector is how the hosts were chosen, such as "tag:env=prod". It is
     * recorded only.
     */
    selector?: string;
}

export interface FileState {
    gid?: number;
    mode?: number;
    /** ModifiedAt is what the host says. It can be set to anything. */
    mtime_unix?: number;
    /** OwnerOnly: only owner and mode are looked at. */
    owner_only?: boolean;
    /** Private is why the content stays on the host. */
    private?: string;
    /** SHA256 is empty when it is not known, and for a private file. */
    sha256?: string;
    size?: number;
    target?: string;
    type: string;
    uid?: number;
}

export interface FileSystemSpace {
    device: string;
    forecast?: DiskForecast;
    inodes: number;
    inodes_used: number;
    last_search?: DiskSpaceSearched;
    mountpoint: string;
    total_bytes: number;
    type: string;
    used_bytes: number;
    /** UsedPercent is left out by agents before 2.11. */
    used_percent?: number;
}

export interface FileVersionView {
    /** Accepted is the state that was accepted before; absent: there was no file. */
    accepted?: FileState;
    after_at_unix?: number;
    /** Change is empty for a file as the first scan found it. */
    change: "" | "added" | "removed" | "changed" | (string & {});
    host_id: string;
    id: string;
    note?: string;
    package?: string;
    path: string;
    review: "open" | "accepted" | "package" | "undone" | "superseded" | "unwatched" | "baseline" | (string & {});
    reviewed_at_unix?: number;
    reviewed_by?: string;
    /** The change came between the scan at AfterAtUnix and that at SeenAtUnix. */
    seen_at_unix: number;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    state: FileState;
}

export interface FileWatchEntry {
    /** Exclude are names or, with a /, whole paths to leave out. */
    exclude?: string[];
    /** OwnerOnly looks at owner and mode, not at the content. */
    owner_only?: boolean;
    /** Path may have * and ?, which stay within a name. */
    path: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface FileWatchView {
    defaults: FileWatchEntry[];
    /** The paths of the defaults that are not watched. */
    disabled: string[];
    entries: FileWatchEntry[];
    max_entries: number;
    updated_at_unix?: number;
    updated_by?: string;
}

export interface FindingResponse {
    category: string;
    check_id: string;
    description: string;
    evidence: string;
    /** stable id like "ssh.permitrootlogin" */
    finding_id: string;
    /** Only in lists across hosts. */
    host_id?: string;
    host_name?: string;
    /** storage row id */
    id: string;
    references?: string[];
    remediation: string;
    scanned_at_unix?: number;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    title: string;
}

export interface FindingsCategory {
    category: string;
    count: number;
}

export interface FindingsPageResponse {
    findings: FindingResponse[];
    next_cursor?: string;
    total?: number;
    total_capped?: boolean;
}

export interface FindingsSummary {
    /** Categories splits them by category, most first. */
    categories: FindingsCategory[];
    critical: number;
    high: number;
    /** Hosts is how many hosts have one of them. */
    hosts: number;
    /** ScannedHosts is how many of the approved hosts have been scanned. */
    scanned_hosts: number;
}

export interface Firewall {
    backend?: string;
    family: "ipv4" | "ipv6" | (string & {});
    reason?: string;
    rules: number;
    /** State: DefaultDeny, Partial, Open, NoTool or Unknown. */
    state: "default_deny" | "partial" | "open" | "no_tool" | "unknown" | (string & {});
}

export interface FollowedJob {
    done: number;
    /** Found is what a scan that is done found, by severity. */
    found?: SeverityCounts;
    total: number;
    /** Waiting: the agent is offline, and the job goes on when it is back. */
    waiting?: boolean;
}

export interface GPUInfo {
    /** PCI bus id where applicable */
    bus_id?: string;
    /** driver module name, e.g. "nvidia", "amdgpu" */
    driver?: string;
    driver_version?: string;
    /** vendor-local ordinal (nvidia-smi index) */
    index?: number;
    /** brand / product name */
    model?: string;
    /** 0 = unknown */
    utilization_pct?: number;
    /** vendor-provided uuid if any */
    uuid?: string;
    /** "NVIDIA" | "AMD" | "Intel" | "Apple" | ... */
    vendor?: string;
    /** 0 = unknown */
    vram_total_bytes?: number;
    /** 0 = unknown */
    vram_used_bytes?: number;
}

export interface GitreposRepository {
    branch: string;
    /** ChangedUnix is when HEAD last moved. */
    changed_unix?: number;
    commit: string;
    fetched_unix?: number;
    flags: AuditFlag[];
    /** InSync is missing when it is not known. */
    in_sync?: boolean;
    main?: string;
    mode: number;
    /** Owner is the account that owns it, empty when there is none. */
    owner: string;
    path: string;
    /** Remotes are at most 20. */
    remotes: Remote[];
    state?: string;
    traits: string[];
    type: "normal" | "bare" | "worktree" | (string & {});
    /** UID is missing when the agent does not report owners. */
    uid?: number;
    /** Upstream is what the branch follows, such as origin/main. */
    upstream?: string;
    user: string;
}

export interface Growth {
    at_unix: number;
    counter: string;
    from: number;
}

export interface HardwareVulnerability {
    name: string;
    state: string;
}

export interface Health {
    attributes?: Attribute[];
    cable_errors?: number;
    critical_warning?: number;
    detail?: string;
    grew?: Growth[];
    media_errors?: number;
    missing?: string;
    passed?: boolean;
    pending_sectors?: number;
    power_on_hours?: number;
    /**
     * ReadAtUnix is set for values of an earlier collection, which are kept
     * while there are no new ones.
     */
    read_at_unix?: number;
    reallocated_sectors?: number;
    spare_limit_percent?: number;
    spare_percent?: number;
    temperature_c?: number;
    temperature_limit_c?: number;
    too_hot?: boolean;
    uncorrectable_sectors?: number;
    wear_percent?: number;
}

export interface HeldBackPlugin {
    hosts: number;
    plugin_id: string;
    reasons: string[];
    /** The version held back, not the one installed. */
    version: string;
}

export interface HeldFile {
    /** ExpiresAtMs is when it is deleted unless a task has taken it. */
    expires_at_ms: number;
    id: string;
    sha256: string;
    size: number;
}

export interface HistoryEntry {
    command: string;
    entry_index: number;
    first_seen_at_unix: number;
    host_id: string;
    id: string;
    last_seen_at_unix: number;
    line_no?: number;
    occurred_at_unix?: number;
    project_id: string;
    shell?: string;
    source_path: string;
    /** Truncated: the command was cut for a bounded (MCP) caller. */
    truncated?: boolean;
    username?: string;
}

export interface HistoryMatch {
    command: string;
    entry_index: number;
    first_seen_at_unix: number;
    host_id: string;
    hostname: string;
    id: string;
    last_seen_at_unix: number;
    line_no?: number;
    occurred_at_unix?: number;
    project_id: string;
    shell?: string;
    source_path: string;
    /** Truncated: the command was cut for a bounded (MCP) caller. */
    truncated?: boolean;
    username?: string;
}

export interface HistorySearchResult {
    entries: HistoryMatch[];
    limit: number;
    next_cursor?: string;
    offset: number;
    redaction: Redaction;
    /** Every match, but for those of this page that were withheld. */
    total: number;
    /** Matches of this page on hosts that are archived. */
    withheld?: number;
}

export interface HostAnnotationsResult {
    /** Whether the caller holds hosts:annotate on this host. */
    can_edit: boolean;
    note: HostNoteView;
    tags: HostTagView[];
}

export interface HostAudit {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    /**
     * Counts is what was left out on purpose: for credential files,
     * empty_files; for network security, trusted_authorities and
     * binary_certificates.
     */
    counts: Record<string, number>;
    cut?: InventoryCut;
    findings: InventoryFinding[];
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    items_total: number;
    /** OwnersMissing: the agent is too old to report who owns a file. */
    owners_missing?: boolean;
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    project_id: string;
    types: Record<string, number>;
    users: string[];
    warnings: HostauditWarning[];
}

export interface HostAuthEvents {
    /** Coverage comes with the first page only. */
    coverage?: AuthCoverageView;
    events: AuthEventView[];
    host_id: string;
    /** MaskedValues counts masked parts of commands, and hidden names. */
    masked_values?: number;
    /** NamesHidden: names that may be passwords read [redacted]. */
    names_hidden: boolean;
    names_hidden_by_mcp?: boolean;
    next_cursor?: string;
    /** Redaction of commands: none, or policy. */
    redaction: Redaction;
}

export interface HostAutostart {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    /**
     * Counts is what was left out on purpose: systemd_units_not_started,
     * systemd_units_masked, init_scripts_replaced.
     */
    counts: Record<string, number>;
    cut?: InventoryCut;
    entries_total: number;
    findings: InventoryFinding[];
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    kinds: Record<string, number>;
    /** OwnersMissing: the agent is too old to report who owns a file. */
    owners_missing?: boolean;
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    project_id: string;
    users: string[];
    warnings: HostauditWarning[];
}

export interface HostAutostartEntries {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    /** CommandsSearched: the query looked into the commands too. */
    commands_searched: boolean;
    cut?: InventoryCut;
    entries: AutostartEntry[];
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    masked_values?: number;
    next_cursor?: string;
    redaction: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface HostBackup {
    check: BackupCheck;
    /** Result is missing before the first look. */
    result?: Backup;
    /** State is that of Result, stale, or empty before the first look. */
    state?: "good" | "problem" | "unchecked" | "absent" | "stale" | (string & {});
}

export interface HostBackups {
    backups: HostBackup[];
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    policy_mode: "full" | "masked" | "disabled" | (string & {});
}

export interface HostContainerImages {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    host_id: string;
    images: ContainerImage[];
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    next_cursor?: string;
    total: number;
}

export interface HostContainerList {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    /** CommandsSearched: the query looked into the commands too. */
    commands_searched: boolean;
    containers: Container[];
    cut?: InventoryCut;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    masked_values?: number;
    next_cursor?: string;
    redaction: Redaction;
    /** Total matches the filter, over all pages. */
    total: number;
    values_hidden_by_mcp?: boolean;
}

export interface HostContainers {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    containers_total: number;
    cut?: InventoryCut;
    findings: InventoryFinding[];
    host_id: string;
    images_total: number;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    project_id: string;
    runtimes: Runtime[];
    states: Record<string, number>;
    warnings: HostauditWarning[];
}

export interface HostControlProofResponse {
    host_id: string;
    issued_at: string;
    last_error: string;
    path: string;
    project_id: string;
    token: string;
    updated_at_unix: number;
    written_at: string;
}

export interface HostCount {
    /**
     * Alerts counts the open alerts of these hosts, of the kinds that the
     * caller may read. As in alerts_summary, a muted alert is open and an
     * acknowledged one is not.
     */
    alerts: number;
    hosts: number;
    online: number;
    /** WorstAlert is the highest severity among them; absent without any. */
    worst_alert?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface HostDiskSpace {
    file_systems?: FileSystemSpace[];
    host_id: string;
    result?: DiskSpaceResult;
    /** Unavailable is why the host could not be asked, and cannot be searched. */
    unavailable?: Body;
}

export interface HostEnvironmentResult {
    collected_at_unix?: number;
    host_id: string;
    masked_values?: number;
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    project_id: string;
    /**
     * Redaction is "none", "policy" (the host's policy masks secrets)
     * or "all" (the caller may not see values).
     */
    redaction: Redaction;
    snapshot: Record<string, unknown> | null;
    updated_at_unix?: number;
    /**
     * ValuesHiddenByMCP: the server hides inventory values from MCP
     * callers (no --mcp-allow-secret-values), so Redaction is "all"
     * whatever the caller's permissions.
     */
    values_hidden_by_mcp?: boolean;
}

export interface HostEnvironmentSummary {
    /**
     * Collected: a snapshot is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    errors?: string[];
    file_count: number;
    files: EnvFileSummary[];
    files_truncated: boolean;
    host_id: string;
    masked_values?: number;
    policy_mode: string;
    process_count: number;
    processes: EnvProcessSummary[];
    /** ProcessesTruncated / FilesTruncated: the list was cut at limit. */
    processes_truncated: boolean;
    project_id: string;
    /**
     * Redaction, MaskedValues, PolicyMode and ValuesHiddenByMCP are
     * those of HostEnvironmentResult.
     */
    redaction: Redaction;
    /**
     * SnapshotTruncated: the collector stopped before the end (too
     * many processes or files).
     */
    snapshot_truncated: boolean;
    values_hidden_by_mcp?: boolean;
    variable_count: number;
}

export interface HostFacet {
    count: number;
    value: string;
}

export interface HostFacets {
    /**
     * LastAddress is the address of the server that the host which connected
     * last had used, while none is online.
     */
    last_address?: string;
    machine_type: HostFacet[];
    /**
     * Machines is how many machines the hosts run on, as far as they are known
     * by their hardware; a container counts for none. SharedMachine is how many
     * hosts are on a machine that has several.
     */
    machines: number;
    os: HostFacet[];
    shared_machine: number;
    status: HostFacet[];
    tag: HostFacet[];
    /**
     * Windows is how many hosts run Windows, while none is online: they need
     * another install command. OS has names like "Microsoft Windows 11 Pro".
     */
    windows?: number;
}

export interface HostFact {
    name: string;
    value: string;
}

export interface HostFileIntegrity {
    /** BaselineAtUnix is the first scan: what was there then is no change. */
    baseline_at_unix?: number;
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    cut?: InventoryCut;
    files: number;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    not_reviewed: number;
    /** Open are the changes that nobody has reviewed. */
    open: SeverityCounts;
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    unread: Unread[];
    warnings: HostauditWarning[];
}

export interface HostInventoryChanges {
    changes: InventoryChangeView[];
    cut?: InventoryCut;
    host_id: string;
    /** Limited are the kinds of which the host has more than is compared. */
    limited?: string[];
    masked_values?: number;
    next_cursor?: string;
    redaction: Redaction;
    /**
     * SinceUnix is when recording began, by kind. A kind that is missing
     * was not collected yet.
     */
    since_unix: Record<string, number>;
    values_hidden_by_mcp?: boolean;
}

export interface HostKey {
    bits: number | null;
    fingerprint: string;
    path: string;
    type: string;
}

export interface HostListRead {
    /** Error is empty when the list was read and stored. */
    error?: string;
    host_id: string;
    /**
     * Reading: it takes longer, and will be stored. The status of the host's
     * inventory says when, or why not.
     */
    reading?: StillReading;
}

export interface HostListResponse {
    hosts: HostResponse[];
    /** NextCursor is the cursor of the next page; absent on the last. */
    next_cursor?: string;
    /** Total counts the matching hosts over all pages. */
    total: number;
}

export interface HostListeners {
    host_id: string;
    /** Incomplete: the host has more than were read. */
    incomplete?: boolean;
    listeners: InventoryListener[];
    masked_values?: number;
    owners_limited?: boolean;
    /**
     * OwnersSupported is false when the host's plugin does not look for
     * processes: an old one, or another OS than Linux.
     */
    owners_supported: boolean;
    redaction: Redaction;
    /** Total counts those that match, before the cut for MCP. */
    total: number;
    unreadable_processes: number;
}

export interface HostListsRead {
    hosts: HostListRead[];
}

export interface HostLogForwarding {
    /** Level is the project's forwarding level. */
    level: "off" | "error" | "warn" | "info" | "debug" | (string & {});
    /** Streaming is true while the agent has its log stream open. */
    streaming: boolean;
    /**
     * Supported is false for an agent that does not advertise log
     * forwarding: its window stays empty.
     */
    supported: boolean;
}

export interface HostLogsResponse {
    /**
     * Counts is how many lines the server keeps from each plugin, by its ID,
     * and from the agent itself, as "agent".
     */
    counts: Record<string, number>;
    entries: Entry[];
    forwarding: HostLogForwarding;
    /** Since is when the server started: it has no line from before. */
    since: string;
}

export interface HostMachineView {
    /** Clone: the machine id is that of a host on another machine. */
    clone?: boolean;
    hardware_id?: string;
    hidden?: boolean;
    missing?: "container" | "no_permission" | "none" | "not_reported" | (string & {});
    serial_number?: string;
}

export interface HostMetrics {
    /** DiskForecasts is about now, whatever since and until are. */
    disk_forecasts: DiskForecast[];
    host_id: string;
    oom_kills: OomKill[];
    points: HostMetricsPoint[];
    recording: boolean;
    since: number;
    step_seconds: number;
    /** Supported: the host's agent can measure. Recording: it is asked to. */
    supported: boolean;
    until: number;
}

export interface HostMetricsPoint {
    at: number;
    cpu?: MetricsValue;
    /** The pressures are absent when the kernel does not report them. */
    cpu_pressure?: MetricsValue;
    /** Disks is how full each file system was at most. */
    disks?: Record<string, number>;
    io_pressure?: MetricsValue;
    load?: MetricsValue;
    memory?: MetricsValue;
    memory_pressure?: MetricsValue;
    receive?: MetricsValue;
    /** Services is absent unless the host was busy, and for longer ranges. */
    services?: ServiceUsage[];
    swap?: MetricsValue;
    transmit?: MetricsValue;
}

export interface HostNoteView {
    note: string;
    updated_at_unix?: number;
    updated_by?: string;
}

export interface HostPlace {
    /**
     * Alerts counts the open alerts of these hosts, of the kinds that the
     * caller may read. As in alerts_summary, a muted alert is open and an
     * acknowledged one is not.
     */
    alerts: number;
    city?: string;
    country: string;
    country_code: string;
    hosts: number;
    /** ID is what ListHostsRequest.Place takes. */
    id: string;
    lat: number;
    lon: number;
    online: number;
    /** What is known of the place; its coordinates are of that. */
    precision: Precision;
    province?: string;
    /** WorstAlert is the highest severity among them; absent without any. */
    worst_alert?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface HostPlacesResult {
    /**
     * Database is false when the server has no location database, and so
     * knows no places.
     */
    database: boolean;
    /**
     * NoAddress counts the hosts without a public address, Unknown those
     * whose address the database does not place.
     */
    no_address: HostCount;
    /** Places have the most hosts first. */
    places: HostPlace[];
    /**
     * ThroughOthers counts the hosts of all of these that are connected through
     * another host, or were when they were last online.
     */
    through_others: number;
    unknown: HostCount;
}

export interface HostPreparationView {
    /** Current is the attempt that runs, or the last one that ended. */
    current?: PreparedPluginView;
    /** Details: the caller has plugins:read. The rest is absent without it. */
    details: boolean;
    /** Failures are the plugins that the newest round could not install. */
    failures: PreparedPluginView[];
    milestones: PreparationMilestone[];
    next: number;
    /** Percent is the share of the bytes that are installed. */
    percent: number;
    plugins: PreparedPluginView[];
    /** Round is absent when there is none. */
    round?: PreparationRound;
    /**
     * Rounds are all that are kept, the newest first, and Plugins the attempts
     * in them that changed after the one asked for, the oldest first. Next is
     * what to ask for then.
     */
    rounds: PreparationRound[];
    /** SecondsLeft is absent while nothing can be said. */
    seconds_left?: number;
    state: "none" | "running" | "interrupted" | "failed" | "done" | (string & {});
}

export interface HostPreparing {
    done: number;
    failed: number;
    kind: "first" | "upgrade" | (string & {});
    state: "running" | "failed" | (string & {});
    total: number;
}

export interface HostPreview {
    bad?: string[];
    /** Buttons are the words of the links below, the first one to the host. */
    buttons?: string[];
    /** Default is the built-in template in the language of the channel. */
    default: HostTemplate;
    /** Fields are those that a template may have with these settings. */
    fields: ("AgentText" | "ArchText" | "AtText" | "Bad" | "Before" | "CPUSummary" | "CPUText" | "Changes" | "DiskSummary" | "Host" | "Hostname" | "ISP" | "KernelVersion" | "LastSeenText" | "Location" | "MemorySummary" | "MemoryText" | "MetricsTimeText" | "Note" | "OSText" | "OfflineFor" | "Online" | "PrimaryIP" | "PrimaryIPText" | "Project" | "PublicAddress" | "PublicAddressText" | "SystemText" | "URL" | "UptimeText" | (string & {}))[];
    groups?: PreviewGroup[];
    /** Lead is that the host restarted. */
    lead?: string;
    /** Problem is why the template cannot be used; then there is no text. */
    problem?: TemplateProblem;
    /** Text is that of the channel's own template, in place of what stands from Lead to Groups. */
    text?: string;
    title: string;
    /** Top is the line below the title, with the project. */
    top: string;
}

export interface HostPublicAddress {
    /** The STUN server or website; absent for the Platypus server. */
    by?: string;
    info: Info;
    ip: string;
    /** The server saw it, a STUN server or a website said it. */
    source: "link" | "stun" | "website" | (string & {});
}

export interface HostRelayRequest {
    /** Never: the host carries nobody. */
    never: boolean;
}

export interface HostReport {
    alerts?: ReportListAlertView;
    autostart?: ReportListReportEntry;
    collectors?: ReportCollector[];
    /** Commands: commands are in it, as far as GeneratedBy may see them. */
    commands: boolean;
    config?: ReportListReportLeak;
    containers?: ReportContainers;
    environment?: ReportListReportEnvVar;
    findings?: ReportFindings;
    generated_at_unix: number;
    generated_by: string;
    history?: ReportHistory;
    host: ReportHost;
    /** ID is that of the stored report. */
    id?: string;
    listeners?: ReportItems;
    logins?: AuthEventsSummary;
    masked_values: number;
    packages?: ReportItems;
    processes?: ReportListReportProcess;
    /** Redaction of the commands, and how many secrets were masked in all. */
    redaction: Redaction;
    schema_version: number;
    sections: ReportSection[];
    /**
     * ServerVersion made it, Collectors are the plugins that its data is
     * from; absent in reports of older servers.
     */
    server_version?: string;
    services?: ReportItems;
    ssh?: ReportSSH;
    /** Values: values of environment variables are in it. */
    values: boolean;
}

export interface HostReportContents {
    /** CanSeeValues: the caller may put values of environment variables in. */
    can_see_values: boolean;
    online: boolean;
    sections: ReportSection[];
}

export interface HostReportRow {
    /** CanDelete: the caller made it or may manage hosts. */
    can_delete: boolean;
    /** Commands and Values: they were asked for. */
    commands: boolean;
    created_at_ms: number;
    created_by: string;
    created_by_name: string;
    host_id: string;
    id: string;
    /** SectionIDs are their identifiers, for other languages. */
    section_ids: string[];
    /** Sections are the titles of those with data. */
    sections: string[];
    /** SizeBytes is what it takes in the database. */
    size_bytes: number;
    values: boolean;
}

export interface HostReportsPage {
    next_cursor?: string;
    reports: HostReportRow[];
    /** RetentionDays is how long reports are kept; 0 is forever. */
    retention_days: number;
    total: number;
}

export interface HostResponse {
    agent_id?: string;
    approval_decided_at?: string;
    approval_decided_by?: string;
    approval_reason?: string;
    /** A new host is pending unless its enrollment token approves by itself. */
    approval_status: "pending" | "approved" | "rejected" | (string & {});
    arch?: string;
    /**
     * Archive metadata. Only ever set on rows from the archived
     * listing — the fleet list filters archived hosts out — so the
     * UI can treat a present archived_at as "this is an archived
     * row" without a second flag.
     */
    archived_at?: string;
    archived_by?: string;
    archived_reason?: string;
    bios_vendor?: string;
    bios_version?: string;
    boot_time_unix?: number;
    build_commit?: string;
    build_date?: string;
    build_version?: string;
    chassis_type?: string;
    conflict_field?: "machine_id" | "fingerprint" | "hardware_id" | "serial_number" | (string & {});
    /**
     * Identity conflict: set on a host whose agent reported the machine
     * id, fingerprint, hardware ID or serial number (conflict_field) of
     * another host (conflict_host_id) bound to a different agent. Approve makes it a
     * new host; POST .../replace lets it take that host over. A host
     * that is approved already has it only while the other is offline.
     */
    conflict_host_id?: string;
    cpu_model?: string;
    current_user?: string;
    /**
     * DuplicateAgent: two running agents share this host's identity (started
     * twice, or a copied data directory) and have kept cutting each other's
     * link in the last minutes. Single host only, not in the list.
     */
    duplicate_agent?: boolean;
    /**
     * The address that the link of the agent comes from, which can be that of
     * another host or a proxy. public_ipv4 and public_ipv6 are the host's own.
     */
    egress_ip?: string;
    egress_ip_info?: Info;
    fingerprint: string;
    fingerprint_fallback: boolean;
    first_seen_at: string;
    /**
     * ForwardsPorts: the agent is new enough for port forwarding and was
     * not started with --no-forwarding.
     */
    forwards_ports: boolean;
    gpu_summary?: string;
    hostname?: string;
    id: string;
    kernel_version?: string;
    last_seen_at: string;
    /**
     * LatencyMS is the round trip between the server and the agent, in
     * milliseconds, measured on the link with every heartbeat. Absent
     * while the host is offline or not measured yet. In the list it is at
     * most about two minutes old.
     */
    latency_ms?: number;
    /**
     * LookOnly: the agent advertised that the host is set to look only
     * (docs/design/look-only.md), so it answers what looks and refuses all
     * that runs, writes, connects or installs. The web UI shows this and
     * leaves the host out of what it would refuse; the agent refuses
     * regardless of what the server knows.
     */
    look_only: boolean;
    /**
     * Machine is what tells the machine that the host runs on. Single host
     * only, not in the list.
     */
    machine?: HostMachineView;
    machine_id?: string;
    /**
     * MachineIDHolder is the host that has the machine id which the agent of
     * this one reported. Then machine_id is absent here.
     */
    machine_id_holder?: string;
    machine_type?: string;
    mem_total_bytes?: number;
    num_cpu?: number;
    /**
     * Online: approved, seen within hostOnlineWindow and with a link of
     * its agent open (operations.HostOnline), when the
     * response was made.
     * Clients use it rather than recomputing from LastSeenAt, which a
     * 304 from the list endpoint can leave stale while the host stays
     * online.
     */
    online: boolean;
    os?: string;
    platform?: string;
    platform_family?: string;
    platform_version?: string;
    /**
     * Preparing is there while the host gets its plugins, or lacks some that
     * could not be installed. Absent while the host is offline.
     */
    preparing?: HostPreparing;
    primary_alias?: string;
    primary_ip?: string;
    primary_ip_info?: Info;
    primary_mac?: string;
    product_name?: string;
    product_vendor?: string;
    project_id: string;
    protocol_version?: number;
    /**
     * All public addresses with how they were found; the first of a family is
     * the one above. Absent for agents from before v2.8.
     */
    public_addresses?: HostPublicAddress[];
    /** legacy single-family field */
    public_ip?: string;
    public_ip_info?: Info;
    public_ipv4?: string;
    public_ipv4_info?: Info;
    public_ipv6?: string;
    public_ipv6_info?: Info;
    security_scanned_at_unix?: number;
    /**
     * Security scan summary, populated only on the List endpoint
     * (single batched query) so HostCard renders the indicator
     * without an N+1 fan-out. Absent (nil pointer) = host has never
     * been scanned; UI distinguishes that from "scanned, all clean"
     * (counts present, all zero).
     */
    security_severity_counts?: SeverityCounts;
    /**
     * ServesSSH: the agent is new enough for ssh, scp and the like. Its
     * terminals plugin has to be there too.
     */
    serves_ssh: boolean;
    /** Tags are the host's tags, ordered by key (list only). */
    tags?: HostTagView[];
    /**
     * TakesFiles: a file can be sent to it with others (files_send): it runs
     * Linux, and the agent is new enough.
     */
    takes_files: boolean;
    timezone?: string;
    /**
     * Usage is what the host used in the last minute recorded (#553), as
     * old as LatencyMS in the list. Absent while the host is offline or
     * its usage is not recorded.
     */
    usage?: HostUsageNow;
    /**
     * Waiting: it has not connected again since the server stopped, and still
     * may. A minute after the first host is back it is offline.
     */
    waiting?: boolean;
}

export interface HostSSHAudit {
    accounts: Account[];
    authorized_keys: number;
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    config?: Config;
    cut?: InventoryCut;
    errors?: string[];
    findings?: InventoryFinding[];
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    masked_values?: number;
    missing_users?: string[];
    missing_users_total?: number;
    next_cursor?: string;
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    project_id: string;
    redaction: Redaction;
    updated_at_unix?: number;
    users_total: number;
    values_hidden_by_mcp?: boolean;
    warnings?: SshauditWarning[];
}

export interface HostSSHKeys {
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    host_id: string;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    keys: SSHKeyView[];
    masked_values?: number;
    next_cursor?: string;
    redaction: Redaction;
    values_hidden_by_mcp?: boolean;
}

export interface HostSummary {
    /** Approved = Online + Waiting + Offline. */
    approved: number;
    offline: number;
    online: number;
    pending: number;
    /**
     * PendingHosts names the first hosts waiting for approval, oldest
     * first.
     */
    pending_hosts: StorageHostRef[];
    /** RecentlyOffline are the Offline ones seen since RecentAfter. */
    recently_offline: number;
    /** RecentlyOfflineDays is HostRecentlyOfflineDays. */
    recently_offline_days: number;
    /**
     * RecentlyOfflineHosts names the first of them, the longest away
     * first.
     */
    recently_offline_hosts: StorageHostRef[];
    /** Waiting have not connected again since the server stopped, and still may. */
    waiting: number;
}

export interface HostTagView {
    created_at_unix?: number;
    created_by?: string;
    key: string;
    value?: string;
}

export interface HostTemplate {
    text: string;
    title: string;
}

export interface HostTimeline {
    /**
     * Ahead counts events later than the timeline shows, as a host writes
     * them whose clock is ahead. AheadFromUnix is where they begin.
     */
    ahead?: number;
    ahead_from_unix?: number;
    cut?: InventoryCut;
    events: TimelineRow[];
    host_id: string;
    masked_values?: number;
    names_hidden?: boolean;
    next_cursor?: string;
    redaction: Redaction;
    /** SinceUnix is the start of the range that was read, if it has one. */
    since_unix?: number;
    sources: TimelineSource[];
    /**
     * UndatedUntilUnix: commands that have no time and were first seen then or
     * before are left out. They came with the first collection.
     */
    undated_until_unix?: number;
    values_hidden_by_mcp?: boolean;
}

export interface HostUsageNow {
    at: number;
    cpu?: number;
    disk?: number;
    disk_mount?: string;
    memory?: number;
}

export interface HostVulnerabilityCheck {
    compared_unix?: number;
    /** ListUnix is when the packages were last read from the host. */
    list_unix?: number;
    /** Packages are installed, of which Unknown could not be compared. */
    packages: number;
    state: "compared" | "old_plugin" | "no_data" | "not_loaded" | "off" | "never" | (string & {});
    unknown: number;
}

export interface HostWorkItem {
    /**
     * Automatic: a schedule or a new host began the task, not a person. The user
     * is then the one who set it up.
     */
    automatic: boolean;
    /**
     * DetachedAtMs is since when a terminal goes on without a browser; absent
     * while one shows it.
     */
    detached_at_ms?: number;
    host_id: string;
    /** HostUser is as whom it is done on the host; absent for the agent's user. */
    host_user?: string;
    /** ID tells the entries apart. */
    id: string;
    kind: "terminal" | "shared_terminal" | "desktop" | "shared_desktop" | "download" | "upload" | "command" | "ssh" | "tunnel" | "task" | (string & {});
    mine: boolean;
    started_at_ms: number;
    /** TaskID is there only for who may open the task. */
    task_id?: string;
    /** TaskKind is what a task does. */
    task_kind?: "exec" | "connect_check" | "agent_upgrade" | "plugin_install" | "plugin_upgrade" | "package_check" | "package_install" | "ssh_key_add" | "ssh_key_remove" | "ssh_key_restore" | "file_send" | "file_restore" | "file_delete" | "file_trash" | "host_report" | "security_scan" | "config_audit" | "inventory_read" | "service_action" | "container_action" | (string & {});
    user_id: string;
    /** Username is empty for a user that was deleted. */
    username: string;
}

export interface HostWorkList {
    /** Truncated: there is more than the list has. */
    truncated: boolean;
    work: HostWorkItem[];
}

export interface HostauditWarning {
    code: string;
    line?: number;
    message: string;
    path: string;
}

export interface HostsByTagResult {
    host_ids: string[];
}

export interface InBothLanguages {
    en: string;
    zh: string;
}

export interface IncompatibleJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    missing: string[];
    plugin_id: string;
    version: string;
}

export interface IncompatibleVerdict {
    code: string;
    missing?: string[];
    reason: string;
}

export interface Info {
    city?: string;
    country?: string;
    /** CountryCode is the ISO 3166 code; older datasets have none. */
    country_code?: string;
    ip: string;
    is_loopback?: boolean;
    is_private?: boolean;
    isp?: string;
    province?: string;
    /** 4 or 6; 0 when unparseable */
    version?: number;
}

export interface InspectRequest {
    manifest_b64: string;
    /** raw minisign .pub file contents */
    publisher_pubkey?: string;
}

export interface InspectResponse {
    arch_targets?: string[];
    author: string;
    capabilities: CapabilityScope[];
    description: string;
    entry: string;
    /** Set when the manifest's key id does not name the public key. */
    key_id_error?: string;
    manifest_key_id: string;
    name: string;
    /**
     * OSTargets and ArchTargets are the systems it is for, as Go names them
     * (linux, amd64). Absent: it does not say.
     */
    os_targets?: string[];
    plugin_id: string;
    publisher_key_id?: string;
    /**
     * PublisherStatus is how the server would classify the public key
     * in an install of this plugin (#475): system, trusted,
     * marketplace or unknown. Absent without a usable key.
     */
    publisher_status?: "system" | "trusted" | "marketplace" | "unknown" | (string & {});
    requires_features?: string[];
    /**
     * SecretFields are JSON pointers of the settings that take a secret of the
     * project: the plugin can read the value of each that it is given.
     */
    secret_fields?: string[];
    sig_file: string;
    /** Translations are by language code, such as zh. */
    translations?: Record<string, ManifestText>;
    version: string;
    /** WithdrawnReason is set if the plugin index withdrew the version. */
    withdrawn_reason?: string;
}

export interface InspectionCheck {
    check: "ssh_logins" | "ssh_keys" | "ssh_server" | "sudo" | "persistence" | "containers" | "credential_files" | "exposed_services" | "certificates" | "allowed_ports" | "disk" | "hardware" | "updates" | "package_sources" | "changed_files" | (string & {});
    /** MaxAgeHours: older data says nothing. */
    max_age_hours?: number;
    /** Percent at which a disk is too full. */
    percent?: number;
    /** Ports that may be reachable: 22, 8000-8100 or 53/udp. */
    ports?: string[];
    /** Severity from which on a finding fails; those below are a warning. */
    severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface InspectionFields {
    checks?: InspectionCheck[];
    name?: string;
    only_new_failures?: boolean;
    /** Schedule is {} to run it only by hand. */
    schedule?: Schedule;
    scope?: AlertScope;
}

export interface InspectionFinding {
    id: string;
    severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    title: string;
    /**
     * TitleText is the title by code, for a finding that the inspection made
     * itself and whose title is a sentence.
     */
    title_text?: Sentence[];
}

export interface InspectionResultView {
    change?: "newly_failed" | "still_failing" | "fixed" | "no_longer_known" | "first" | (string & {});
    check: "ssh_logins" | "ssh_keys" | "ssh_server" | "sudo" | "persistence" | "containers" | "credential_files" | "exposed_services" | "certificates" | "allowed_ports" | "disk" | "hardware" | "updates" | "package_sources" | "changed_files" | (string & {});
    /**
     * CollectedAtMs is when the data was collected; absent when it never
     * was.
     */
    collected_at_ms?: number;
    /** Findings are the first of FindingsTotal, the worst first. */
    findings: InspectionFinding[];
    findings_total: number;
    host_id: string;
    /** Hostname is what the host was called then. */
    hostname: string;
    /**
     * Previous is the result of the run before; absent when that had not
     * this check or host.
     */
    previous?: "passed" | "failed" | "warning" | "unknown" | "not_applicable" | (string & {});
    /** Reason says why it is not known, or why there may be more. */
    reason?: string;
    /** ReasonText is reason by code, for the web UI in other languages. */
    reason_text?: Sentence[];
    result: "passed" | "failed" | "warning" | "unknown" | "not_applicable" | (string & {});
}

export interface InspectionResultsPage {
    hidden_checks: number;
    next_cursor?: string;
    results: InspectionResultView[];
}

export interface InspectionRunCheck {
    check: "ssh_logins" | "ssh_keys" | "ssh_server" | "sudo" | "persistence" | "containers" | "credential_files" | "exposed_services" | "certificates" | "allowed_ports" | "disk" | "hardware" | "updates" | "package_sources" | "changed_files" | (string & {});
    /** Counts is absent while the run is not finished. */
    counts?: InspectionRunCounts;
    /** MaxAgeHours: older data says nothing. */
    max_age_hours?: number;
    /** Percent at which a disk is too full. */
    percent?: number;
    /** Ports that may be reachable: 22, 8000-8100 or 53/udp. */
    ports?: string[];
    /** Severity from which on a finding fails; those below are a warning. */
    severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
}

export interface InspectionRunCounts {
    failed: number;
    fixed: number;
    newly_failed: number;
    not_applicable: number;
    passed: number;
    unknown: number;
    warning: number;
}

export interface InspectionRunDetail {
    /** Their counts are absent while it runs. */
    checks: InspectionRunCheck[];
    error?: string;
    finished_at_ms?: number;
    /** GoneChecks were in the run before. */
    gone_checks?: ("ssh_logins" | "ssh_keys" | "ssh_server" | "sudo" | "persistence" | "containers" | "credential_files" | "exposed_services" | "certificates" | "allowed_ports" | "disk" | "hardware" | "updates" | "package_sources" | "changed_files" | (string & {}))[];
    /**
     * GoneHosts are the first names of the GoneHostsTotal hosts that were in
     * the run before.
     */
    gone_hosts?: string[];
    gone_hosts_total?: number;
    /**
     * HiddenChecks are left out, because the caller may not read what they
     * judge.
     */
    hidden_checks: number;
    /** Hosts it has looked at, so far while it runs. */
    hosts: number;
    /**
     * HostsFailed have at least one check that failed. Absent while it
     * runs, and when some checks are hidden.
     */
    hosts_failed?: number;
    id: string;
    inspection_id: string;
    /** Name, Checks and Scope are the inspection's as they were. */
    name: string;
    /** PreviousRunID is the run it is compared with, absent without one. */
    previous_run_id?: string;
    previous_started_at_ms?: number;
    scope: AlertScope;
    started_at_ms: number;
    /** StartedBy is absent when the schedule did. */
    started_by?: string;
    started_by_name?: string;
    /**
     * State is failed when the run was given up; Error then says why, and
     * only some of the hosts have results.
     */
    state: "running" | "finished" | "failed" | (string & {});
}

export interface InspectionRunView {
    /** Their counts are absent while it runs. */
    checks: InspectionRunCheck[];
    error?: string;
    finished_at_ms?: number;
    /**
     * HiddenChecks are left out, because the caller may not read what they
     * judge.
     */
    hidden_checks: number;
    /** Hosts it has looked at, so far while it runs. */
    hosts: number;
    /**
     * HostsFailed have at least one check that failed. Absent while it
     * runs, and when some checks are hidden.
     */
    hosts_failed?: number;
    id: string;
    inspection_id: string;
    /** Name, Checks and Scope are the inspection's as they were. */
    name: string;
    /** PreviousRunID is the run it is compared with, absent without one. */
    previous_run_id?: string;
    scope: AlertScope;
    started_at_ms: number;
    /** StartedBy is absent when the schedule did. */
    started_by?: string;
    started_by_name?: string;
    /**
     * State is failed when the run was given up; Error then says why, and
     * only some of the hosts have results.
     */
    state: "running" | "finished" | "failed" | (string & {});
}

export interface InspectionRunsPage {
    next_cursor?: string;
    runs: InspectionRunView[];
}

export interface InspectionView {
    checks: InspectionCheck[];
    created_at_ms: number;
    id: string;
    /** LastRun is absent before the first. */
    last_run?: InspectionRunView;
    name: string;
    next_run_at_ms?: number;
    /**
     * OnlyNewFailures: channels hear only of runs in which something fails
     * that did not fail before.
     */
    only_new_failures: boolean;
    project_id: string;
    /** Schedule and NextRunAtMs are absent when it runs only by hand. */
    schedule?: Schedule;
    scope: AlertScope;
    updated_at_ms: number;
    updated_by?: string;
    updated_by_name?: string;
}

export interface InspectionsPage {
    inspections: InspectionView[];
    next_cursor?: string;
}

export interface InstallDownloadEvent {
    at: string;
    client_ip: string;
    client_ua: string;
    download_id: string;
    error_detail: string;
    id: number;
    outcome: string;
    pat_token_id: string;
}

export interface InstallListItem {
    auto_approve: boolean;
    consumed_at?: string;
    consumed_ip?: string;
    consumed_pat_id?: string;
    download_id: string;
    expires_at: string;
    issued_at: string;
    issued_by_user: string;
    max_uses: number;
    pat_binding_machine_id?: string;
    pat_description?: string;
    pat_max_uses: number;
    pat_ttl_seconds: number;
    plugin_specs?: PluginSpec[];
    project_id: string;
    revoked: boolean;
    revoked_at?: string;
    server_endpoint: string;
    status: "active" | "pending" | "consumed" | "expired" | "revoked" | (string & {});
    target_arch?: string;
    target_os?: string;
    uses: number;
}

export interface InstallMarketplaceRequest {
    /**
     * Async answers 202 with a stored bulk task instead of the outcome, once
     * the host and the approval allow it.
     */
    async?: boolean;
    /**
     * BuildSHA256 is the build_sha256 of the version as it was shown. If the
     * marketplace now gives other files, the answer is 409 build_changed.
     */
    build_sha256?: string;
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    granted_capabilities?: CapabilityID[];
    plugin_id: string;
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    version: string;
}

export interface InstallPlatform {
    arch: string;
    os: string;
}

export interface InstallPlatformsResponse {
    channel: string;
    /**
     * Limited says why only the agents of the server's image are listed:
     * the release with the others could not be read.
     */
    limited?: string;
    platforms: InstallPlatform[];
    /** Empty when no release was published yet. */
    version: string;
}

export interface InstallProgress {
    bytes_done?: number;
    bytes_total?: number;
    error_code?: string;
    error_message?: string;
    phase: string;
}

export interface InstallProgressJSON {
    bytes_done?: number;
    bytes_total?: number;
    error_code?: string;
    error_message?: string;
    phase: string;
}

export interface InstallRequest {
    /**
     * Async answers 202 with a stored bulk task instead of the outcome, once
     * the host and the approval allow it.
     */
    async?: boolean;
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    granted_capabilities?: CapabilityID[];
    manifest_b64: string;
    plugin_id: string;
    /** raw minisign .pub file contents */
    publisher_pubkey: string;
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    signature_b64: string;
    version: string;
    wasm_b64: string;
}

export interface InstallResponse {
    plugin_id: string;
    progress: InstallProgressJSON[];
    /** "installed" | "failed" | "in_progress" */
    status: "installed" | "failed" | "in_progress" | (string & {});
    version: string;
}

export interface InstallSystemRequest {
    /**
     * Async answers 202 with a stored bulk task instead of the outcome, once
     * the host and the approval allow it.
     */
    async?: boolean;
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    granted_capabilities?: CapabilityID[];
    plugin_id: string;
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    version: string;
}

export interface InstallThroughHost {
    /** host:port, to be reached from the new host */
    address: string;
    command: string;
    host_id: string;
    hostname: string;
}

export interface InstallTrustResponse {
    server_key: string;
    tls_ca_pem?: string;
}

export interface InstalledPlugin {
    author: string;
    /**
     * DeclaredScopes is the installed manifest's requested families
     * with their declared scope; absent from agents built before #475,
     * for which an upgrade's scope change is unknown.
     */
    declared_scopes?: CapabilityScope[];
    /**
     * Description and Translations (by language code, such as zh) are only of
     * plugins by others; absent from agents before 2.10.0.
     */
    description?: string;
    enabled: boolean;
    granted_capabilities: string[];
    id: string;
    install_unix: number;
    /** Methods are those of the manifest; absent from older agents. */
    methods?: string[];
    name: string;
    publisher_key_id: string;
    /**
     * PublisherStatus is system, trusted, marketplace (the index lists
     * the plugin with this key) or unknown.
     */
    publisher_status: "system" | "trusted" | "marketplace" | "unknown" | (string & {});
    /** SettingsNeed is why the plugin does not get the settings that are saved. */
    settings_need?: "secret_gone" | "plugin_changed" | (string & {});
    source_url?: string;
    /** TakesSettings: the plugin has settings that can be saved for the host. */
    takes_settings?: boolean;
    translations?: Record<string, ManifestText>;
    version: string;
    /** WithdrawnReason is set if the plugin index withdrew the version. */
    withdrawn_reason?: string;
}

export interface InvalidKeys {
    count: number;
    file: string;
    last_line: number;
    line: number;
    reason: string;
}

export interface InventoryChangeView {
    /**
     * AfterAtUnix is the collection before: it happened between the two.
     * Absent: the item may be older, it could not be read before.
     */
    after_at_unix?: number;
    change: "added" | "removed" | "changed" | "many" | (string & {});
    /**
     * Fields differ; for an item that was added or removed they are what it
     * had.
     */
    fields: ChangeDetail[];
    host_id: string;
    /** HostTimeUnix is when the host says the file was changed. */
    host_time_unix?: number;
    hostname: string;
    id: string;
    item: string;
    kind: "autostart" | "containers" | "credential_files" | "developer_tools" | "environment" | "git_repositories" | "hardware" | "network_security" | "package_audit" | "ssh_audit" | (string & {});
    place?: string;
    /** SeenAtUnix is when it was collected. */
    seen_at_unix: number;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    title: string;
    user?: string;
}

export interface InventoryChanges {
    changes: InventoryChangeView[];
    cut?: InventoryCut;
    masked_values?: number;
    next_cursor?: string;
    redaction: Redaction;
    values_hidden_by_mcp?: boolean;
}

export interface InventoryCut {
    /** Rows left out, by list. */
    rows?: Record<string, number>;
    /** Values cut; each ends in "...[cut]". */
    values?: number;
}

export interface InventoryFinding {
    check_id: string;
    confidence: "high" | "medium" | "low" | (string & {});
    description: string;
    evidence: string;
    remediation: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    title: string;
}

export interface InventoryKindStatus {
    /**
     * AutoCollect: the policy allows connect-time and scheduled
     * collection of this kind.
     */
    auto_collect: boolean;
    /**
     * CollectorMissing: the last attempt found the collector missing or
     * disabled on the agent, e.g. on an OS it does not support.
     */
    collector_missing?: boolean;
    consecutive_failures: number;
    /**
     * HeldBack is set when the server does not install the collector
     * on this agent because the agent is too old to run it (#463).
     */
    held_back?: PluginHold;
    /**
     * IntervalSeconds is how often this kind is collected on a
     * schedule, now: a suspicious login makes some kinds hourly for a
     * day. 0 when it is not.
     */
    interval_seconds: number;
    kind: "environment" | "command_history" | "ssh_audit" | "auth_events" | "autostart" | "containers" | "credential_files" | "network_security" | "package_audit" | "hardware" | "developer_tools" | "git_repositories" | "file_integrity" | "neighbours" | "services" | "backups" | "vulnerabilities" | (string & {});
    last_attempt_unix: number;
    last_error?: string;
    last_success_unix: number;
    last_trigger?: "connect" | "manual" | "schedule" | "alert" | (string & {});
    /**
     * LookOnly: the host is set to look only and does not provide this kind,
     * so what is stored is no longer updated.
     */
    look_only?: boolean;
    /**
     * MissingPermissions are the capabilities that the plugin asks for and
     * was not granted on this host. It reads nothing there and does not
     * always say so, so what was collected is not complete.
     */
    missing_permissions?: string[];
    /**
     * NextRunUnix is when the scheduler next collects this kind while
     * the host stays online; 0 when it is not scheduled (scheduling
     * off, kind off by policy, collector held back, no backup check applies, comparison with known
     * vulnerabilities turned off).
     */
    next_run_unix: number;
    /** PluginID is the system plugin that collects this kind. */
    plugin_id: string;
    /** ReadingSinceUnix: somebody asked to collect it now, and it is not done. */
    reading_since_unix?: number;
    /**
     * WaitingTaskID: all places of the server are taken, and it waits for one
     * since then, as this task.
     */
    waiting_task_id?: string;
    /**
     * Warnings: what the last successful collection could not cover,
     * e.g. a home whose history it was denied (#512).
     */
    warnings?: string[];
}

export interface InventoryListener {
    address: string;
    client_port?: boolean;
    exposure: "loopback" | "any" | "address" | (string & {});
    family: "ipv4" | "ipv6" | (string & {});
    owners: ListenerOwner[];
    port: number;
    /** Processes is how many have the socket, 0 when none was found. */
    processes: number;
    protocol: "tcp" | "udp" | (string & {});
    /** User made the socket; known even when no process was found. */
    user?: string;
}

export interface InventoryPolicyView {
    /**
     * Collect: whether each inventory kind is collected automatically
     * (#461), keyed by kind.
     */
    collect: Record<string, boolean>;
    /**
     * CollectEnv / CollectHistory repeat Collect["environment"] /
     * Collect["command_history"] for older clients.
     */
    collect_env: boolean;
    collect_history: boolean;
    default_redact_patterns: string[];
    host_id?: string;
    /**
     * No policy of its own at this level: the project's or the default
     * applies.
     */
    inherited: boolean;
    /**
     * Mode and RedactPatterns are the policy in effect at this level:
     * the row's own, or (Inherited) the project's or the default.
     */
    mode: "full" | "masked" | "disabled" | (string & {});
    project_id: string;
    redact_patterns: string[];
    updated_at_unix?: number;
    updated_by?: string;
}

export interface InventoryStatusResult {
    /** Actions are what is being done to containers and services now. */
    actions: Acting[];
    host_id: string;
    kinds: InventoryKindStatus[];
    online: boolean;
    policy_mode: "full" | "masked" | "disabled" | (string & {});
    /** Reads are the readings that only a person starts and that were made here. */
    reads: ReadStatus[];
    /**
     * ScheduleIntervalSeconds is the scheduled collection interval of
     * the environment and command history; 0 when scheduled collection
     * is off. IntervalSeconds of a kind is that kind's own.
     */
    schedule_interval_seconds: number;
}

export interface IssueAccountPATRequest {
    description?: string;
    /** MCP marks a token made for an AI agent. */
    mcp?: boolean;
    name: string;
    scopes?: string[];
    ttl_seconds?: number;
}

export interface IssueAccountPATResponse {
    /** Addresses is where it may be used from; absent for anywhere. */
    addresses?: string[];
    /**
     * AllProjects: it works in every project of its owner; else only in
     * Projects, by their slugs.
     */
    all_projects: boolean;
    created_at: string;
    expires_at: string;
    name: string;
    /** OldSecret is there after a new secret, while the one before works, too. */
    old_secret?: OldSecretJSON;
    projects?: string[];
    scopes: string[];
    /** pat_<id>.<secret> */
    token: string;
    token_id: string;
}

export interface IssueCLICodeRequest {
    /** Name is that of the token, for example "platypus-cli on laptop". */
    name: string;
    scopes?: string[];
    ttl_seconds?: number;
}

export interface IssueCLICodeResponse {
    code: string;
    expires_at: string;
}

export interface IssueEnrollmentTokenRequest {
    binding_host_alias?: string;
    binding_machine_id?: string;
    description?: string;
    max_uses?: number;
    ttl_seconds?: number;
}

export interface IssueEnrollmentTokenResponse {
    description?: string;
    expires_at: string | null;
    issued_at: string;
    max_uses: number | null;
    /** plt_<id>.<secret> */
    token: string;
    token_id: string;
}

export interface IssueInstallRequest {
    /**
     * AutoApprove pre-authorizes the host that redeems this install
     * link — the host enrolls straight to `approved` without a
     * human-in-the-loop step. Used for automation flows. Default
     * false so the safer behaviour (admin reviews) wins by default.
     */
    auto_approve?: boolean;
    max_uses?: number;
    pat_binding_machine_id?: string;
    pat_description?: string;
    pat_max_uses?: number;
    pat_ttl_seconds?: number;
    /**
     * PluginSpecs is the operator-chosen baseline. Each entry
     * carries plugin_id + version + granted_capabilities +
     * config_overrides + schema_version; the install bundle
     * passes this through unchanged so the agent's reconciler can
     * install each plugin with the operator's full deployment
     * intent on first boot. Empty = the agent boots with the default
     * bundled system plugins (platform-filtered).
     */
    plugin_specs?: PluginSpec[];
    server_endpoint: string;
    target_arch?: string;
    target_os?: string;
    ttl_seconds?: number;
}

export interface IssueInstallResponse {
    /**
     * BundleCommands and BundleCommandsStrict mirror install_commands
     * but start platypus-agent with what they fetch. Used when the operator picks the
     * "offline bundle" tab. Same single-use install token —
     * consuming the script form burns it just like consuming the
     * bundle form does.
     */
    bundle_commands: Record<string, string>;
    bundle_commands_strict: Record<string, string>;
    /**
     * BundleURL is the alternative single-string bootstrap form.
     * `curl -fsSL <bundle_url>` returns a `pinst_<base64>` token the
     * operator pastes straight into `platypus-agent`. Use when the
     * target machine can't pipe to a shell or when the operator
     * wants to inspect the bundle before running it. Same install
     * token underneath — choosing the script path or the bundle
     * path consumes it identically.
     */
    bundle_url: string;
    /**
     * CarriesServerCA is whether the strict commands carry the server's own CA.
     * It is true for "carried_ca", and also for "unknown" when the server could
     * not reach the address to check but has a CA of its own: the command then
     * carries it so a new host still trusts the server, which the page says so a
     * host behind a public-certificate proxy knows the download may fail there.
     */
    carries_server_ca: boolean;
    /**
     * Certificate is how the server saw the certificate at the address in the
     * commands. "carried_ca": it is the server's own, so the commands carry the
     * server's CA. "unknown": it does not reach that address itself, or it is
     * none of its own.
     */
    certificate: "trusted" | "untrusted" | "wrong_name" | "expired" | "unknown" | "carried_ca" | (string & {});
    download_id: string;
    /** dl_<id>.<secret> */
    download_token: string;
    expires_at: string;
    /**
     * InstallCommand is the command of the system's default downloader, with
     * or without the check as SkipTLSVerify says.
     */
    install_command: string;
    /**
     * InstallCommands is keyed by downloader name (curl / wget /
     * python3 / php / ruby on unix; powershell / pwsh on windows) and
     * does not check the certificate.
     */
    install_commands: Record<string, string>;
    /**
     * InstallCommandsStrict is the same map with the check of the
     * certificate.
     */
    install_commands_strict: Record<string, string>;
    max_uses: number;
    server_endpoint: string;
    /**
     * SkipTLSVerify is whether to use the commands that do not check the
     * certificate: only where the check would fail.
     */
    skip_tls_verify: boolean;
    target_arch?: string;
    target_os?: string;
    /**
     * ThroughExpiresAt is when the link expires, an hour after it was made at
     * the latest.
     */
    through_expires_at?: string;
    /**
     * ThroughHosts are for a host that does not reach the server itself:
     * one command for each address of a host that carries others. Empty
     * where that is off, and for Windows.
     */
    through_hosts?: InstallThroughHost[];
    uses: number;
}

export interface IssueTerminalCodeRequest {
    /** Name is that of the command line, for example "platypus-cli on laptop". */
    name: string;
}

export interface IssuedCertItem {
    active: boolean;
    agent_id?: string;
    cert_pem: string;
    issued_at: string;
    issued_by_user?: string;
    issued_reason: string;
    not_after: string;
    not_before: string;
    project_id: string;
    pubkey_pem: string;
    revoked_at?: string;
    revoked_reason?: string;
    serial: number;
}

export interface JoinKey {
    created_at: string;
    /** user id */
    created_by_user: string;
    description?: string;
    /** none: no end */
    expires_at?: string;
    hosts: string[];
    includes_server: boolean;
    key_id: string;
    /** none: no limit */
    max_uses?: number;
    networks: string[];
    revoked_at?: string;
    /** Where new hosts connect to. IncludesServer: the key has it too. */
    server_endpoint: string;
    /** pending: it can be used */
    status: "pending" | "consumed" | "expired" | "revoked" | (string & {});
    tags: JoinKeyTag[];
    uses: number;
}

export interface JoinKeyTag {
    key: string;
    value?: string;
}

export interface JoinPolicy {
    enabled: boolean;
    /**
     * Search: the project's hosts carry others, so a new host finds them in its
     * network. Without it a key needs the server's address.
     */
    search: boolean;
}

export interface JoinPolicyRequest {
    enabled: boolean;
}

export interface JoinedByLink {
    /** MadeBy is empty when that user was deleted. */
    made_by: string;
}

export interface KeptTerminal {
    container?: string;
    /** ContainerID and Container are absent for a shell on the host itself. */
    container_id?: string;
    /** DetachedAtMs is since when no browser has it; absent while one does. */
    detached_at_ms?: number;
    host: string;
    host_id: string;
    host_user?: string;
    id: string;
    /** Mine: this sign-in had it last, so the terminal ends when that does. */
    mine: boolean;
    project_id: string;
    /** Shell is the one that started; empty for a moment before. */
    shell: string;
    started_at_ms: number;
    /** Title is what a program gave the window; absent without one. */
    title?: string;
}

export interface KeptTerminals {
    terminals: KeptTerminal[];
}

export interface Key {
    all_repositories: boolean;
    created_unix?: number;
    /** Error says why it could not be read; then there is no fingerprint. */
    error?: string;
    fingerprint?: string;
    manager: string;
    name?: string;
    path?: string;
}

export interface KeySource {
    keyword: string;
    match: string[] | null;
    value: string;
}

export interface KnownHosts {
    gid?: number;
    hashed: number;
    mode: number;
    path: string;
    sha256?: string;
    size?: number;
    total: number;
    truncated: boolean;
    uid?: number;
}

export interface LeakResponse {
    auditor_id: string;
    category: string;
    description: string;
    /** Only in lists across hosts. */
    host_id?: string;
    id: string;
    leak_id: string;
    location: string;
    /** already redacted on the agent */
    match: string;
    pattern: string;
    references?: string[];
    remediation: string;
    risk: "high" | "medium" | "low" | "info" | (string & {});
    scanned_at_unix?: number;
    title: string;
}

export interface Line {
    new?: number;
    /** Old and New are its number in each version, 0 where it is not. */
    old?: number;
    /**
     * Op is "+" for a line that is only in the later version, "-" for one that
     * is only in the earlier, " " for one in both and "@" for a gap.
     */
    op: "+" | "-" | " " | "@" | (string & {});
    text: string;
}

export interface LinkAccountRequest {
    password: string;
    secret: string;
    username: string;
}

export interface LinkBackupRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
}

export interface LinkPasswordRequest {
    password: string;
    secret: string;
}

export interface LinkPurpose {
    expires_at: string;
    kind: "invitation" | "password" | (string & {});
    /** MadeBy is empty when that user was deleted. */
    made_by: string;
    projects: UserProject[];
    role?: string;
    /** Username is the user who gets a new password. */
    username?: string;
}

export interface LinkRequest {
    secret: string;
}

export interface ListActivitiesResponse {
    items: ActivityView[];
    next_cursor?: string;
    total?: number;
    /**
     * TotalCapped is true when more rows match than the server counts
     * (storage.ActivityCountCap); Total is then that cap, a lower bound.
     */
    total_capped?: boolean;
}

export interface ListDirResponseJSON {
    browse: boolean;
    complete: boolean;
    dir_total?: number;
    entries: RestFileEntry[];
    has_more?: boolean;
    next_cursor?: string;
    offset?: number;
    paged: boolean;
    snapshot?: string;
    taken_at?: string;
    too_large?: boolean;
    total?: number;
}

export interface ListenerOwner {
    command?: string;
    command_truncated?: boolean;
    container_id?: string;
    container_name?: string;
    exe?: string;
    name: string;
    pid: number;
    ppid: number;
    unit?: string;
    user: string;
}

export interface LogEntry {
    /** Cut: it was longer. */
    cut?: boolean;
    /** Source is the program, the file or the container. */
    source: string;
    text: string;
    /** Time is by the clock of the host, RFC 3339, or "" when it has none. */
    time?: string;
}

export interface LogSearchBody {
    agent_ids: string[];
    /**
     * Name is a service of the journal (may be empty), the path of a file, or the
     * name of a container.
     */
    name?: string;
    /** Selector is how the hosts were chosen, for the activity log only. */
    selector?: string;
    since: string;
    source: "journal" | "file" | "container" | (string & {});
    text: string;
    until: string;
}

export interface LogSearchEnd {
    entries: number;
    hosts: number;
    /** MaskedValues is how many secrets the inventory policy masked. */
    masked_values: number;
}

export interface LogSearchEvent {
    code?: string;
    error?: string;
    host?: LogSearchHost;
    result?: LogSearchEnd;
}

export interface LogSearchHost {
    agent_id: string;
    /**
     * Code is no_journal, no_file, not_a_file, not_readable, no_container,
     * no_tool, not_reached (the search ended before its turn), host_look_only
     * (the host is set to look only and was not asked), or that of an error.
     */
    code?: string;
    /** Entries are the newest first; those without a time come last. */
    entries: LogEntry[];
    error?: string;
    /** From and Until are what was searched of a partial host, where known. */
    from?: string;
    host_id: string;
    hostname: string;
    /** OwnOnly: the agent may not read the entries of others in the journal. */
    own_only?: boolean;
    /** Skipped: there are files compressed in another way than gzip. */
    skipped?: boolean;
    /**
     * State is done; partial, when Stopped says why not everything was
     * searched; or failed, when Code says why.
     */
    state: "done" | "partial" | "failed" | (string & {});
    /**
     * Stopped is entries or bytes (there are more), read (the files are too
     * large), time or error.
     */
    stopped?: "entries" | "bytes" | "read" | "time" | "error" | (string & {});
    until?: string;
}

export interface LoginRequest {
    /**
     * Code is of the second factor, if the user has one: the six digits of the
     * app, or a recovery code.
     */
    code?: string;
    password: string;
    username: string;
}

export interface LoginResponse {
    /**
     * Confirmation is as in the answer of confirm_identity: whoever has just
     * signed in need not confirm at once who they are.
     */
    confirmation?: string;
    expires_at: string;
    idle_expires_at: string;
    /**
     * MustSetUpSecondFactor: this session can only set up a second factor and
     * sign out.
     */
    must_set_up_second_factor?: boolean;
    /** RecoveryCodesLeft is set after signing in with a recovery code. */
    recovery_codes_left?: number;
    session_token: string;
    token_id: string;
    user?: UserBody;
    /** WrongCodes were given since the last sign-in with a right one. */
    wrong_codes?: number;
}

export interface MachineAddress {
    address: string;
    first_seen_unix: number;
    last_seen_unix: number;
}

export interface MachineHardware {
    /**
     * Why uuid and serial are empty: "container" (the values would be those of
     * the machine below), "no_permission" or "none".
     */
    missing?: string;
    model?: string;
    serial?: string;
    /** SMBIOS UUID, or the IOPlatformUUID of a Mac. */
    uuid?: string;
    /** The vendor and model that the serial number belongs to. */
    vendor?: string;
    /** The agent sees that this is a virtual machine. */
    virtual?: boolean;
}

export interface ManifestText {
    description?: string;
    name?: string;
}

export interface MarkNetworkMachineRequest {
    /** Expected: it is known what the machine is, and it needs no agent. */
    expected: boolean;
    /**
     * Note says what it is, at most 500 bytes. One that is not expected has
     * none.
     */
    note?: string;
}

export interface MarketplaceBuildInfo {
    arch_targets?: string[];
    author: string;
    /**
     * BuildSHA256 names the files read; an install that sends it back
     * installs no others.
     */
    build_sha256: string;
    capabilities: CapabilityScope[];
    description: string;
    entry: string;
    manifest_key_id: string;
    name: string;
    /**
     * OSTargets and ArchTargets are the systems it is for, as Go names them
     * (linux, amd64). Absent: it does not say.
     */
    os_targets?: string[];
    plugin_id: string;
    publisher_key_id?: string;
    requires_features?: string[];
    /**
     * SecretFields are JSON pointers of the settings that take a secret of the
     * project: the plugin can read the value of each that it is given.
     */
    secret_fields?: string[];
    sig_file: string;
    /** Translations are by language code, such as zh. */
    translations?: Record<string, ManifestText>;
    version: string;
}

export interface MatchBlock {
    file: string;
    line: number;
    match: string[] | null;
}

export interface McpInfoResponse {
    /**
     * CAPEM is the certificate a client has to trust besides those of
     * its system; absent when they are enough.
     */
    ca_pem?: string;
    enabled: boolean;
    permissions: McpPermission[];
    /** Presets go from least to most access; each includes the one before. */
    presets: McpPreset[];
    settings: McpSettings;
    /** URL is set when the operator gave the server a --web-url. */
    url?: string;
}

export interface McpPermission {
    description: string;
    /** Held says whether the caller's role includes it in some project. */
    held: boolean;
    on: boolean;
    resource: string;
    /**
     * Setting is the server option its tools need, if any; On says
     * whether that is on.
     */
    setting?: string;
    slug: string;
}

export interface McpPreset {
    id: "look" | "read" | "run" | (string & {});
    scopes: string[];
}

export interface McpSettings {
    actions: boolean;
    exec: boolean;
    secret_values: boolean;
}

export interface MemberResponse {
    /** EndsAt is when the access ends by itself, if it does. */
    ends_at?: string;
    /**
     * HostTags are the tags that a host must all have for the member to see it.
     * Left out for somebody who sees only some hosts themselves.
     */
    host_tags?: string[];
    /** Limited: only some of the project's hosts. */
    limited?: boolean;
    role: string;
    user_id: string;
    username: string;
}

export interface Memory {
    corrected_errors?: number;
    errors_counted?: boolean;
    swap_bytes?: number;
    total_bytes?: number;
    uncorrected_errors?: number;
}

export interface Message {
    age: string;
    database: string;
    features: string[];
    format: number;
    host_systems: string[];
    hosts: string;
    system: string;
    version: string;
}

export interface MetricsValue {
    avg: number;
    max: number;
}

export interface Module {
    name: string;
    /** A withheld value never left the host. */
    parameters?: Parameter[];
    size_bytes?: number;
    taints?: string;
    truncated?: boolean;
    used_by?: string[];
}

export interface MoveAlertMuteEndRequest {
    /** EndsAtMs is at most 30 days after the start. */
    ends_at_ms: number;
}

export interface Neighbour {
    /** Addresses, the last answered first. */
    addresses: Address[];
    /**
     * HostID and HostName are the host with its MAC or, for host_address, with
     * its address.
     */
    host_id?: string;
    host_name?: string;
    interface: string;
    last_seen_unix: number;
    mac: string;
    /**
     * MadeUp: software chose the MAC, not the maker of a card, as virtual
     * machines, containers and phones do. It may have another one tomorrow.
     */
    made_up?: boolean;
    note?: string;
    /**
     * Router: a route of the host goes through it, or it says that it passes
     * packets on.
     */
    router?: boolean;
    /**
     * State is one of storage.MachineStates, or empty for a machine that the
     * project no longer keeps.
     */
    state?: "agent" | "expected" | "on_server" | "router" | "host_address" | "no_agent" | (string & {});
}

export interface NetworkInterface {
    addrs?: string[];
    flags?: string;
    is_loopback?: boolean;
    is_up?: boolean;
    mac?: string;
    mtu?: number;
    name?: string;
    /**
     * Others on the network can see it: a card, something on top of one (a
     * bridge, bond or VLAN), or what the default route goes through. Not the
     * bridges and pairs that only connect containers inside the host.
     */
    outside?: boolean;
}

export interface NetworkMachine {
    /** Addresses, the last seen first, at most 100 are kept. */
    addresses: MachineAddress[];
    first_seen_unix: number;
    /**
     * HostID and HostName are the host with its MAC or, for host_address, with
     * its address.
     */
    host_id?: string;
    host_name?: string;
    last_seen_unix: number;
    mac: string;
    /**
     * MadeUp: software chose the MAC, not the maker of a card, as virtual
     * machines, containers and phones do. It may have another one tomorrow.
     */
    made_up?: boolean;
    marked_at_unix?: number;
    marked_by?: string;
    note?: string;
    router?: boolean;
    /**
     * SeenBy are the hosts that saw it at their last collection, first the one
     * that saw it last of all, which may have forgotten it since. At most 20 of
     * SeenByTotal.
     */
    seen_by: OperationsHostRef[];
    seen_by_total: number;
    /**
     * State is one of storage.MachineStates, or empty for a machine that the
     * project no longer keeps.
     */
    state?: "agent" | "expected" | "on_server" | "router" | "host_address" | "no_agent" | (string & {});
}

export interface NetworkMachines {
    can_mark: boolean;
    /**
     * Collecting: the policy of the project or of one of its hosts switches
     * the collection on.
     */
    collecting: boolean;
    /** Counts are by state and match the query, whatever states are asked for. */
    counts: Record<string, number>;
    cut?: InventoryCut;
    /**
     * Kept is how many the project has, Limit how many it can have: no new
     * ones are added when it is reached.
     */
    kept: number;
    limit: number;
    machines: NetworkMachine[];
    next_cursor?: string;
}

export interface NetworksecurityItem {
    certificate?: Certificate;
    firewall?: Firewall;
    flags: AuditFlag[];
    listener?: NetworksecurityListener;
    resolver?: Resolver;
    resolver_file?: ResolverFile;
    setting?: NetworksecuritySetting;
    type: "firewall" | "listener" | "resolver" | "resolver_file" | "setting" | "certificate" | (string & {});
}

export interface NetworksecurityListener {
    address: string;
    port: number;
    programs: Program[] | null;
    proto: string;
    scope: "all" | "public" | "private" | "link_local" | "loopback" | (string & {});
    /** Service is what usually has the port. */
    service?: string;
}

export interface NetworksecuritySetting {
    line: number;
    name: string;
    path: string;
    value: string;
}

export interface NewDisplayJSON {
    id: string;
    /**
     * Secret is shown only here. The link is the address of the server with
     * /display# and the secret.
     */
    secret: string;
}

export interface NewHostRunView {
    code?: string;
    finished_at_ms?: number;
    script_id: string;
    script_name: string;
    seq: number;
    started_at_ms: number;
    state: "queued" | "running" | "succeeded" | "failed" | "offline" | "cancelled" | "unknown" | (string & {});
    /** SucceededLater: a later run of the script did succeed there. */
    succeeded_later?: boolean;
    /** TaskID and Seq name its result: the host Seq of that bulk task. */
    task_id: string;
    /** Waiting: nothing was sent to the host, and it is tried again. */
    waiting?: boolean;
}

export interface NewHostRuns {
    runs: NewHostRunView[];
}

export interface NewLinkJSON {
    expires_at: string;
    id: string;
    /**
     * Secret is shown only here. The link is the address of the server with
     * /link# and the secret.
     */
    secret: string;
}

export interface NewPasskeyRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Address is the host in the address bar, with its port. */
    address: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
}

export interface NewSecondFactor {
    secret: string;
    /** URI is what the QR code holds. */
    uri: string;
}

export interface NewSecretRequest {
    /**
     * ExpiresInDays gives the token a new end, 1 to 365 days from now. Without
     * it the end stays.
     */
    expires_in_days?: number;
    /**
     * OldSecretSeconds is how long the secret of now works on: 86400 without
     * it, 604800 at most, 0 to end it at once.
     */
    old_secret_seconds?: number;
}

export interface NewVersionJSON {
    /** Security: this server has a known security problem that is fixed. */
    security: boolean;
    /** Version is empty when there is nothing to tell. */
    version: string;
}

export interface NewestFile {
    mtime_unix: number;
    path: string;
    size: number;
}

export interface Node {
    cpus?: string;
    id: number;
    total_bytes?: number;
}

export interface OldRecordings {
    count: number;
}

export interface OldSecretJSON {
    /** LastUsedAt is when it was last used since there is a new one. */
    last_used_at?: string;
    /** it works until then */
    until: string;
}

export interface OomKill {
    at: number;
    container?: boolean;
    count: number;
    memory_bytes?: number;
    pid?: number;
    process?: string;
    service?: string;
    /** ServiceLimit: the service reached its own limit. */
    service_limit?: boolean;
}

export interface OpenLinkJSON {
    created_at: string;
    expires_at: string;
    id: string;
    kind: "invitation" | "password" | (string & {});
    /** MadeBy is empty when that user was deleted. */
    made_by: string;
    /** that the caller cannot see */
    other_projects: number;
    projects: UserProject[];
    recipient?: string;
    /**
     * Refused says why the link would not work now: maker, who made it may not
     * give this any more; changed, a role, project or user in it is not what it was.
     */
    refused?: "maker" | "changed" | (string & {});
    /** RemovePasskeys: using the link removes the passkeys of the user. */
    remove_passkeys?: boolean;
    role?: string;
    /** Username is the user who gets a new password. */
    username?: string;
}

export interface OpenTunnelRequest {
    /** its id, or its name if no other host has it */
    host: string;
    mode: "ports" | "socks" | (string & {});
}

export interface OpenTunnelResponse {
    code: string;
    expires_at: string;
    id: string;
}

export interface OperationsHostRef {
    id: string;
    name?: string;
}

export interface OperationsVulnerability {
    expected?: ProblemExpected;
    /**
     * ExpectedHosts have it marked as expected; Expected is the mark for all, or
     * for the host that was asked for.
     */
    expected_hosts: number;
    fixed?: string;
    fixes: number;
    hosts: number;
    id: string;
    /** Installed is one of Versions, Fixed one of Fixes. */
    installed: string;
    only_pro?: number;
    package: string;
    /** Pro is a repair that only customers of Ubuntu Pro get. */
    pro?: string;
    /** Severity is that of the distribution, the worst when its releases differ. */
    severity?: "critical" | "high" | "medium" | "low" | (string & {});
    /** SinceUnix is when the server learned of it, or of its repair. */
    since_unix?: number;
    unfixed: number;
    versions: number;
    waiting?: number;
}

export interface OwnPasskeys {
    passkeys: PasskeyView[];
    /**
     * Unavailable is why none can be added at the address that the request
     * names; "" if one can.
     */
    unavailable: "" | "ip_address" | "quick_tunnel" | "unknown_address" | "certificate" | (string & {});
}

export interface PCI {
    address: string;
    class?: string;
    class_name?: string;
    device?: string;
    device_id?: string;
    driver?: string;
    subsystem_id?: string;
    vendor?: string;
    vendor_id?: string;
}

export interface PackageChange {
    from?: string;
    name: string;
    to?: string;
}

export interface PackageCheck {
    agent_ids: string[];
    packages?: string[];
    /** SecurityOnly leaves out every update that is not for security. */
    security_only?: boolean;
    /**
     * Selector is how the hosts were chosen, such as "tag:env=prod". It is
     * recorded only.
     */
    selector?: string;
    /**
     * Vulnerability is a known one that Packages have, by the names of
     * /vulnerabilities. Unless security_only is set, only these packages are
     * updated and what they need, and none is removed. The result says for each
     * host whether that repairs it.
     */
    vulnerability?: string;
}

export interface PackageFileCheck {
    changed_total: number;
    checked_at_unix: number;
    manager: string;
    not_read: number;
}

export interface PackageFix {
    /** Fixed is the version that repairs it, when To does not. */
    fixed?: string;
    from?: string;
    /**
     * InTheWay are the packages that keep it from being updated: held back, or to
     * be removed.
     */
    in_the_way?: string[];
    /** Package is what has it, From its version before. */
    package: string;
    /** Services still use the old version, or other programs. */
    services?: string[];
    /** To is the version that the host would get, or has now. */
    to?: string;
    vulnerability: string;
}

export interface PackageInstall {
    /**
     * AgentIDs are the hosts of the check to install on. Default: all with
     * updates.
     */
    agent_ids?: string[];
    /** CheckID is the bulk task of the check, which ended less than a day ago. */
    check_id: string;
    /** Restart restarts a host that needs it after the install. */
    restart?: boolean;
}

export interface PackageUpdates {
    added: number;
    /** Changes are the packages, on a single host only. */
    changes?: PackageChange[];
    /** Fix is there when the task is for a vulnerability. */
    fix?: PackageFix;
    /** Held are packages held back on the host, which are left as they are. */
    held?: string[];
    /**
     * KeptFiles are configuration files that were changed on the host and
     * stayed; the package's own version is beside each.
     */
    kept_files?: string[];
    /** ListsFailed: a repository did not answer, so updates may be missing. */
    lists_failed?: boolean;
    /** Log is the end of what the package manager wrote, on a single host only. */
    log?: string;
    /** Manager is the package manager of the host. */
    manager?: "apt" | "dnf" | (string & {});
    /** Phase is what the host does now; absent once it is done. */
    phase?: "starting" | "refreshing" | "waiting" | "checking" | "installing" | "collecting" | "restarting" | (string & {});
    removed: number;
    /** Restart says whether the host needs one after an install, or had it. */
    restart?: "needed" | "not_needed" | "not_known" | "done" | (string & {});
    /** Run names the run on the host, for a retry to find it again. */
    run?: string;
    /** Updated, Added and Removed count the packages in Changes. */
    updated: number;
}

export interface PackageauditFile {
    gid?: number;
    is_dir: boolean;
    mode: number;
    path: string;
    uid?: number;
}

export interface PackageauditItem {
    automatic_updates?: Automatic;
    changed_file?: ChangedFile;
    /** One that others than root can change. */
    file?: PackageauditFile;
    file_check?: FileCheck;
    flags: AuditFlag[];
    key?: Key;
    patch?: Patch;
    repository?: PackageauditRepository;
    restart?: Restart;
    type: "updates" | "automatic_updates" | "restart" | "patch" | "update" | "repository" | "key" | "file" | "file_check" | "changed_file" | (string & {});
    update?: Update;
    updates?: Updates;
}

export interface PackageauditRepository {
    enabled: boolean;
    keys: string[] | null;
    line: number;
    login: boolean;
    manager: string;
    name: string;
    path: string;
    plain_http: boolean;
    setting?: string;
    signed: "yes" | "no" | "not_known" | (string & {});
    urls: string[] | null;
    urls_total: number;
}

export interface PackageauditSetting {
    name: string;
    path?: string;
    value: string;
}

export interface Parameter {
    name: string;
    value?: string;
    /** Withheld: the collector kept the value on the host. */
    withheld?: boolean;
}

export interface Params {
    /** Failures within WindowMin minutes, for the login kinds. */
    failures?: number;
    high_min?: number;
    /** Items are the types of what is new, of Items. */
    items?: ("entry" | "container" | "port" | "program" | (string & {}))[];
    limit_percent?: number;
    /** Metric (one of Metrics) at LimitPercent or more for HighMin minutes. */
    metric?: "disk" | "memory" | "cpu" | "memory_pressure" | (string & {});
    /** MinSeverity is the least severity of a finding. */
    min_severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    /** OfflineMin is how many minutes a host must be offline. */
    offline_min?: number;
    window_min?: number;
    /** WithinDays is how many days ahead a disk must be full. */
    within_days?: number;
}

export interface Part {
    array?: Array;
    boot?: Boot;
    cpu?: CPU;
    dimm?: DIMM;
    disk?: Disk;
    /** Flags are the rules that apply to it. */
    flags?: AuditFlag[];
    memory?: Memory;
    module?: Module;
    node?: Node;
    pci?: PCI;
    system?: System;
    type: "boot" | "cpu" | "dimm" | "memory" | "node" | "system" | "pci" | "usb" | "array" | "disk" | "module" | (string & {});
    usb?: USB;
}

export interface Partition {
    name: string;
    size_bytes?: number;
}

export interface PasskeyAddressRequest {
    /** Address is the host in the address bar, with its port. */
    address: string;
}

export interface PasskeyAnswerRequest {
    /** Credential is what the browser answered (PublicKeyCredential.toJSON). */
    credential: Record<string, unknown>;
}

export interface PasskeyView {
    created_at: string;
    /** Host is the name of the server that it works for. */
    host: string;
    id: string;
    last_used_at?: string;
    name: string;
    /** Usable: the server still has that name. */
    usable: boolean;
}

export interface PasswordLinkRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
    /** RemovePasskeys removes all passkeys of the user when the link is used. */
    remove_passkeys?: boolean;
}

export interface PastBetter {
    load: number;
    rtt_ms: number;
    /** How many connections the busiest host on the way carried; 0 without one. */
    was_load: number;
    was_rtt_ms: number;
}

export interface PastLink {
    /**
     * Better is what the agent measured of the way it left and of this one. Absent
     * if its link before had failed, and from older agents.
     */
    better?: PastBetter;
    end?: string;
    /**
     * EndedBy says how End is known: peer, the connection was closed; agent, it
     * said so later; notice, the server noticed a silence, up to a minute late;
     * server, the server stopped.
     */
    ended_by?: "peer" | "agent" | "notice" | "server" | (string & {});
    host_id: string;
    /** RTTMS is a round trip in milliseconds, at the end or soon after the start. */
    rtt_ms?: number;
    start: string;
    via?: string;
    /**
     * Way is how the host reached the server: directly, through the host via,
     * through another one that you do not see or that is gone, or unknown, for
     * links from before v2.8.0.
     */
    way: "direct" | "host" | "another" | "unknown" | (string & {});
    /**
     * Why the agent made this link: it had started, the old link had ended or was
     * silent, or the new way was better. Absent if it did not say.
     */
    why?: "started" | "ended" | "silent" | "faster" | "slow" | "shorter" | "lighter" | "follow" | "direct" | (string & {});
}

export interface Patch {
    name: string;
    severity?: string;
}

export interface PathFailure {
    error: string;
    path: string;
}

export interface PathsRemoved {
    done: number;
    /** Failures are those, with the reason; on a single host only. */
    failures?: PathFailure[];
    /** Left is how many could not be taken away. */
    left: number;
    /** Total is how many it was asked to take away, Done how many are gone. */
    total: number;
    /** Trash is the folder on the host that they went to. */
    trash?: string;
}

export interface PathsToDelete {
    /** Paths are 1 to 1000 absolute paths on the host. */
    paths: string[];
    /** Recursive deletes folders with all that is in them. */
    recursive?: boolean;
}

export interface PathsToTrash {
    /** Paths are 1 to 1000 absolute paths on the host. */
    paths: string[];
}

export interface PermissionAccess {
    description: string;
    held: boolean;
    slug: string;
}

export interface PermissionDTO {
    description: string;
    resource: string;
    slug: string;
}

export interface PermissionUseItem {
    permission: string;
    /** Refused is how many calls failed for that. */
    refused: number;
    /**
     * RefusedAt is when a call last failed because this permission was
     * missing, in the token or in the role of its owner.
     */
    refused_at?: string;
    used_at?: string;
}

export interface PermissionUseJSON {
    /** Permissions has those that were used or refused since then. */
    permissions: PermissionUseItem[];
    /**
     * Since is from when on this is known: nothing says what the token did
     * before.
     */
    since: string;
}

export interface PluginCompatJSON {
    agent_support: AgentSupportJSON;
    blocks: PluginInstallBlockJSON[];
}

export interface PluginHold {
    missing: string[];
    /** NeedsAgentUpgrade: upgrading the agent resolves it. */
    needs_agent_upgrade: boolean;
    /** Reason, e.g. "needs agent upgrade: missing host_fs_listdir_page". */
    reason: string;
    version: string;
}

export interface PluginInstallBlock {
    created_at_ms: number;
    missing: string[];
    plugin_id: string;
    reason: string;
    source: string;
    updated_at_ms: number;
    version: string;
}

export interface PluginInstallBlockJSON {
    created_at_ms: number;
    missing: string[];
    plugin_id: string;
    /** Such as "needs agent upgrade: missing host_fs_listdir_page". */
    reason: string;
    source: string;
    updated_at_ms: number;
    /** The version that was not installed. */
    version: string;
}

export interface PluginInstalledVersion {
    hosts: number;
    version: string;
    /** WithdrawnReason is set if the plugin index withdrew the version. */
    withdrawn_reason?: string;
}

export interface PluginLogEntryJSON {
    correlation_id?: string;
    level: string;
    message: string;
    unix_nano: number;
}

export interface PluginPublisherView {
    decided_at_unix?: number;
    decided_by?: string;
    first_seen_at_unix?: number;
    first_seen_by?: string;
    key_id: string;
    /**
     * MarketplacePlugins are the plugins the marketplace index lists
     * with this key.
     */
    marketplace_plugins?: string[];
    name: string;
    /**
     * Pubkey is the key line of the .pub file; empty when the key is
     * known only by id (an agent reported it).
     */
    pubkey: string;
    /** Status is one of the Publisher* statuses. */
    status: "system" | "trusted" | "marketplace" | "unknown" | (string & {});
}

export interface PluginPublishersJSON {
    next_cursor?: string;
    publishers: PluginPublisherView[];
}

export interface PluginReports {
    plugins: ReportingPlugin[];
}

export interface PluginRow {
    author: string;
    capabilities: string[] | null;
    config_defaults?: Record<string, unknown>;
    /**
     * ConfigSchema, ConfigDefaults, ConfigSecretFields, and
     * ConfigSchemaVersion surface the manifest's config block so the
     * web UI can make a form of it. All four are absent for plugins
     * without a config block. The server does not check a
     * configuration against the schema.
     */
    config_schema?: Record<string, unknown>;
    config_schema_version?: number;
    config_secret_fields?: string[];
    description: string;
    fetched_at_unix: number;
    homepage: string;
    latest_version: string;
    license: string;
    /** ManifestSHA256Hex is empty when the index does not give it. */
    manifest_sha256_hex?: string;
    manifest_url?: string;
    name: string;
    plugin_id: string;
    publisher_key_id: string;
    signature_url: string;
    tags?: string[];
    /**
     * Translations of the name and the description are by language code, such
     * as zh.
     */
    translations?: Record<string, ManifestText>;
    version: string;
    wasm_sha256_hex: string;
    wasm_url: string;
}

export interface PluginSettings {
    declared_scopes: CapabilityScope[];
    digest: string;
    granted_capabilities: string[];
    /** Need is why the plugin does not get these settings. */
    need?: "secret_gone" | "plugin_changed" | (string & {});
    /** NotSent is why the host does not have them yet, after saving. */
    not_sent?: string;
    plugin_id: string;
    publisher_key_id: string;
    saved_at?: string;
    /**
     * Schema is a JSON Schema from the host; absent if the plugin takes no
     * settings, or its agent is too old to say so.
     */
    schema?: Record<string, unknown>;
    schema_version: number;
    /** SecretFields are JSON pointers of the settings that take a secret. */
    secret_fields: string[];
    /** Settings have {"$secret": "sec_..."} for a secret, never its value. */
    settings: Record<string, unknown>;
    /**
     * Version, PublisherKeyID, GrantedCapabilities and DeclaredScopes are what
     * the plugin is and may do with a secret. Digest is of these: saving names
     * it, so that nobody chooses a secret for a plugin other than they saw.
     */
    version: string;
}

export interface PluginSettingsRequest {
    /**
     * Digest is that of the GET: of the version, the publisher and the
     * permissions of the plugin which the settings are for.
     */
    digest: string;
    /**
     * Settings are a value for each setting. A field of secret_fields takes
     * {"$secret": "sec_..."}, a secret of the project.
     */
    settings: Record<string, unknown>;
}

export interface PluginSpec {
    /**
     * ConfigOverrides is the configuration that the plugin receives, as it
     * is: it is not checked against the plugin's schema, the defaults are
     * not merged in, and it is stored in clear.
     */
    config_overrides?: Record<string, unknown>;
    /**
     * GrantedCapabilities uses the typed CapabilityID so the
     * compiler catches unknown families everywhere a PluginSpec
     * is constructed in Go. The on-the-wire JSON shape is the
     * same `["fs.read", ...]` array — encoding/json marshals
     * string-derived types as plain strings, so existing
     * consumers see no diff.
     *
     * Described as strings: callers pass on what a manifest declares,
     * which may be a family this server does not know.
     */
    granted_capabilities?: string[];
    plugin_id: string;
    /**
     * SchemaVersion is the version of the plugin's config_schema that
     * config_overrides was written for. It is stored, but not compared with
     * that of the plugin.
     */
    schema_version?: number;
    version?: string;
}

export interface PluginUpdate {
    /**
     * BehindAgentIDs are the agent ids of the hosts behind, at most
     * MaxBulkAgents (one bulk upgrade), in agent id order.
     */
    behind_agent_ids?: string[];
    /**
     * HostsBehind is how many hosts run a version older than
     * LatestVersion.
     */
    hosts_behind: number;
    /** Installed are the versions the hosts run, newest first. */
    installed: PluginInstalledVersion[];
    /**
     * LatestVersion is the newest version signed by PublisherKeyID that the
     * marketplace index lists, or that comes with the server for a plugin
     * that not every host has; empty when there is none.
     */
    latest_version?: string;
    /**
     * OnlineHostsBehind is how many of them are online: the ones an
     * upgrade can reach now.
     */
    online_hosts_behind: number;
    plugin_id: string;
    publisher_key_id: string;
    /** PublisherStatus is system, trusted, marketplace or unknown. */
    publisher_status: "system" | "trusted" | "marketplace" | "unknown" | (string & {});
    /** WithdrawnHosts are the first maxSeenBy hosts with a withdrawn version. */
    withdrawn_hosts?: OperationsHostRef[];
}

export interface PluginUpdates {
    next_cursor?: string;
    plugins: PluginUpdate[];
}

export interface PluginUpgradePreview {
    /**
     * BuildSHA256 names the files previewed; an upgrade that sends it back
     * installs no others.
     */
    build_sha256: string;
    /**
     * Compatible is false when the agent cannot run the target
     * version; Incompatible then says why.
     */
    compatible: boolean;
    /** Direction is upgrade, downgrade (a rollback) or reinstall. */
    direction: "upgrade" | "downgrade" | "reinstall" | (string & {});
    from_version: string;
    incompatible?: IncompatibleVerdict;
    /**
     * NeedsApproval: the upgrade must send confirm_scope_change (the
     * change widens the scope, and it is no plugin that every host has).
     */
    needs_approval: boolean;
    plugin_id: string;
    /** Publisher is the key that signs the target version. */
    publisher: PublisherVerdict;
    scope_change: ScopeChange;
    to_version: string;
}

export interface PluginUpgradePreviewRequest {
    /**
     * GrantedCapabilities are families to grant beyond the installed
     * grant the new version still requests.
     */
    granted_capabilities?: string[];
    version: string;
}

export interface PluginUpgradeRequest {
    /**
     * Async answers 202 with a stored bulk task instead of the outcome, once
     * the host and the approval allow it.
     */
    async?: boolean;
    /**
     * BuildSHA256 is the build_sha256 of the version as it was shown. If the
     * marketplace now gives other files, the answer is 409 build_changed.
     */
    build_sha256?: string;
    /** ConfirmScopeChange approves the change. */
    confirm_scope_change?: boolean;
    granted_capabilities?: string[];
    /**
     * ScopeDigest, when set, approves only the change with this digest
     * (scope_change.digest of the refusal or the preview). Required
     * with confirm_scope_change in bulk calls.
     */
    scope_digest?: string;
    version: string;
}

export interface PluginUpgradeResponse {
    from_version: string;
    plugin_id: string;
    progress: InstallProgressJSON[];
    scope_change: ScopeChange;
    /** "installed" | "failed" | "in_progress" */
    status: "installed" | "failed" | "in_progress" | (string & {});
    version: string;
}

export type Precision = "city" | "province" | "country" | (string & {});

export interface PreparationMilestone {
    done: number;
    failed: number;
    group: "terminal" | "files" | "system" | "services" | "security" | (string & {});
    /** Percent is the share of the bytes when it is reached. */
    percent: number;
    total: number;
}

export interface PreparationRound {
    done: number;
    /** ElapsedMS is how long it ran, without the time that the host was away. */
    elapsed_ms: number;
    ended_at?: number;
    failed: number;
    id: string;
    kind: "first" | "upgrade" | (string & {});
    started_at: number;
    state: "running" | "interrupted" | "failed" | "done" | (string & {});
    total: number;
}

export interface PreparedHost {
    host_id: string;
    /** Name is the alias of the host, or else its hostname. */
    name: string;
    round: PreparationRound;
}

export interface PreparedHosts {
    hosts: PreparedHost[];
}

export interface PreparedPluginView {
    attempt: number;
    bytes: number;
    /** Code says why it failed, for programs; Error is the text of the agent. */
    code?: string;
    ended_at?: number;
    error?: string;
    group: "terminal" | "files" | "system" | "services" | "security" | (string & {});
    plugin_id: string;
    received_at?: number;
    round: string;
    started_at: number;
    state: "downloading" | "installing" | "installed" | "failed" | (string & {});
    version: string;
}

export interface Preview {
    /** Examples are up to 20 of them; none for SSH keys. */
    examples: PreviewExample[];
    /**
     * Found counts the alerts a login rule would have opened since
     * FromMs, the services that ran out of memory since then, the hosts that are offline that long now, what is above
     * the limit that long now, the disks that will be full that soon, the findings that are severe enough now, or the SSH keys that are known now. The last
     * two are the baseline: only later ones open alerts.
     */
    found: number;
    /** FromMs is set for the login kinds and oom_kill. */
    from_ms?: number;
    /**
     * Hosts is how many hosts these are on, HostsInScope how many the rule
     * covers. Both are 0 for script_failed, which is about no host: Found
     * counts the scripts that are not well now.
     */
    hosts: number;
    hosts_checked: number;
    hosts_in_scope: number;
    /**
     * Truncated: there was too much to read, and only HostsChecked hosts
     * were looked at in full.
     */
    truncated?: boolean;
}

export interface PreviewExample {
    detail?: string;
    host_id: string;
    hostname: string;
    /** Texts are title and detail by code, for the web UI. */
    texts: AlertTexts;
    title: string;
}

export interface PreviewGroup {
    rows: PreviewRow[];
    title: string;
}

export interface PreviewHostMessageFields {
    addresses?: boolean;
    /** HostID is absent for an example. */
    host_id?: string;
    /** HostTemplate is absent for the built-in message. */
    host_template?: HostTemplate;
    language: "en-US" | "zh-CN" | (string & {});
    note?: boolean;
    /** Online is whether the host goes online or offline in the message. */
    online: boolean;
    people?: boolean;
    time_zone: string;
}

export interface PreviewRow {
    /** High is whether the bar is red. */
    high?: boolean;
    label: string;
    /** Percent is absent for a fact without a bar. */
    percent?: number;
    text?: string;
}

export interface PreviewTokenRequestBody {
    path: string;
}

export interface PreviewTokenResponse {
    exp: number;
    token: string;
    url: string;
}

export interface PrivateKey {
    encrypted: boolean | null;
    gid?: number;
    mode: number;
    path: string;
    uid?: number;
}

export interface Problem {
    /** CheckedAtUnix is when it was last seen. */
    checked_at_unix: number;
    /** Description and Remediation are those of the rule. */
    description?: string;
    detail?: string;
    expected?: ProblemExpected;
    first_seen_unix: number;
    /** HostID is empty for the problem on every host of the project. */
    host_id?: string;
    hostname: string;
    item: string;
    kind: "hardware" | "services" | "backups" | "vulnerabilities" | (string & {});
    /** Name is what people call Item; empty when a host has only one. */
    name?: string;
    problem: string;
    remediation?: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    title: string;
}

export interface ProblemCoverage {
    checked: number;
    /** Failed: the last attempt did not work, what is listed is of the one before. */
    failed: number;
    kind: "hardware" | "services" | "backups" | (string & {});
    /** Never: nothing is known of these hosts, which is not the same as good. */
    never: number;
}

export interface ProblemExpected {
    everywhere?: boolean;
    marked_at_unix: number;
    marked_by: string;
    note?: string;
}

export interface Problems {
    /** AllKinds are those there are. */
    all_kinds: ("hardware" | "services" | "backups" | (string & {}))[];
    can_mark: boolean;
    /** Counts, Kinds and Hosts are over all pages and without what is expected. */
    counts: SeverityCounts;
    coverage: ProblemCoverage[];
    expected: number;
    hosts: number;
    kinds: Record<string, number>;
    next_cursor?: string;
    problems: Problem[];
}

export interface ProblemsJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    problems?: DocProblem[];
}

export interface ProcessInfo {
    cmdline?: string;
    cpu_percent?: number;
    created_at_unix?: number;
    mem_percent?: number;
    name?: string;
    num_threads?: number;
    pid?: number;
    ppid?: number;
    rss_bytes?: number;
    /** gopsutil Status() string, e.g. "S", "R" */
    status?: string;
    user?: string;
}

export interface ProcessListResponse {
    error?: string;
    processes?: ProcessInfo[];
    /**
     * Total process count before top_n slicing; useful for the UI to
     * show "30 of 412 processes".
     */
    total_count?: number;
}

export interface Program {
    name: string;
    unit?: string;
    user: string;
}

export interface ProjectResponse {
    /**
     * AISummariesEnabled mirrors the per-project opt-in for sending
     * finished terminal recordings to an LLM for a one-line summary.
     * Always present (not omitempty) so the settings UI can render the
     * toggle's real state rather than inferring off from a missing key.
     */
    ai_summaries_enabled: boolean;
    created_at: string;
    created_by: string;
    /**
     * HostCount and OnlineCount are the project's approved hosts and those of
     * them online. Only in the list of projects, and only where the caller
     * has hosts:read.
     */
    host_count?: number;
    id: string;
    /**
     * LogForwardLevel is the minimum level of agent and plugin log
     * lines the project's agents forward: off, error, warn, info or
     * debug.
     */
    log_forward_level: "off" | "error" | "warn" | "info" | "debug" | (string & {});
    name: string;
    online_count?: number;
    /**
     * SignsServerCertificate is true for the project whose CA signs the
     * server's own TLS certificate. It cannot be deleted.
     */
    signs_server_certificate: boolean;
    slug: string;
}

export interface ProjectSecretItem {
    created_at: string;
    created_by_user?: string;
    description?: string;
    last_used_at?: string;
    name: string;
    project_id: string;
    revoked: boolean;
    revoked_at?: string;
    secret_id: string;
}

export interface ProofBody {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
}

export interface Protections {
    /** AccountMessages: a channel of the server is told what happens to accounts. */
    account_messages: boolean;
    /** HostApproval: a new host waits until somebody approves it. */
    host_approval: boolean;
    /** KeyWithData: the key that encrypts the private keys is in the data directory. */
    key_with_data: boolean;
    /** MinPasswordLength is how many characters a new password needs. */
    min_password_length: number;
    /** SecondFactor is of whom a second factor is required. */
    second_factor: "nobody" | "administrators" | "everybody" | (string & {});
    /** UnknownPublishers: plugins of publishers that nobody trusts can be installed. */
    unknown_publishers: boolean;
}

export interface PublicAddress {
    /** The STUN server or website that said so; "" for the Platypus server. */
    by?: string;
    ip?: string;
    /** "link", "stun" or "website". */
    source?: string;
}

export interface PublisherRefusedJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    key_id: string;
    plugin_id: string;
    version: string;
}

export interface PublisherVerdict {
    /**
     * Allowed is false when the install would be refused; Code
     * (publisher_not_trusted, publisher_key_conflict) and Reason say
     * why.
     */
    allowed: boolean;
    code?: string;
    key_id: string;
    reason?: string;
    status: "system" | "trusted" | "marketplace" | "unknown" | (string & {});
}

export interface PutFileWatchRequest {
    /** Disabled are the paths of defaults that are not watched. */
    disabled?: string[];
    entries?: FileWatchEntry[];
}

export interface ReadHostListsBody {
    host_ids: string[];
    /** Section is packages, services or listeners. */
    section: string;
}

export interface ReadStatus {
    last_attempt_unix: number;
    last_error?: string;
    last_success_unix: number;
    read: "package_files" | "list_packages" | "list_services" | "list_listeners" | (string & {});
    reading_since_unix?: number;
    waiting_task_id?: string;
}

export interface ReadyScript {
    /** About says what it does and what it changes on the host. */
    about: InBothLanguages;
    id: string;
    name: InBothLanguages;
    /** Settings: it does nothing useful before its first lines are filled in. */
    settings?: boolean;
    /** Systems are those it was tried on. */
    systems: string[];
    text: string;
}

export interface ReadyScripts {
    scripts: ReadyScript[];
}

export interface Reason {
    name: string;
    why: Text;
}

export interface ReauditRequest {
    auditor_ids?: string[];
    categories?: string[];
    per_auditor_timeout_ms?: number;
}

export interface RecordingPage {
    items: RecordingView[];
    next_cursor?: string;
    /**
     * RecordingEnabled is false when new terminal sessions are not
     * recorded (turned off in Settings, or no store) (#519).
     */
    recording_enabled: boolean;
    /**
     * RetentionDays is how many days finished recordings are kept
     * before they are deleted; 0 keeps them forever (#519).
     */
    retention_days: number;
    total: number;
}

export interface RecordingURL {
    expires_at: string;
    url: string;
}

export interface RecordingView {
    agent_id?: string;
    cols: number;
    duration_ms: number;
    ended_at?: string;
    error_message?: string;
    frame_count: number;
    host_alias?: string;
    host_hostname?: string;
    host_id: string;
    /**
     * HostUser is the user of the host that the shell ran as, because of the
     * role; absent for that of the agent.
     */
    host_user?: string;
    id: string;
    kind: "terminal" | "desktop" | (string & {});
    project_id: string;
    rows: number;
    shell?: string;
    /**
     * SizeBytes is what is stored. A terminal is packed soon after it ended, so
     * its download is larger.
     */
    size_bytes: number;
    started_at: string;
    status: "recording" | "completed" | "failed" | (string & {});
    /**
     * Summary is the LLM-generated one-liner, absent when the project
     * has not opted in, the call failed or it has not run yet.
     */
    summary?: string;
    title?: string;
    user_id?: string;
    username?: string;
}

export interface RecoveryCodes {
    recovery_codes: string[];
}

export type Redaction = "none" | "policy" | "all" | (string & {});

export interface RefreshHistoryResult {
    recorded: number;
    /**
     * Warnings: what the collection could not read, e.g. a home it was
     * denied (#512). Also in the status's warnings.
     */
    warnings?: string[];
}

export interface RelayPolicy {
    enabled: boolean;
    /** NeverHosts are the ids of the hosts marked to carry nobody. */
    never_hosts: string[];
    /** RefusingHosts are those whose agent was started with --no-relay. */
    refusing_hosts: string[];
    /** ServerEnabled is the switch of the server. */
    server_enabled: boolean;
}

export interface RelayPolicyRequest {
    enabled: boolean;
}

export interface ReleaseAlertsRequest {
    /** IDs are 1 to 200 alert ids. */
    ids: string[];
}

export interface ReleasedAlerts {
    released: number;
}

export interface Remote {
    credential: boolean;
    name: string;
    url: string;
}

export interface RemovedHost {
    /**
     * Agent: removed, it deleted its files; offline, too_old and no_answer:
     * its files may still be on the host, but the server refuses it.
     */
    agent: "removed" | "offline" | "too_old" | "no_answer" | (string & {});
    /** Left is what it did not delete, LeftMore how much there is besides. */
    left: AgentLeftover[];
    left_more?: number;
    /** Supervisor still has to be told not to start the agent. */
    supervisor?: AgentSupervisor;
}

export interface RenamePasskeyRequest {
    name: string;
}

export interface ReplaceHostRequest {
    reason?: string;
    replace_host_id: string;
}

export interface ReportCollector {
    plugin_id: string;
    sections: string[];
    version: string;
}

export interface ReportCommand {
    at_unix?: number;
    command: string;
    shell: string;
    username: string;
}

export interface ReportContainer {
    command?: string;
    flags?: string[];
    image: string;
    name: string;
    pod?: string;
    /** Ports, a published one such as 0.0.0.0:80->8080/tcp. */
    ports?: string[];
    privileged: boolean;
    runtime: string;
    state: string;
    user?: string;
}

export interface ReportContainers {
    images: number;
    items: ReportContainer[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportEntry {
    commands?: AutostartCommand[];
    enabled: boolean;
    flags?: string[];
    kind: string;
    line?: number;
    name: string;
    path: string;
    schedule?: string;
    trigger: string;
    user: string;
}

export interface ReportEnvVar {
    files: number;
    name: string;
    processes: number;
    /** Value has its secrets masked; absent in a report without values. */
    value?: string;
}

export interface ReportFinding {
    category: string;
    check_id: string;
    description: string;
    evidence: string;
    /** FindingID names its texts; absent in reports of older servers. */
    finding_id?: string;
    remediation: string;
    severity: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    title: string;
}

export interface ReportFindings {
    counts: SeverityCounts;
    items: ReportFinding[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportHistory {
    recent?: ReportListReportCommand;
    users: ReportListCommandHistoryUse;
}

export interface ReportHost {
    agent_id?: string;
    archived_at_unix?: number;
    archived_by?: string;
    boot_time_unix?: number;
    /** Facts are its addresses, system, hardware and agent. */
    facts: HostFact[];
    first_seen_at_unix?: number;
    hostname: string;
    id: string;
    last_seen_at_unix?: number;
    machine_id?: string;
    note?: string;
    online: boolean;
    project: string;
    project_id: string;
    tags: HostTagView[];
}

export interface ReportItems {
    items: HostFact[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Source is where it is from, such as the package manager. */
    source?: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportLeak {
    category: string;
    /** LeakID names its texts; absent in reports of older servers. */
    leak_id?: string;
    location: string;
    remediation: string;
    risk: "high" | "medium" | "low" | "info" | (string & {});
    title: string;
}

export interface ReportListAlertView {
    items: AlertView[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListCommandHistoryUse {
    items: CommandHistoryUse[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportCommand {
    items: ReportCommand[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportEntry {
    items: ReportEntry[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportEnvVar {
    items: ReportEnvVar[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportLeak {
    items: ReportLeak[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportProcess {
    items: ReportProcess[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportSSHAccount {
    items: ReportSSHAccount[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListReportSSHSetting {
    items: ReportSSHSetting[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportListSSHKeyView {
    items: SSHKeyView[];
    /** Order is how the rows are ordered, and so which ones a cut list has. */
    order: string;
    /** Total is how many there are; more than Items when the list is cut. */
    total: number;
}

export interface ReportProcess {
    command?: string;
    count: number;
    name: string;
    user: string;
}

export interface ReportSSH {
    accounts: ReportListReportSSHAccount;
    /**
     * Derived: sshd did not print its settings; they are worked out from
     * the configuration files.
     */
    derived?: boolean;
    installed?: boolean;
    keys: ReportListSSHKeyView;
    settings: ReportListReportSSHSetting;
    version?: string;
}

export interface ReportSSHAccount {
    authorized_keys: number;
    login_shell: boolean;
    private_keys: number;
    shell: string;
    uid?: number;
    user: string;
}

export interface ReportSSHSetting {
    keyword: string;
    /** Root is the value for root where it differs. */
    root?: string;
    value: string;
}

export interface ReportSection {
    /** CollectedAtUnix is when the data was collected. */
    collected_at_unix?: number;
    /** Incomplete: the collection did not cover everything on the host. */
    incomplete?: boolean;
    /** Needs is the permission the caller lacks, when not_permitted. */
    needs?: string;
    /**
     * NoteTexts are the notes by code, for other languages: as many, or
     * none in reports of older servers. Null is a note of the collector.
     */
    note_texts?: Sentence[][];
    /** Notes say what is missing and why. */
    notes?: string[];
    /** Old: that was more than 48 hours ago. */
    old?: boolean;
    /**
     * Secrets: it has commands or values that only inventory:secrets may
     * see.
     */
    secrets?: boolean;
    section: "findings" | "alerts" | "config" | "ssh" | "logins" | "autostart" | "containers" | "environment" | "history" | "processes" | "listeners" | "services" | "packages" | (string & {});
    /** What became of it; a section with data the caller may see is "included". */
    state: ReportState;
    title: string;
}

export type ReportState = "included" | "not_collected" | "not_permitted" | "left_out" | "failed" | (string & {});

export interface ReportingPlugin {
    id: string;
    name: string;
    translations?: Record<string, ManifestText>;
}

export interface RescanRequest {
    categories?: string[];
    check_ids?: string[];
    per_check_timeout_ms?: number;
}

export interface Resolver {
    address: string;
    line: number;
    /** Operator is known for the big public ones. */
    operator?: string;
    path: string;
    scope?: "all" | "public" | "private" | "link_local" | "loopback" | (string & {});
}

export interface ResolverFile {
    mode: number;
    path: string;
    target?: string;
    uid?: number;
}

export interface RestFileEntry {
    mime?: string;
    /** Mode is st_mode: file type bits | permission bits. */
    mode?: number;
    /**
     * ModeKnown is false when the host did not report permissions; the
     * permission bits of Mode are then 0 and mean nothing.
     */
    mode_known?: boolean;
    mtime_unix_nano?: number;
    name?: string;
    size?: number;
    symlink_target?: string;
}

export interface Restart {
    guessed?: boolean;
    newest?: string;
    reason: string;
    running?: string;
    state: "needed" | "not_needed" | "not_known" | (string & {});
}

export interface Restarts {
    count: number;
    seen_at_unix: number;
}

export interface RestoreAboutJSON {
    at: string;
    /** Hosts and Users are 0 until the state is ready. */
    hosts: number;
    users: number;
    version: string;
}

export interface RestoreJSON {
    /** About is null until the password was right. */
    about: RestoreAboutJSON | null;
    error?: string;
    /**
     * Problem says what is wrong. After wrong_password the state stays, and
     * another password can be tried.
     */
    problem?: "wrong_password" | "not_a_backup" | "damaged" | "newer_version" | "other_edition" | "other_key" | "no_keys" | "postgres" | "no_accounts" | "no_space" | "failed" | (string & {});
    received: number;
    size: number;
    state: "uploading" | "checking" | "ready" | "restoring" | "failed" | (string & {});
}

export interface RestoreKeyJSON {
    /** Key goes with every other request about this upload, as the bearer token. */
    key: string;
    /** PartSize is how much of the file goes into one request. */
    part_size: number;
}

export interface ResumableJobResponse {
    agent_id: string;
    created_at_ms: number;
    created_by?: string;
    error?: string;
    finished_at_ms?: number;
    host_id: string;
    id: string;
    method: string;
    next_run_at_ms: number;
    pause_ms: number;
    plugin_id: string;
    progress: ResumableProgress;
    project_id: string;
    request: Record<string, unknown>;
    /** The latest cumulative result, only when one job is asked for. */
    result?: Record<string, unknown>;
    schedule_id?: string;
    segments: number;
    state: "running" | "waiting" | "paused" | "done" | "failed" | "cancelled" | (string & {});
    updated_at_ms: number;
}

export interface ResumableProgress {
    done: number;
    note?: string;
    total: number;
}

export interface ResumableScheduleResponse {
    /** Empty for every approved host of the project. */
    agent_id: string;
    created_at_ms: number;
    created_by?: string;
    /**
     * DisabledReason says why the server disabled the schedule (its
     * creator may no longer start its jobs).
     */
    disabled_reason?: string;
    enabled: boolean;
    every: "once" | "hourly" | "daily" | "weekly" | (string & {});
    id: string;
    last_run_at_ms?: number;
    method: string;
    next_run_at_ms: number;
    pause_ms: number;
    plugin_id: string;
    project_id: string;
    request: Record<string, unknown>;
}

export interface RetriedAlertDelivery {
    pending: boolean;
}

export interface RiskCounts {
    high: number;
    info: number;
    low: number;
    medium: number;
}

export interface RoleChoice {
    /** Assignable says whether the caller may give the role. */
    assignable: boolean;
    description: string;
    /** Displays says whether a member with the role may have links for displays. */
    displays: boolean;
    /** Enrolls says whether a member with the role may make join keys. */
    enrolls: boolean;
    name: string;
    slug: string;
}

export interface RoleDTO {
    created_at: string;
    description?: string;
    /**
     * HostUser is the user of the hosts that people with the role work as;
     * absent for the agent's own, often root.
     */
    host_user?: string;
    is_builtin: boolean;
    is_global: boolean;
    is_project: boolean;
    name: string;
    permissions?: string[];
    slug: string;
    updated_at: string;
}

export interface RoleDetail {
    created_at: string;
    description?: string;
    document: Record<string, unknown>;
    /**
     * HostUser is the user of the hosts that people with the role work as;
     * absent for the agent's own, often root.
     */
    host_user?: string;
    is_builtin: boolean;
    is_global: boolean;
    is_project: boolean;
    name: string;
    permissions?: string[];
    slug: string;
    updated_at: string;
}

export interface Runtime {
    /**
     * Message says why it could not be asked, or, with StatusOK, what it
     * does not tell.
     */
    message?: string;
    /** OpenAPI is where the Docker API listens without client certificates. */
    open_api?: string[];
    runtime: "docker" | "podman" | "cri" | (string & {});
    status: "ok" | "missing" | "stopped" | "denied" | "error" | (string & {});
    version?: string;
}

export interface SSHAuditRefreshed {
    accounts: number;
    authorized_keys: number;
    /**
     * Collected: something is stored. False before the first
     * collection; the rest is then empty.
     */
    collected: boolean;
    collected_at_unix?: number;
    findings: SeverityCounts;
    host_id: string;
    host_keys: number;
    /**
     * Incomplete: the collection does not cover everything on the host;
     * IncompleteReasons says what is missing.
     */
    incomplete: boolean;
    incomplete_reasons?: string[];
    /**
     * Warnings: what the collection could not read or left out, as in
     * the collection status.
     */
    warnings?: string[];
}

export interface SSHD {
    config_present: boolean;
    installed: boolean | null;
    path: string;
    version: string | null;
}

export interface SSHKeyChanges {
    files?: SSHKeyFile[];
    /** LastKey are the users who have no key left. */
    last_key?: string[];
    /**
     * Unchecked says that the keys were not collected again after removing, so
     * that only the change itself says that they are gone.
     */
    unchecked?: boolean;
    /**
     * Unseen are the settings by which sshd may take keys that nobody looked at:
     * authorizedkeyscommand, trustedusercakeys, and authorizedkeysfile where sshd
     * does not say what it is.
     */
    unseen?: string[];
}

export interface SSHKeyFile {
    /**
     * Code says why it failed: no_user, no_key_file, not_writable or changed_since;
     * or of one that waits no_admin: only accounts that cannot become root could
     * sign in afterwards.
     */
    code?: string;
    /** Copy is the old file, beside the new one. */
    copy?: string;
    error?: string;
    /** Keys is how many copies were added or removed. */
    keys?: number;
    path?: string;
    /** SHA256 is of the new file: only that one is replaced by the copy again. */
    sha256?: string;
    /**
     * State is changed, there (the key was there already), waiting (for an
     * approval), left (the key is there after all) or failed.
     */
    state: "changed" | "there" | "waiting" | "left" | "failed" | (string & {});
    user: string;
}

export interface SSHKeyLastLogin {
    host_us?: number;
    project_us?: number;
}

export interface SSHKeyOption {
    known: boolean;
    name: string;
    value?: string;
}

export interface SSHKeySearchResult {
    keys: SSHKeyView[];
    masked_values?: number;
    next_cursor?: string;
    redaction: Redaction;
    values_hidden_by_mcp?: boolean;
}

export interface SSHKeyView {
    bits?: number;
    comment?: string;
    fingerprint: string;
    host_id: string;
    hostname: string;
    key_type: string;
    kind: "authorized" | "host" | (string & {});
    /**
     * LastLogin comes with authorized keys, for a caller who holds
     * inventory:history.
     */
    last_login?: SSHKeyLastLogin;
    line?: number;
    /** Options before the key; a masked value reads [redacted]. */
    options?: SSHKeyOption[];
    path: string;
    /** Truncated: the options or the comment were cut. */
    truncated?: boolean;
    user?: string;
}

export interface SSHKeysAdd {
    agent_ids: string[];
    /** Keys are lines of .pub files, without options. At most 20. */
    keys: string[];
    /**
     * Selector is how the hosts were chosen, such as "tag:env=prod". It is
     * recorded only.
     */
    selector?: string;
    /** User is the account that the keys let in. It must exist on each host. */
    user: string;
}

export interface SSHKeysRemove {
    agent_ids: string[];
    /** Fingerprints are the SHA256 fingerprints of the keys. At most 20. */
    fingerprints: string[];
    /**
     * LastWayIn removes the keys also where nobody can sign in by SSH
     * afterwards. Without it such a host stays as it is, with the code
     * needs_approval.
     */
    last_way_in?: boolean;
    selector?: string;
}

export interface SameAddress {
    name: string;
    /** Project is the name of its project, absent for one of the server. */
    project?: string;
}

export interface SaveBackupCheckRequest {
    age_only?: boolean;
    max_age_sec: number;
    min_size?: number;
    name: string;
    /** Path or Unit is set, not both. */
    path?: string;
    tag?: string;
    unit?: string;
}

export interface ScanRequestBody {
    follow_symlinks?: boolean;
    paths: string[];
}

export interface ScanResponse {
    /**
     * Checks travels as the raw JSON array stored on the row — the
     * shape (id/category/status/error/elapsed_ms/finding_count)
     * matches the agent's CheckResult proto and the UI consumes it
     * directly. We use json.RawMessage so the server doesn't pay
     * the unmarshal/remarshal cost on a payload it doesn't touch.
     */
    checks: (Record<string, unknown>)[];
    elapsed_ms: number;
    error?: string;
    findings: FindingResponse[];
    host_id: string;
    id: string;
    project_id: string;
    severity_counts: SeverityCounts;
    started_at_unix: number;
}

export interface ScanSummaryResponse {
    elapsed_ms: number;
    error?: string;
    id: string;
    severity_counts: SeverityCounts;
    started_at_unix: number;
}

export interface Schedule {
    /** At is a time of the day, such as 03:00, in TimeZone. */
    at?: string;
    every?: "day" | "week" | (string & {});
    /** TimeZone is a name of the IANA database, such as Europe/Berlin. */
    time_zone?: string;
    /** Weekday is for every week. */
    weekday?: "monday" | "tuesday" | "wednesday" | "thursday" | "friday" | "saturday" | "sunday" | (string & {});
}

export interface ScopeChange {
    /**
     * AddedFamilies are capability families granted after the change
     * that were not granted before.
     */
    added_families?: string[];
    /**
     * Digest names this exact change: a request approves it by
     * sending it back as scope_digest.
     */
    digest: string;
    from_key_id?: string;
    from_version: string;
    /** Granted is the grant the build is installed with. */
    granted_capabilities: string[];
    /**
     * Known is false when the agent did not report the installed
     * plugin's declared scopes (built before #475): the change cannot
     * be computed and needs approval; Scopes shows the whole new scope.
     */
    known: boolean;
    /**
     * Narrowed maps a granted family to the entries only the installed
     * manifest declares.
     */
    narrowed?: Record<string, string[]>;
    /**
     * NewlyDeclared are families the new manifest requests and the
     * installed one did not. They stay ungranted unless the request
     * grants them (then they are in AddedFamilies too).
     */
    newly_declared?: string[];
    plugin_id: string;
    /**
     * PublisherChanged: the build is signed by another key than the
     * installed plugin (FromKeyID, ToKeyID).
     */
    publisher_changed?: boolean;
    /**
     * Revoked are families granted before that the new manifest no
     * longer requests: they are dropped.
     */
    revoked?: string[];
    /** Scopes is the new manifest's scope of the granted families. */
    scopes: CapabilityScope[];
    to_key_id: string;
    to_version: string;
    /**
     * Widened maps a family granted before and after to the entries
     * (paths, commands, hosts) only the new manifest declares.
     */
    widened?: Record<string, string[]>;
    /**
     * Widens: the change needs approval (unknown, another publisher,
     * a family added or an entry widened).
     */
    widens: boolean;
}

export interface ScopeChangeJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    plugin_id: string;
    scope_change: ScopeChange;
    version: string;
}

export interface ScriptChange {
    /**
     * Interpreter runs it: sh, bash and python3 on all but Windows,
     * powershell on Windows. Default: bash.
     */
    interpreter?: "sh" | "bash" | "python3" | "powershell" | (string & {});
    name?: string;
    /**
     * NewHosts runs it once on each host in scope that is approved after it was
     * turned on, when the host is online.
     */
    new_hosts?: boolean;
    /**
     * Revision is that of the script the change was made on. When it is not
     * the present one, nothing is changed.
     */
    revision: number;
    /** Schedule is {} to run it only by hand. */
    schedule?: Schedule;
    scope?: AlertScope;
    /** Text is at most 64 KiB, for powershell 12000 characters. */
    text?: string;
    /** TimeoutSec is for each host. Default: 300, at most 3600. */
    timeout_sec?: number;
}

export interface ScriptFields {
    /**
     * Interpreter runs it: sh, bash and python3 on all but Windows,
     * powershell on Windows. Default: bash.
     */
    interpreter?: "sh" | "bash" | "python3" | "powershell" | (string & {});
    name?: string;
    /**
     * NewHosts runs it once on each host in scope that is approved after it was
     * turned on, when the host is online.
     */
    new_hosts?: boolean;
    /** Schedule is {} to run it only by hand. */
    schedule?: Schedule;
    scope?: AlertScope;
    /** Text is at most 64 KiB, for powershell 12000 characters. */
    text?: string;
    /** TimeoutSec is for each host. Default: 300, at most 3600. */
    timeout_sec?: number;
}

export interface ScriptHosts {
    hosts: number;
    /** LeftOut have another system than the interpreter is for. */
    left_out: number;
    /** LookOnly have the system, but are set to look only. */
    look_only: number;
}

export interface ScriptRun {
    /**
     * AgentIDs are the hosts to run it on, at most 500. Default: the hosts
     * of the script.
     */
    agent_ids?: string[];
    /** Revision, when given, is the only one to run. */
    revision?: number;
}

export interface ScriptView {
    created_at_ms: number;
    id: string;
    interpreter: "sh" | "bash" | "python3" | "powershell" | (string & {});
    /** LastRun is absent before the first. */
    last_run?: BulkTaskView;
    name: string;
    /**
     * NewHosts: it also runs once on each host that is approved from now on,
     * with the same right.
     */
    new_hosts?: boolean;
    next_run_at_ms?: number;
    project_id: string;
    /** Revision goes up with every save; a change names the one it is made on. */
    revision: number;
    /**
     * Schedule is absent when it runs only by hand. It runs with the right of
     * who saved the script last.
     */
    schedule?: Schedule;
    scope: AlertScope;
    /**
     * Skipped is why the latest run, due at SkippedAtMs, was left out:
     * overlap (the one before had unfinished hosts), late (the server was
     * down), no_hosts or error. Absent when it was not.
     */
    skipped?: "overlap" | "late" | "no_hosts" | "error" | (string & {});
    skipped_at_ms?: number;
    /**
     * StoppedAtMs is when it stopped to run by itself, because who saved
     * the script last may no longer run commands. Saving it starts it again.
     */
    stopped_at_ms?: number;
    /** Text is on a single script only. */
    text?: string;
    timeout_sec: number;
    /** Unreadable: the server's key has changed and cannot open the text. */
    unreadable?: boolean;
    updated_at_ms: number;
    updated_by: string;
    updated_by_name?: string;
}

export interface ScriptsPage {
    next_cursor?: string;
    scripts: ScriptView[];
}

export interface SecondFactorCount {
    users: number;
    /**
     * Without have neither an app nor a passkey that works at an address of the
     * server.
     */
    without: number;
}

export interface SecondFactorCoverage {
    administrators: SecondFactorCount;
    everybody: SecondFactorCount;
}

export interface SecondFactorJSON {
    /**
     * ClockDifferenceSeconds is how far the phone is ahead, if the first code
     * of a new app tells.
     */
    clock_difference_seconds?: number;
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    /**
     * Methods are the ways the user has: totp, recovery_code; or passkey, to sign
     * in with that instead of the password.
     */
    methods: string[];
    /** PasskeyHosts are the names of this server that the passkeys are for. */
    passkey_hosts?: string[];
    /**
     * Reason is missing, wrong, used (wait for the next code), locked
     * (Retry-After) or new_code_wrong (the first code of a new app).
     */
    reason: "missing" | "wrong" | "used" | "locked" | "new_code_wrong" | (string & {});
    /** ServerTime is to compare the clock of the phone with. */
    server_time: string;
}

export interface SecondFactorStatus {
    /** CreatedAt is when it was set up. */
    created_at?: string;
    enabled: boolean;
    recovery_codes_left: number;
    /** Required: the server asks for one, so it cannot be turned off. */
    required: boolean;
}

export interface Sentence {
    code: string;
    values?: Record<string, string>;
}

export interface ServerBackupJSON {
    bytes: number;
    last_at: string | null;
    overdue: boolean;
    warn_days: number;
}

export interface ServerChannelView {
    events: ("host.pending" | "host.approved" | "bulk_task.ended" | "terminal.opened" | "plugin.installed" | "plugin.upgraded" | "enrollment_token.created" | "inspection.ended" | "server.disk_low" | "account.new_admin" | "account.protection_removed" | "account.wide_token" | "account.new_network" | "account.failed_sign_ins" | (string & {}))[];
    host_events: boolean;
    kind: "json" | "slack" | "feishu" | "telegram" | "wecom" | "dingtalk" | "email" | "ntfy" | "gotify" | "bark" | "discord" | (string & {});
    least_severity?: "critical" | "high" | "medium" | "low" | "info" | (string & {});
    name: string;
}

export interface ServerCheck {
    /** About tells checks of the same name apart: a path, the name of a channel. */
    about?: string;
    /** AsOf is how old the fact is. A list sets it to now where it is zero. */
    as_of: string;
    /**
     * Cause is the Name of the check that has the reason for this one: while
     * that one is a problem too, this one does not count.
     */
    cause?: string;
    /**
     * Fix is what to do about it. <link> in its words leads to Link, a path
     * of the web UI or an https address.
     */
    fix?: ServerCheckText;
    link?: string;
    /**
     * Name is what is checked, such as "database". The web UI has its words
     * under admin:checks.name.
     */
    name: string;
    reason: ServerCheckText;
    /** Replica is the server that it is about, empty for all of them. */
    replica?: string;
    /** Since is when the state began, if that is known. */
    since?: string;
    state: ServerCheckState;
}

export type ServerCheckState = "ok" | "warning" | "problem" | "unknown" | (string & {});

export interface ServerCheckText {
    code: string;
    values?: Record<string, unknown>;
}

export interface ServerChecks {
    /** Checks are the rows, the worst first. */
    checks: ServerCheck[];
    /**
     * Problems are the warnings and problems. One with the same cause as
     * another does not count again.
     */
    problems: number;
    /** Unknown are those that could not be found out. */
    unknown: number;
}

export interface ServerDisk {
    free_bytes: number;
    holds: ("data" | "database" | "recordings" | (string & {}))[];
    /** Level is empty while there is enough room. */
    level: "" | "low" | "critical" | (string & {});
    /** Path is a directory of the server on it. */
    path: string;
    total_bytes: number;
    /** WarnBelowBytes is the free space below which level is low. */
    warn_below_bytes: number;
}

export interface ServerInfoResponse {
    /** CannotSave is absent while all is well. */
    cannot_save?: CannotSave;
    commit: string;
    /** Of one core: above 100 several are busy. */
    cpu_percent: number;
    date: string;
    /** Edition is absent in the open edition. */
    edition?: string;
    git_repo: string;
    /** Runtime stats — sampled per request. */
    goroutines: number;
    host_count?: number;
    live_host_count?: number;
    live_session_count?: number;
    mem_alloc_bytes: number;
    /** Network identity. */
    public_addr: string;
    /**
     * Counts over all projects, for global administrators only, and not for
     * their tokens for chosen projects.
     *
     * SessionCount stays as the legacy "live agent count" alias for
     * backwards-compat with older clients; new fields are
     * LiveSessionCount / TotalSessionCount and HostCount /
     * LiveHostCount.
     */
    session_count?: number;
    /** Process lifetime. */
    started_at: string;
    started_at_unix: number;
    total_session_count?: number;
    /** Build metadata. */
    version: string;
}

export interface ServerStorage {
    disks: ServerDisk[];
    /** Parts are what is in the data directory, the largest first. */
    parts: StoragePart[];
}

export interface Service {
    active: string;
    changed_at_unix?: number;
    /** How the main process ended the last time, and when. */
    exit_code?: number;
    exited_at_unix?: number;
    flags?: AuditFlag[];
    /** LastGoodUnix is the last LastGoodRun, also when systemd has forgotten it. */
    last_good_unix?: number;
    load?: string;
    looping_since_unix?: number;
    name: string;
    /** Recent are the automatic restarts within loopWindow. */
    recent_restarts?: Restarts[];
    /** Restarts counts the automatic ones. A manual start sets it to 0. */
    restarts?: number;
    result?: string;
    signal?: number;
    sub?: string;
    triggered_at_unix?: number;
    /** Triggers is what a timer starts: the result of the job is there. */
    triggers?: string;
    type: "service" | "timer" | (string & {});
}

export interface ServiceUsage {
    container?: boolean;
    cpu: number;
    memory: number;
    name: string;
}

export interface SessionEvent {
    alias: string;
    at: string;
    closed: boolean;
    host_id: string;
    hostname: string;
    session_id: string;
}

export interface SessionHost {
    alias: string;
    count: number;
    host_id: string;
    hostname: string;
}

export interface SessionHour {
    count: number;
    start: string;
}

export interface SessionStats {
    /** Hourly has one entry per hour, oldest first. */
    hourly: SessionHour[];
    /**
     * Live is the number of sessions connected now, whenever they were
     * opened, by the rule of a live session list.
     */
    live: number;
    /**
     * Recent are the last times one of those sessions was opened or
     * closed, newest first.
     */
    recent: SessionEvent[];
    since: string;
    /** TopHosts opened the most sessions since Since, most first. */
    top_hosts: SessionHost[];
    /** Total is the number of sessions opened since Since. */
    total: number;
}

export interface SessionView {
    alias?: string;
    connected_at: string;
    disconnected_at?: string;
    group_dispatch: boolean;
    host_id: string;
    /** Absent from a host's own list. */
    host_name?: string;
    id: string;
    ingress_addr: string;
    project_id: string;
    remote_addr?: string;
    remote_info?: Info;
    user?: string;
    version?: string;
}

export interface SetHostNoteBody {
    note: string;
}

export interface SetHostTagBody {
    key: string;
    value?: string;
}

export interface SetInventoryPolicyRequest {
    /**
     * Collect switches automatic (connect-time and scheduled)
     * collection per inventory kind ("environment", "command_history",
     * "ssh_audit", "auth_events", "autostart", "containers",
     * "credential_files", "network_security", "package_audit", "hardware", "developer_tools",
     * "git_repositories", "neighbours", "services", "backups", "vulnerabilities") and of resource usage
     * ("metrics", #553). An omitted kind is on for the first two (#461)
     * and left as it is for the others, which older
     * clients do not know.
     */
    collect?: Record<string, boolean>;
    /**
     * CollectEnv / CollectHistory are the older spelling of
     * Collect["environment"] / Collect["command_history"], used when
     * Collect omits that kind.
     */
    collect_env?: boolean;
    collect_history?: boolean;
    /**
     * Inherit removes the row: a host falls back to its project's
     * policy, a project to the default.
     */
    inherit?: boolean;
    mode?: "full" | "masked" | "disabled" | (string & {});
    redact_patterns?: string[];
}

export interface SetSecondFactorRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code is what the new app shows. */
    code: string;
    /** CurrentCode, of the old app or a recovery code, is needed for another app. */
    current_code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
    secret: string;
}

export interface SettingDescriptor {
    db?: unknown;
    default: unknown;
    description: string;
    effective: unknown;
    key: string;
    label: string;
    /** Options are the values of a choice. */
    options?: string[];
    section: string;
    /** "db" | "yaml" | "default" */
    source: "default" | "yaml" | "db" | (string & {});
    type: "duration_seconds" | "bool" | "string" | "int" | "string_list" | "choice" | (string & {});
    yaml?: unknown;
}

export interface SeverityCounts {
    critical: number;
    high: number;
    info: number;
    low: number;
    medium: number;
}

export interface ShareUsageRequest {
    share: boolean;
}

export interface SshPolicyRequest {
    enabled: boolean;
}

export interface SshPolicyResponse {
    enabled: boolean;
    /**
     * Recorded: a terminal of ssh that is opened now is recorded, as the terminals
     * of the web UI are.
     */
    recorded: boolean;
}

export interface SshauditFile {
    gid?: number;
    mode: number;
    path: string;
    sha256?: string;
    size?: number;
    uid?: number;
}

export interface SshauditSetting {
    file: string;
    keyword: string;
    line: number;
    match: string[] | null;
    shadowed: boolean;
    value: string;
}

export interface SshauditWarning {
    code: string;
    line?: number;
    message: string;
    path?: string;
}

export interface StartBackupRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
    /** Password encrypts the backup. The server does not keep it. */
    password: string;
    recordings?: boolean;
}

export interface StartRestoreRequest {
    secret: string;
    /** Size of the file in bytes. */
    size: number;
}

export interface StartResumableJobRequest {
    agent_id: string;
    method: string;
    pause_ms?: number;
    plugin_id: string;
    request?: Record<string, unknown>;
}

export interface StartUpgradeBatchRequest {
    /** AgentIDs to upgrade. Ignored when AllAffected is set. */
    agent_ids?: string[];
    /** AllAffected upgrades every host the summary lists. */
    all_affected?: boolean;
    channel?: string;
    /** MaxConcurrency lowers the server's cap; 0 keeps it. */
    max_concurrency?: number;
    /**
     * Selector is how the caller chose the agents, such as
     * "tag:env=prod"; recorded in the activity log only.
     */
    selector?: string;
    /** TargetVersion / Channel as for one agent. */
    target_version?: string;
}

export interface Statistics {
    /**
     * Ask: nobody has answered yet; or somebody agreed, and what is sent has
     * changed since.
     */
    ask: boolean;
    /** Available: this build knows where to send to. If not, the rest is empty. */
    available: boolean;
    /** Fields say what each field is for. */
    fields?: Reason[];
    /** Last is the last attempt to send one. */
    last?: Attempt;
    /** Message is what would be sent now. */
    message?: Message;
    /** Next is when the next message is sent. */
    next?: string;
    /** OffBy is what switched the statistics off in the configuration. */
    off_by?: "usage_statistics" | "do_not_track" | (string & {});
    /** Receiver is the name of the host that gets the messages. */
    receiver?: string;
    /** Sharing: an administrator switched it on. */
    sharing: boolean;
}

export interface StillReading {
    /** Read is what is read, as get_inventory_status names it. */
    read: string;
    /** SinceUnix may be before the request: somebody else asked for it. */
    reading_since_unix: number;
    /**
     * WaitingTaskID: all places of the server are taken, and it waits for one
     * as this task.
     */
    waiting_task_id?: string;
}

export interface StillReadingJSON {
    reading: StillReading;
}

export interface StoppedAgent {
    run_as?: string;
    /** StartCommand is run on the host, by the user RunAs. */
    start_command: string;
}

export interface StoppedInventory {
    hosts: StoppedInventoryHost[];
}

export interface StoppedInventoryHost {
    /** CollectedAtUnix is when the newest of it was collected. */
    collected_at_unix: number;
    host_id: string;
    hostname: string;
}

export interface StorageHostRef {
    alias: string;
    hostname: string;
    id: string;
    last_seen_at: string;
}

export interface StoragePart {
    bytes: number;
    /** Name: files are those of bulk tasks, agents the downloads for hosts. */
    name: "database" | "recordings" | "backups" | "agents" | "plugins" | "files" | "other" | (string & {});
}

export interface SupervisedJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    supervisor: AgentSupervisor;
}

export interface SysInfoResponse {
    /**
     * What this agent binary can run (#406). Set by the agent itself,
     * not by the sys-info plugin, and set even when `error` is: the
     * server needs it to decide which plugin versions it may push, and
     * a missing sys-info plugin is one of the things it then fixes.
     * Absent on agents built before #406; the server treats those as
     * "legacy" (see internal/plugincompat).
     */
    agent_support?: AgentSupport;
    arch?: string;
    bios_vendor?: string;
    bios_version?: string;
    /** Uptime / boot. */
    boot_time_unix?: number;
    /** short git SHA, from pkg/version.Commit */
    build_commit?: string;
    /** RFC3339, from pkg/version.Date */
    build_date?: string;
    /**
     * Agent build identity, mirrors EnrollRequest fields. Sent on
     * every SysInfo refresh so the host row stays in sync across
     * self-upgrades / manual binary swaps.
     */
    build_version?: string;
    /**
     * Raw SMBIOS chassis type as a string (DMTF spec 3.3.4.1), e.g. "10"
     * (Notebook), "23" (Rack Mount). Empty when unavailable.
     */
    chassis_type?: string;
    /**
     * Container runtime when machine_type=="container": "docker" |
     * "kubepods" | "containerd" | "lxc" | "podman" | "wsl" | "".
     */
    container_runtime?: string;
    cpu_mhz?: number;
    /** brand string of CPU 0 */
    cpu_model?: string;
    cpu_percent?: number;
    /** Identity. */
    current_user?: string;
    /** Networking (rich). */
    default_gateway?: string;
    disk_total?: number;
    disk_used?: number;
    /** Disks (rich). */
    disks?: DiskPartition[];
    error?: string;
    /**
     * Graphics adapters. Static fields populated via /sys or WMI on all
     * platforms; runtime stats (utilization, VRAM used) come from
     * nvidia-smi when it's on PATH.
     */
    gpus?: GPUInfo[];
    /** What tells the machine below the system. Set by the agent itself. */
    hardware?: MachineHardware;
    hostname?: string;
    interfaces?: NetworkInterface[];
    kernel_version?: string;
    /** Load (Linux/macOS). Zero on Windows. */
    load1?: number;
    load15?: number;
    load5?: number;
    machine_id?: string;
    /**
     * Coarse classification of what the agent runs on. One of:
     * "container" | "vm" | "bare_metal" | "laptop" | "desktop" | "unknown".
     * Derived agent-side from container markers (cgroup, /.dockerenv),
     * gopsutil's VirtualizationSystem, and the SMBIOS chassis type.
     */
    machine_type?: string;
    /** Memory breakdown. */
    mem_available?: number;
    mem_free?: number;
    mem_total?: number;
    mem_used?: number;
    /**
     * Deprecated: prefer `interfaces`. Kept for wire compat: keyed by
     * interface name, value is a comma-separated CIDR list.
     */
    network_interfaces?: Record<string, string>;
    /** Hardware. */
    num_cpu?: number;
    /** physical core count (0 if unknown) */
    num_cpu_physical?: number;
    os?: string;
    /** Platform identification. */
    platform?: string;
    /** "debian", "rhel", "bsd", ... */
    platform_family?: string;
    /** "22.04", "14.1", "10.0.19045", ... */
    platform_version?: string;
    /** source IP chosen for an outbound route */
    primary_ip?: string;
    primary_mac?: string;
    /** Process / user session count. */
    process_count?: number;
    /** e.g. "PowerEdge R740", "MacBookPro18,1" */
    product_name?: string;
    /** e.g. "Dell Inc.", "Apple Inc." */
    product_vendor?: string;
    /** mirrors EnrollRequest.protocol_version */
    protocol_version?: number;
    /** All public addresses found, the two above first of their family. */
    public_addresses?: PublicAddress[];
    /** legacy single-family probe; kept for older agents */
    public_ip?: string;
    /**
     * The public address of each family, "" if none was found. A new agent
     * fills these; the server copies one of them to public_ip.
     */
    public_ipv4?: string;
    public_ipv6?: string;
    /** When the snapshot was captured, agent-side wall clock. */
    sampled_at_unix?: number;
    swap_total?: number;
    swap_used?: number;
    /** IANA tz name, e.g. "Asia/Shanghai" */
    timezone?: string;
    uptime_seconds?: number;
    /** Logged-in users. */
    users?: UserSession[];
    /** "kvm", "docker", "wsl", "" (bare metal) */
    virtualization?: string;
}

export interface System {
    bios_date?: string;
    bios_vendor?: string;
    bios_version?: string;
    board?: string;
    board_serial?: string;
    board_vendor?: string;
    board_version?: string;
    chassis_serial?: string;
    chassis_type?: number;
    product?: string;
    serial?: string;
    uuid?: string;
    vendor?: string;
    version?: string;
}

export interface SystemPluginInfo {
    arch_targets?: string[];
    author?: string;
    /**
     * Capabilities uses the typed CapabilityID (encodes as plain
     * strings in JSON since CapabilityID is string-derived) so
     * the reconciler — the only Go-side consumer — gets compile-
     * time safety against unknown families. The TS-side
     * SystemPlugin.capabilities continues to receive the same
     * `["fs.read", ...]` shape.
     */
    capabilities: CapabilityID[];
    description?: string;
    id: string;
    license?: string;
    name: string;
    /** Optional: a host has it only if somebody chose it. */
    optional: boolean;
    /**
     * OSTargets / ArchTargets mirror manifest.runtime.os_targets /
     * arch_targets. Empty slice = all platforms. Surfaced to the
     * wizard so the picker can grey-out plugins that don't apply
     * to the host being enrolled, and consumed by the reconciler
     * to skip incompatible plugins for an already-enrolled agent.
     */
    os_targets?: string[];
    /** Scopes says what each of them reaches: paths, commands, hosts. */
    scopes: CapabilityScope[];
    /**
     * Streams reflects which v2pb.StreamType values this plugin
     * claims. Useful for the picker to surface "this plugin owns
     * file_read" without needing the wizard to know the manifest
     * shape.
     */
    streams?: string[];
    version: string;
}

export interface SystemPluginsResponse {
    plugins: SystemPluginInfo[];
}

export interface TakeAlertsRequest {
    /** IDs are 1 to 200 alert ids. */
    ids: string[];
    /** TakeOver takes also those that somebody else has. */
    take_over?: boolean;
}

export interface TakenAlerts {
    /** Others are those that somebody else has. They stayed as they are. */
    others: AlertHolder[];
    taken: number;
}

export interface TargetExistsJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    target: UploadTarget;
}

export interface TaskItems {
    done: number;
    total: number;
}

export interface TemplateProblem {
    line: number;
    part: "title" | "text" | (string & {});
    reason: "syntax" | "not_allowed" | "unknown_field" | "field_off" | "too_long" | (string & {});
    /** Setting is the one that field_off needs. */
    setting?: "addresses" | "people" | "note" | (string & {});
    /**
     * What is the field, what is not allowed, the most characters, or for syntax
     * what the parser says, in English.
     */
    what: string;
}

export interface TerminalSignInResponse {
    /** ExpiresAt is the latest end. It ends sooner when it is not used for a day. */
    expires_at: string;
    /** Token is for the operations on terminals only, and is shown only here. */
    token: string;
    token_id: string;
    username: string;
}

export interface Text {
    en: string;
    zh: string;
}

export interface TimelineConnection {
    online: boolean;
    session: SessionView;
}

export interface TimelineRow {
    activity?: ActivityView;
    after_us?: number;
    alert?: AlertView;
    at_us: number;
    change?: InventoryChangeView;
    /** Clock is whose time that is. The clock of a host can be wrong. */
    clock: "host" | "server" | (string & {});
    command?: HistoryEntry;
    connection?: TimelineConnection;
    login?: AuthEventView;
    source: "changes" | "logins" | "failed_logins" | "commands" | "connections" | "alerts" | "platypus" | (string & {});
    /**
     * Time says what AtUs is: when it happened, or when a collection first
     * saw it. It then happened before that, and after AfterUs if that is known.
     */
    time: "occurred" | "seen" | (string & {});
}

export interface TimelineSource {
    /** Allowed: the caller may read it. Shown: it was asked for, too. */
    allowed: boolean;
    /** Permissions for alerts the caller does not see. */
    also_needs?: string[];
    /** Limited are those of which the host has more than is compared. */
    limited?: ("autostart" | "containers" | "credential_files" | "developer_tools" | "environment" | "git_repositories" | "hardware" | "network_security" | "package_audit" | "ssh_audit" | (string & {}))[];
    /**
     * Needs is the permission it takes. AlsoNeeds are those of alerts that
     * the caller lacks; alerts of these kinds are not shown.
     */
    needs: string;
    /**
     * NotCollected are the inventory kinds of changes that nothing was
     * collected of, so that their changes are not known.
     */
    not_collected?: ("autostart" | "containers" | "credential_files" | "developer_tools" | "environment" | "git_repositories" | "hardware" | "network_security" | "package_audit" | "ssh_audit" | (string & {}))[];
    shown: boolean;
    /** SinceUs is how far back it goes, absent when it has nothing. */
    since_us?: number;
    source: "changes" | "logins" | "failed_logins" | "commands" | "connections" | "alerts" | "platypus" | (string & {});
}

export interface Tool {
    arch?: string;
    /**
     * Default: the plain name of the tool leads here, unless a shell
     * changes PATH.
     */
    default: boolean;
    /** Package and PackageVersion are set for the source package. */
    package?: string;
    package_version?: string;
    path: string;
    source: string;
    tool: string;
    user: string;
    /** Version is empty when no file says it. */
    version: string;
}

export interface TopologyHistory {
    /**
     * Counts is set if more than 5000 links began: how many in each of 300 equal
     * parts of the time. Links has only those from before then; ask for less time.
     */
    counts?: number[];
    /**
     * Cut are the hosts that began more than 200 links in the time. Links has only
     * the newest 200 of each, and nothing of these hosts from before.
     */
    cut?: string[];
    from: string;
    /**
     * Links are the last one that each host had begun before from, and those that
     * began until to, by host and then by time.
     */
    links: PastLink[];
    /** Networks are those of the hosts now, by host id, as far as known. */
    networks: Record<string, string>;
    to: string;
}

export interface TopologyLink {
    a: string;
    b: string;
    /** RTTNs is from B to the server and back, also if A is a host between. */
    rtt_ns?: number;
    /**
     * ThroughAnother: B is connected through a host that you do not see, and A is
     * the server.
     */
    through_another?: boolean;
    up: boolean;
}

export interface TopologyLinkTraffic {
    from_host: number;
    /** NodeID is the host's node in the topology. */
    node_id: string;
    /** Bytes per second. */
    to_host: number;
}

export interface TopologyMachine {
    approval_status: "approved" | "pending" | "rejected" | (string & {});
    fingerprint: string;
    first_seen_at: string;
    host_id: string;
    hostname?: string;
    last_seen_at: string;
    machine_id?: string;
    online: boolean;
    os?: string;
    /** PrimaryAlias, Online and ApprovalStatus are those of the host list. */
    primary_alias?: string;
    project_id: string;
    sessions: TopologySession[];
    sys_info?: TopologySysInfo;
    /**
     * Usage is what the host uses now. Absent while it is offline and when
     * its usage is not recorded.
     */
    usage?: HostUsageNow;
    /**
     * Waiting: it is not online as the server had stopped, and has a minute to
     * connect again from when the first host was back.
     */
    waiting?: boolean;
}

export interface TopologyNode {
    host_id?: string;
    /** "self" | "agent" | "unknown" */
    kind: "agent" | "self" | "unknown" | (string & {});
    node_id: string;
    project_id?: string;
}

export interface TopologySession {
    active: boolean;
    connected_at: string;
    disconnected_at?: string;
    hash?: string;
    id: string;
    remote_addr?: string;
    remote_info?: Info;
    user?: string;
    version?: string;
}

export interface TopologySnapshot {
    generated_at: string;
    links: TopologyLink[];
    machines: TopologyMachine[];
    mesh_nodes: TopologyNode[];
    project_id: string;
}

export interface TopologySysInfo {
    cpu_percent?: number;
    kernel_version?: string;
    mem_percent?: number;
    mem_total_bytes?: number;
    mem_used_bytes?: number;
    os_distribution?: string;
    platform?: string;
    platform_version?: string;
    sampled_at_unix?: number;
    uptime_seconds?: number;
}

export interface TopologyTraffic {
    /**
     * Known is false while the server cannot tell: at the first question for
     * a while, and when several server replicas hold the agents' links.
     */
    known: boolean;
    /** Links are those with more than 1 KiB/s; the others are quiet. */
    links: TopologyLinkTraffic[];
}

export interface TransferItem {
    bytes_transferred: number;
    direction: string;
    error_message?: string;
    finished_at?: string;
    format: string;
    host_id: string;
    host_name?: string;
    id: string;
    kind: string;
    /** Origin is terminal or desktop for a file that was dropped there. */
    origin?: string;
    paths: string[];
    project_id: string;
    started_at: string;
    status: string;
    total_bytes: number;
    /** Upload is set for an upload in parts that has not ended. */
    upload?: TransferUpload;
    user_id: string;
    wire_bytes: number;
}

export interface TransferListResponse {
    items: TransferItem[];
    /** NextCursor is the cursor of the next page; absent on the last. */
    next_cursor?: string;
}

export interface TransferUpload {
    error?: string;
    expires_at: string;
    /** Name of the file on the side of who uploads it. */
    file_name: string;
    /** When the last part came. */
    last_active_at: string;
    part_size: number;
    received: number;
    /** open, finishing or target_changed. */
    state: string;
}

export interface TrustPublisherRequest {
    name?: string;
    pubkey: string;
}

export interface TunnelPolicyRequest {
    enabled: boolean;
    targets: string[];
}

export interface TunnelPolicyResponse {
    enabled: boolean;
    /** ServerEnabled is the switch of the server; both must be on. */
    server_enabled: boolean;
    targets: TunnelTarget[];
}

export interface TunnelResponse {
    host_id: string;
    hostname: string;
    id: string;
    mode: "ports" | "socks" | (string & {});
    started_at: string;
    user_id: string;
    username: string;
}

export interface TunnelTarget {
    metadata: boolean;
    target: string;
}

export interface USB {
    address: string;
    product?: string;
    product_id?: string;
    serial?: string;
    speed_mbps?: string;
    vendor?: string;
    vendor_id?: string;
}

export interface UninstallRequest {
    purge_state?: boolean;
}

export interface UnlockRestoreRequest {
    /** Password of the backup, empty for one without. */
    password: string;
}

export interface Unread {
    path: string;
    reason: string;
}

export interface Update {
    advisory?: string;
    arch?: string;
    available: string;
    installed?: string;
    name: string;
    repository?: string;
    security: "yes" | "no" | "not_marked" | (string & {});
    severity?: string;
}

export interface UpdateProjectRequest {
    ai_summaries_enabled?: boolean;
    log_forward_level?: string;
}

export interface UpdateRecordingRequest {
    title: string;
}

export interface UpdateRoleRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    description?: string;
    is_global?: boolean;
    is_project?: boolean;
    /**
     * Pointer-typed so a missing field stays unchanged. The
     * permissions slice is required if present (empty list = strip
     * everything, allowed for non-admin roles).
     */
    name?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
    permissions?: string[];
}

export interface UpdateUserRequest {
    /** AccountPassword is that of the caller. */
    account_password?: string;
    /** Code of the caller's second factor, or a recovery code, if they have one. */
    code?: string;
    /**
     * Passkey is what the browser answered to the options of
     * /account/passkeys/confirm, in place of both.
     */
    passkey?: Record<string, unknown>;
    password?: string;
    /** RemovePasskeys removes all passkeys of the user with the new password. */
    remove_passkeys?: boolean;
    role?: string;
}

export interface Updates {
    installed_unix?: number;
    /** Listed is lower than Total when there are too many. */
    listed: number;
    manager?: string;
    not_marked?: number;
    /** RefreshedUnix is 0 when not known. */
    refreshed_unix?: number;
    repository?: string;
    security: "known" | "partly_known" | "not_known" | (string & {});
    security_reason?: string;
    security_total?: number;
    total?: number;
    unknown?: string;
}

export interface UpgradeBatch {
    channel: string;
    created_at_ms: number;
    done: boolean;
    finished_at_ms?: number;
    id: string;
    items: UpgradeBatchItem[];
    max_concurrency: number;
    project_id: string;
    target_version: string;
}

export interface UpgradeBatchItem {
    agent_id: string;
    bytes_done?: number;
    bytes_total?: number;
    error_code?: string;
    error_message?: string;
    finished_at_ms?: number;
    host_id: string;
    hostname: string;
    phase?: string;
    resolved_version?: string;
    started_at_ms?: number;
    state: string;
}

export interface UpgradeOutcome {
    bytes_done?: number;
    bytes_total?: number;
    error_code?: string;
    error_message?: string;
    /** last phase observed */
    phase: string;
    resolved_version?: string;
    /** "exited" | "failed" | "in_progress" | "unknown" */
    status: "exited" | "failed" | "in_progress" | "unknown" | (string & {});
}

export interface UpgradeRequest {
    channel?: string;
    /**
     * optional is for the API description. omitempty would say so too, but
     * this is also stored as the request of a bulk task, which has both.
     */
    target_version?: string;
}

export interface UpgradeResponse {
    bytes_done?: number;
    bytes_total?: number;
    error_code?: string;
    error_message?: string;
    /** last phase observed */
    phase: string;
    resolved_version?: string;
    /** "exited" | "failed" | "in_progress" | "unknown" */
    status: "exited" | "failed" | "in_progress" | "unknown" | (string & {});
}

export interface UpgradeSummary {
    /**
     * AffectedHosts = hosts listed below: held back or outdated, and of
     * a platform the build exists for.
     */
    affected_hosts: number;
    held_back_hosts: number;
    /**
     * HeldBackPluginCount is the number of distinct plugins held back
     * on at least one host for want of an agent upgrade.
     */
    held_back_plugin_count: number;
    held_back_plugins: HeldBackPlugin[];
    /** Affected hosts only. */
    hosts: UpgradeSummaryHost[];
    /**
     * LatestAgentVersion is the distributor's current agent build; ""
     * when none is published (then no host counts as outdated).
     */
    latest_agent_version: string;
    online_affected_hosts: number;
    outdated_hosts: number;
}

export interface UpgradeSummaryHost {
    agent_id: string;
    blocks: PluginInstallBlock[];
    build_version: string;
    /**
     * HeldBack: at least one plugin version waits for an agent
     * upgrade on this host.
     */
    held_back: boolean;
    host_id: string;
    hostname: string;
    /**
     * LegacyAgent: the agent never advertised what it can run (built
     * before #406).
     */
    legacy_agent: boolean;
    online: boolean;
    /** Outdated: build_version is older than LatestAgentVersion. */
    outdated: boolean;
}

export interface UploadFinishBody {
    /** Replace the target although it appeared or changed meanwhile. */
    replace?: boolean;
}

export interface UploadPositionJSON {
    /** Code says it for programs, and is stable. */
    code: Code;
    /** Error says what went wrong, for people. It may change. */
    error: string;
    upload: UploadStatus;
}

export interface UploadStartBody {
    /**
     * Instead of path: the transfer ID of your upload that has ended. This one is
     * for the same path and the same user of the host.
     */
    again?: string;
    /** From drop_place: writes as the user of the host that it is for. */
    drop_ticket?: string;
    /** Name of the file on your side, to recognise it when you go on. */
    file_name?: string;
    /**
     * Instead of path: a folder on the host, and the file in it, with / between
     * folders. The names in it are checked.
     */
    folder?: string;
    /** Create missing directories. */
    mkdirs?: boolean;
    name?: string;
    /** Absolute path on the host. */
    path: string;
    /** Replace the file if there is one. */
    replace?: boolean;
    /** Size of the file in bytes. */
    size: number;
}

export interface UploadStatus {
    /**
     * Chain is the checksum of what was received, in hex: 32 zero bytes,
     * then for each part SHA-256(chain before + SHA-256(part)).
     */
    chain?: string;
    /** Error is why the last finish, or the whole upload, failed. */
    error?: string;
    expires_at?: string;
    part_size?: number;
    /** Received bytes are on the host; the next part starts there. */
    received: number;
    size: number;
    /**
     * State of a running upload: open, finishing, or target_changed
     * (finish again with replace, or cancel).
     */
    state?: string;
    /** Status is the transfer's: running until the upload has ended. */
    status: string;
    target?: UploadTarget;
    transfer_id: string;
}

export interface UploadTarget {
    /**
     * LinkTo is set when the path itself is a link: the file it leads to,
     * which is the one that is replaced.
     */
    link_to?: string;
    modified_at: string;
    size: number;
}

export interface UpsertEnrollmentPresetRequest {
    auto_approve?: boolean;
    description?: string;
    max_uses?: number;
    name: string;
    pat_description?: string;
    pat_max_uses?: number;
    plugin_specs?: PluginSpec[];
    server_endpoint?: string;
    target_arch?: string;
    target_os?: string;
    ttl_seconds?: number;
}

export interface UserBody {
    id: string;
    role: string;
    username: string;
}

export interface UserListing {
    id: string;
    /** JoinedByLink is there for a user who joined with an invitation link. */
    joined_by_link?: JoinedByLink;
    /** OtherProjects counts the user's projects the caller cannot see. */
    other_projects: number;
    /** Passkeys is how many the user has. */
    passkeys: number;
    /** Those the caller can see. */
    projects: UserProject[];
    role: string;
    /** SecondFactor says whether signing in takes a code too. */
    second_factor: boolean;
    username: string;
}

export interface UserProject {
    /** EndsAt is when the access ends by itself, if it does. */
    ends_at?: string;
    /**
     * HostTags are the tags that a host must all have for the member to see it.
     * Left out for somebody who sees only some hosts themselves.
     */
    host_tags?: string[];
    id: string;
    /** Limited: only some of the project's hosts. */
    limited?: boolean;
    name: string;
    role: string;
}

export interface UserProjectRole {
    /** EndsAt is when the access ends by itself. Without it, it has no end. */
    ends_at?: string;
    /**
     * HostTags let the user see only hosts that have all of these tags, each
     * "key" or "key=value". Without them, every host.
     */
    host_tags?: string[];
    project_id: string;
    role: string;
}

export interface UserSession {
    host?: string;
    started_at?: number;
    terminal?: string;
    user?: string;
}

export interface V2RPCExecBody {
    args?: string[];
    command: string;
    cwd?: string;
    env?: Record<string, string>;
    /** Raw asks for the output byte by byte, in stdout_base64 and stderr_base64. */
    raw?: boolean;
    timeout_ms?: number;
}

export interface VersionResponse {
    commit: string;
    date: string;
    /** Edition is absent in the open edition. */
    edition?: string;
    version: string;
}

export interface Vulnerabilities {
    can_mark: boolean;
    /** Counts, Total and Packages are over all pages and without what is expected. */
    counts: SeverityCounts;
    /** Enabled: an admin turned the comparison on. Else the rest is empty. */
    enabled: boolean;
    expected: number;
    host?: HostVulnerabilityCheck;
    next_cursor?: string;
    packages: VulnerablePackage[];
    sources: VulnerabilitySource[];
    /** States counts all hosts of the project. */
    states: Record<string, number>;
    total: number;
    vulnerabilities: OperationsVulnerability[];
}

export interface VulnerabilitySource {
    checked_unix?: number;
    /** Error is for those who can change the settings of the server. */
    error?: string;
    failed: boolean;
    id: string;
    name: string;
    /**
     * ReadUnix is when a new file was last read, CheckedUnix when the server last
     * asked for one.
     */
    read_unix?: number;
    releases: string[];
}

export interface VulnerableHost {
    expected?: ProblemExpected;
    fixed?: string;
    host_id: string;
    hostname: string;
    installed: string;
    pro?: string;
    services?: string[];
    severity?: "critical" | "high" | "medium" | "low" | (string & {});
    since_unix?: number;
    /** Waits: installed is the version before the update. */
    waits?: "host" | "services" | (string & {});
}

export interface VulnerableHosts {
    hosts: VulnerableHost[];
    next_cursor?: string;
}

export interface VulnerablePackage {
    counts: SeverityCounts;
    package: string;
    total: number;
}

export interface WatchedFiles {
    files: FileVersionView[];
    next_cursor?: string;
}

export interface WsTicketResponse {
    ticket: string;
}
