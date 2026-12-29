import { type TextKey, locale, t } from "@/i18n";
import type { AlertItem, AlertKind, AlertRuleParams, ChannelEvent, ChannelKind, Severity } from "@/lib/api";
import { severityLabel } from "@/lib/severity";

interface Kind {
    /** The view of the host that has what an alert is about. */
    view?: string;
    /** Its alerts are about a script and no host. */
    noHost?: boolean;
    /** When a rule opens an alert, as a sentence. */
    when: (p: AlertRuleParams) => string;
    /** The parameters it has, as in the built-in rule. */
    params: AlertRuleParams;
    severity: Severity;
}

/** The least severity of a rule, for the sentence that says when it opens an alert. */
const orWorse = ({ min_severity = "info" }: AlertRuleParams) => ({
    severity: t(min_severity === "critical" ? "alerts:severity.only" : "alerts:severity.orWorse", { severity: severityLabel(min_severity) }),
});

type Metric = NonNullable<AlertRuleParams["metric"]>;

/** What a rule on usage can watch, with the limits to start from. */
export const METRICS: Readonly<Record<Metric, { limits: AlertRuleParams }>> = {
    disk: { limits: { limit_percent: 90, high_min: 15 } },
    memory: { limits: { limit_percent: 90, high_min: 15 } },
    cpu: { limits: { limit_percent: 90, high_min: 15 } },
    memory_pressure: { limits: { limit_percent: 10, high_min: 5 } },
};

const usageWhen = ({ metric = "disk", limit_percent = 0, high_min = 0 }: AlertRuleParams): string =>
    t(`alerts:usageWhen.${metric}`, { count: high_min, limit: limit_percent, end: limit_percent - 2 });

/** What a rule about new items can tell of. */
export const NEW_ITEMS: readonly AlertItem[] = ["entry", "container", "port", "program"];

function newItemWhen({ items = [] }: AlertRuleParams): string {
    const names = items.map((i) => t(`alerts:item.${i}`).toLowerCase());
    return t("alerts:when.item_new", { items: new Intl.ListFormat(locale("en"), { type: "disjunction" }).format(names) });
}

// The kinds of alert rules, in the order of the built-in ones.
export const ALERT_KINDS: Readonly<Record<AlertKind, Kind>> = {
    ssh_key_added: {
        view: "ssh",
        when: () => t("alerts:when.ssh_key_added"),
        params: {},
        severity: "high",
    },
    login_after_failures: {
        view: "logins",
        when: ({ failures = 0, window_min = 0 }) => t("alerts:when.login_after_failures", { failures, count: window_min }),
        params: { failures: 10, window_min: 60 },
        severity: "critical",
    },
    finding_new: {
        view: "security",
        when: (p) => t("alerts:when.finding_new", orWorse(p)),
        params: { min_severity: "high" },
        severity: "high",
    },
    login_failures: {
        view: "logins",
        when: ({ failures = 0, window_min = 0 }) => t("alerts:when.login_failures", { failures, count: window_min }),
        params: { failures: 50, window_min: 10 },
        severity: "medium",
    },
    host_offline: {
        view: "info",
        when: ({ offline_min = 0 }) => t("alerts:when.host_offline", { count: offline_min }),
        params: { offline_min: 15 },
        severity: "medium",
    },
    host_indirect: {
        view: "info",
        when: () => t("alerts:when.host_indirect"),
        params: {},
        severity: "low",
    },
    usage_high: {
        view: "usage",
        when: usageWhen,
        params: { metric: "disk", ...METRICS.disk.limits },
        severity: "medium",
    },
    disk_filling: {
        view: "usage",
        when: ({ within_days = 0 }) => t("alerts:when.disk_filling", { count: within_days }),
        params: { within_days: 7 },
        severity: "medium",
    },
    oom_kill: {
        view: "usage",
        when: () => t("alerts:when.oom_kill"),
        params: {},
        severity: "medium",
    },
    item_new: {
        view: "timeline",
        when: newItemWhen,
        params: { items: ["entry", "container", "port"] },
        severity: "medium",
    },
    host_health: {
        view: "hardware",
        when: (p) => t("alerts:when.host_health", orWorse(p)),
        params: { min_severity: "high" },
        severity: "high",
    },
    service_failed: {
        view: "services",
        when: (p) => t("alerts:when.service_failed", orWorse(p)),
        params: { min_severity: "medium" },
        severity: "high",
    },
    backup_problem: {
        view: "backups",
        when: (p) => t("alerts:when.backup_problem", orWorse(p)),
        params: { min_severity: "medium" },
        severity: "high",
    },
    vulnerability_new: {
        view: "vulnerabilities",
        when: (p) => t("alerts:when.vulnerability_new", orWorse(p)),
        params: { min_severity: "high" },
        severity: "high",
    },
    file_changed: {
        view: "file-integrity",
        when: (p) => t("alerts:when.file_changed", orWorse(p)),
        params: { min_severity: "high" },
        severity: "high",
    },
    machine_changed: {
        view: "timeline",
        when: () => t("alerts:when.machine_changed"),
        params: {},
        severity: "medium",
    },
    script_failed: {
        noHost: true,
        when: () => t("alerts:when.script_failed"),
        params: {},
        severity: "medium",
    },
};

/** The kinds to choose from. */
export const alertKindOptions = () => (Object.keys(ALERT_KINDS) as AlertKind[]).map((value) => ({ value, label: t(`alerts:kind.${value}`) }));

/** Only for channels of the server, and on in a new one. */
export const SERVER_DISK_LOW = "server.disk_low" satisfies ChannelEvent;

/** Accounts and rights: only for channels of the server, and on in a new one. */
export const ACCOUNT_EVENTS: readonly ChannelEvent[] = [
    "account.new_admin",
    "account.protection_removed",
    "account.wide_token",
    "account.new_network",
    "account.failed_sign_ins",
];

/** What a channel can be told of beside alerts and ACCOUNT_EVENTS. */
export const CHANNEL_EVENTS: readonly ChannelEvent[] = [
    "host.pending",
    "host.approved",
    "bulk_task.ended",
    "terminal.opened",
    "plugin.installed",
    "plugin.upgraded",
    "enrollment_token.created",
    "inspection.ended",
    SERVER_DISK_LOW,
];

/** Which alerts a channel of the server gets. */
export function alertsFrom(least: string): string {
    if (least === "info") return t("alerts:serverChannels.allAlerts");
    return t(least === "critical" ? "alerts:serverChannels.only" : "alerts:serverChannels.from", { severity: severityLabel(least) });
}

/** An event in the words of the form; a newer server may have others. */
export const eventLabel = (event: ChannelEvent) => ([...CHANNEL_EVENTS, ...ACCOUNT_EVENTS].includes(event) ? t(`alerts:event.${event}`) : event);

/** A setting of a channel, as the form asks for it. */
export interface ChannelSetting {
    name: string;
    readonly label: string;
    hint: TextKey;
    /** What it adds to messages about hosts, in few words. */
    adds?: TextKey;
    placeholder?: string;
    optional?: boolean;
    /** It is hidden while it is typed. */
    secret?: boolean;
    /** The channel's target shows it, or a part of it. */
    target?: boolean;
    /** The channel's target is its whole value, so it can be edited. */
    shown?: boolean;
    /** It is a switch, "true" when it is on. */
    onOff?: boolean;
}

interface ChannelKindInfo {
    readonly label: string;
    settings: readonly ChannelSetting[];
    /** How to get the settings, step by step. */
    help?: readonly TextKey[];
}

type More = Pick<ChannelSetting, "placeholder" | "optional" | "secret" | "target" | "shown" | "onOff" | "adds">;

// The labels are in the language of the moment they are read.
const setting = (name: string, label: TextKey, hint: TextKey, more: More): ChannelSetting => ({
    name,
    get label() {
        return t(label);
    },
    hint,
    ...more,
});

const url = (hint: TextKey, placeholder = "https://") => setting("url", "alerts:setting.url", hint, { placeholder, target: true });

const signingKey = (hint: TextKey) => setting("signing_key", "alerts:setting.signingKey", hint, { optional: true, secret: true });

const channel = (kind: ChannelKind, settings: readonly ChannelSetting[], help?: readonly TextKey[]): ChannelKindInfo => ({
    get label() {
        return t(`alerts:channelKind.${kind}`);
    },
    settings: [...settings, ...ABOUT_HOSTS],
    help,
});

/** The setting that has messages say more about their hosts. */
export const HOST_DETAILS = "host_details";

/** The setting that has messages name IP addresses. */
export const ADDRESSES = "addresses";

/** What messages about a host say only when it is chosen; the dialog shows them below what they add to. */
export const ABOUT_HOSTS: readonly ChannelSetting[] = [
    setting(ADDRESSES, "alerts:setting.addresses", "alerts:hint.addresses", { adds: "alerts:content.addresses", optional: true, onOff: true }),
    setting("people", "alerts:setting.people", "alerts:hint.people", { adds: "alerts:content.people", optional: true, onOff: true }),
    setting("note", "alerts:setting.note", "alerts:hint.note", { adds: "alerts:content.note", optional: true, onOff: true }),
];

/** The setting that gives the weekly summary its PDF; WeeklySummary shows it. */
export const WEEKLY_REPORT = "weekly_report";

export const CHANNEL_KINDS: Record<ChannelKind, ChannelKindInfo> = {
    slack: channel("slack", [url("alerts:hint.slackUrl")]),
    feishu: channel("feishu", [url("alerts:hint.feishuUrl"), signingKey("alerts:hint.feishuKey")]),
    telegram: channel(
        "telegram",
        [
            setting("bot_token", "alerts:setting.botToken", "alerts:hint.stored", { placeholder: "123456789:AAE…", secret: true }),
            setting("chat_id", "alerts:setting.chatId", "alerts:hint.chatId", { placeholder: "-1001234567890", target: true }),
            setting("topic_id", "alerts:setting.topicId", "alerts:hint.topicId", { optional: true }),
        ],
        ["alerts:help.telegramBot", "alerts:help.telegramGroup", "alerts:help.telegramChat"],
    ),
    wecom: channel("wecom", [url("alerts:hint.botUrl")], ["alerts:help.wecom"]),
    dingtalk: channel(
        "dingtalk",
        [url("alerts:hint.botUrl"), signingKey("alerts:hint.dingtalkKey")],
        ["alerts:help.dingtalkBot", "alerts:help.dingtalkSigning", "alerts:help.dingtalkOther"],
    ),
    email: channel("email", [
        // i18n-ignore: example addresses
        setting("recipients", "alerts:setting.recipients", "alerts:hint.recipients", { placeholder: "ops@example.com, oncall@example.com", shown: true }),
        setting(WEEKLY_REPORT, "alerts:setting.weeklyReport", "alerts:hint.weeklyReport", { optional: true, onOff: true }),
    ]),
    discord: channel("discord", [url("alerts:hint.webhookUrl")], ["alerts:help.discord"]),
    ntfy: channel(
        "ntfy",
        [
            url("alerts:hint.ntfyUrl", "https://ntfy.sh"),
            setting("topic", "alerts:setting.topic", "alerts:hint.ntfyTopic", { secret: true }),
            setting("token", "alerts:setting.accessToken", "alerts:hint.ntfyToken", { optional: true, secret: true }),
        ],
        ["alerts:help.ntfyTopic", "alerts:help.ntfyOpen"],
    ),
    gotify: channel(
        "gotify",
        [
            url("alerts:hint.gotifyUrl", "https://gotify.example.com"),
            setting("token", "alerts:setting.applicationToken", "alerts:hint.stored", { secret: true }),
        ],
        ["alerts:help.gotify"],
    ),
    bark: channel(
        "bark",
        [
            url("alerts:hint.barkUrl", "https://api.day.app"),
            setting("device_key", "alerts:setting.deviceKey", "alerts:hint.stored", { secret: true }),
        ],
        ["alerts:help.barkKey", "alerts:help.barkCritical"],
    ),
    json: channel("json", [
        url("alerts:hint.jsonUrl"),
        signingKey("alerts:hint.jsonKey"),
        setting(HOST_DETAILS, "alerts:setting.hostDetails", "alerts:hint.hostDetails", { adds: "alerts:content.hostDetails", optional: true, onOff: true }),
    ]),
};

/** Its alerts have the severity of their finding, so its rules have none. */
export const severityOfFinding = (kind: string) => "min_severity" in (kindOf(kind)?.params ?? {});

/** kindOf also answers for a kind of a newer server. */
export const kindOf = (kind: string): Kind | undefined => ALERT_KINDS[kind as AlertKind];
