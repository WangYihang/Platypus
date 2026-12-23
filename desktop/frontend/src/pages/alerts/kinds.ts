import type { AlertItem, AlertKind, AlertRuleParams, ChannelEvent, ChannelKind, Severity } from "@/lib/api";

interface Kind {
    label: string;
    /** The view of the host that has what an alert is about. */
    view: string;
    /** When a rule opens an alert, to follow "Opens an alert when". */
    when: (p: AlertRuleParams) => string;
    /** The parameters it has, as in the built-in rule. */
    params: AlertRuleParams;
    severity: Severity;
}

const orWorse = (severity?: Severity) => `${severity} severity${severity === "critical" ? "" : " or worse"}`;
const minutes = (n = 0) => (n === 1 ? "minute" : `${n} minutes`);

type Metric = NonNullable<AlertRuleParams["metric"]>;

/** What a rule on usage can watch, with the limits to start from. */
export const METRICS: Readonly<Record<Metric, { label: string; is: string; limits: AlertRuleParams }>> = {
    disk: { label: "Each disk", is: "A disk of a host is", limits: { limit_percent: 90, high_min: 15 } },
    memory: { label: "Memory", is: "The memory of a host is", limits: { limit_percent: 90, high_min: 15 } },
    cpu: { label: "CPU", is: "The CPU of a host is", limits: { limit_percent: 90, high_min: 15 } },
    memory_pressure: { label: "Waiting for memory", is: "A Linux host waits for memory", limits: { limit_percent: 10, high_min: 5 } },
};

function usageWhen({ metric = "disk", limit_percent = 0, high_min }: AlertRuleParams): string {
    const of = metric === "memory_pressure" ? "of the time" : "used";
    return `${METRICS[metric].is} ${limit_percent}% ${of} or more for ${high_min === 1 ? "a minute" : minutes(high_min)}. The alert ends below ${limit_percent - 2}%.`;
}

/** What a rule about new items can tell of, with its label. */
export const NEW_ITEMS: Readonly<Record<AlertItem, string>> = {
    entry: "Autostart entry",
    container: "Container",
    port: "Port",
    program: "Program",
};

// The kinds of alert rules, in the order of the built-in ones.
export const ALERT_KINDS: Readonly<Record<AlertKind, Kind>> = {
    ssh_key_added: {
        label: "New SSH key",
        view: "ssh",
        when: () => "An account accepts an SSH key it did not accept before.",
        params: {},
        severity: "high",
    },
    login_after_failures: {
        label: "Login after failed attempts",
        view: "logins",
        when: (p) =>
            `A login succeeds from an address that failed ${p.failures} times or more on that host in the ${minutes(p.window_min)} before.`,
        params: { failures: 10, window_min: 60 },
        severity: "critical",
    },
    finding_new: {
        label: "New security finding",
        view: "security",
        when: (p) =>
            `A security scan, the SSH audit or the collection of autostart, containers, credential files, network security or Git repositories finds a new kind of problem on a host, of ${orWorse(p.min_severity)}.`,
        params: { min_severity: "high" },
        severity: "high",
    },
    login_failures: {
        label: "Many failed logins",
        view: "logins",
        when: (p) => `${p.failures} logins or more fail on a host within ${minutes(p.window_min)}, over all addresses.`,
        params: { failures: 50, window_min: 10 },
        severity: "medium",
    },
    host_offline: {
        label: "Host offline",
        view: "info",
        when: (p) => `A host has not been seen for ${minutes(p.offline_min)}.`,
        params: { offline_min: 15 },
        severity: "medium",
    },
    usage_high: {
        label: "High usage",
        view: "usage",
        when: usageWhen,
        params: { metric: "disk", ...METRICS.disk.limits },
        severity: "medium",
    },
    oom_kill: {
        label: "Out of memory",
        view: "usage",
        when: () => "The kernel of a Linux host ends a process for lack of memory. The alert ends after 24 hours without another.",
        params: {},
        severity: "medium",
    },
    item_new: {
        label: "New on a host",
        view: "timeline",
        when: (p) =>
            `A collection finds a new ${new Intl.ListFormat("en", { type: "disjunction" }).format((p.items ?? []).map((i) => NEW_ITEMS[i].toLowerCase()))} on a host. More than 10 of a kind at once open one alert.`,
        params: { items: ["entry", "container", "port"] },
        severity: "medium",
    },
    host_health: {
        label: "Host health",
        view: "hardware",
        when: (p) =>
            `The collection of hardware finds a new problem on a host, of ${orWorse(p.min_severity)}, such as a RAID without a disk. Each thing has its own alert, which ends when the thing is well again or somebody marks it as expected.`,
        params: { min_severity: "high" },
        severity: "high",
    },
    service_failed: {
        label: "Failed service",
        view: "services",
        when: (p) =>
            `A service or timed job on a Linux host fails (high) or restarts by itself 3 times within 15 minutes (medium), of ${orWorse(p.min_severity)}. Each has its own alert, which ends when it runs again or somebody marks it as expected.`,
        params: { min_severity: "medium" },
        severity: "high",
    },
    backup_problem: {
        label: "Backup problem",
        view: "backups",
        when: (p) =>
            `A backup check of the project finds that a backup is missing, too old or empty (high), or much smaller than before (medium), of ${orWorse(p.min_severity)}. Also at the first look of a new check. Each check has one alert on a host, which ends when the backup is good again or somebody marks it as expected.`,
        params: { min_severity: "medium" },
        severity: "high",
    },
    file_changed: {
        label: "Watched file changed",
        view: "file-integrity",
        when: (p) =>
            `A watched file changes on a host, of ${orWorse(p.min_severity)}, and no package delivers it like that. The alert ends when the change is accepted or undone.`,
        params: { min_severity: "high" },
        severity: "high",
    },
};

/** What a channel can be told of beside alerts, in the words of its form. */
export const CHANNEL_EVENTS: Readonly<Record<ChannelEvent, string>> = {
    "host.pending": "A host waits for approval",
    "host.approved": "A host is approved",
    "bulk_task.ended": "A bulk task ends",
    "terminal.opened": "A terminal is opened",
    "plugin.installed": "A plugin is installed",
    "plugin.upgraded": "A plugin is upgraded",
    "enrollment_token.created": "An enrollment token or install command is created",
    "inspection.ended": "An inspection ends",
};

/** A setting of a channel, as the form asks for it. */
export interface ChannelSetting {
    name: string;
    label: string;
    hint: string;
    placeholder?: string;
    optional?: boolean;
    /** It is hidden while it is typed. */
    secret?: boolean;
    /** The channel's target shows it, or a part of it. */
    target?: boolean;
    /** The channel's target is its whole value, so it can be edited. */
    shown?: boolean;
}

interface ChannelKindInfo {
    label: string;
    settings: readonly ChannelSetting[];
    /** How to get the settings, step by step. */
    help?: readonly string[];
}

const url = (hint: string, placeholder = "https://"): ChannelSetting => ({
    name: "url",
    label: "URL",
    placeholder,
    target: true,
    hint: `${hint} It is stored encrypted; later only its host is shown.`,
});

const signingKey = (hint: string): ChannelSetting => ({ name: "signing_key", label: "Signing key", hint, optional: true, secret: true });

export const CHANNEL_KINDS: Record<ChannelKind, ChannelKindInfo> = {
    slack: { label: "Slack", settings: [url("The incoming webhook URL of Slack, or of a service that takes Slack messages.")] },
    feishu: {
        label: "Feishu / Lark",
        settings: [url("The webhook URL of a custom bot."), signingKey("Only for a bot with signature verification: its secret.")],
    },
    telegram: {
        label: "Telegram",
        help: [
            "Send /newbot to @BotFather in Telegram. It answers with the token of the new bot.",
            "Add the bot to the group, or to the channel as an administrator. To get the messages yourself, send /start to the bot.",
            "Send a message that starts with / to the group, then open https://api.telegram.org/bot<token>/getUpdates: the chat id is the number at “chat”, “id”. For a public group or channel its @name does.",
        ],
        settings: [
            { name: "bot_token", label: "Bot token", hint: "It is stored encrypted and not shown again.", placeholder: "123456789:AAE…", secret: true },
            { name: "chat_id", label: "Chat id", hint: "Negative for a group.", placeholder: "-1001234567890", target: true },
            { name: "topic_id", label: "Topic id", hint: "Only for a group with topics: the number in the link to a message, before the last one.", optional: true },
        ],
    },
    wecom: {
        label: "WeCom",
        help: ["Add a group bot (群机器人) in the settings of the WeCom group and copy its webhook URL. Keep the URL secret: whoever has it can write to the group."],
        settings: [url("The webhook URL of the bot.")],
    },
    dingtalk: {
        label: "DingTalk",
        help: [
            "Add a custom bot (自定义) in the settings of the DingTalk group and copy its webhook URL.",
            "As its security setting choose signing (加签), and enter its secret below as the signing key.",
            "With a keyword (自定义关键词) instead, enter Platypus there: each message starts with it, and DingTalk refuses messages without a keyword. With an IP address (IP地址), enter the public one of the server.",
        ],
        settings: [url("The webhook URL of the bot."), signingKey("The secret of a bot with signing. It starts with SEC.")],
    },
    email: {
        label: "Email",
        settings: [
            {
                name: "recipients",
                label: "Recipients",
                hint: "Up to 10 addresses, separated by commas. They see each other. Mails are at least 5 minutes apart, so an alert can come up to 5 minutes after the one before.",
                placeholder: "ops@example.com, oncall@example.com",
                shown: true,
            },
        ],
    },
    discord: {
        label: "Discord",
        help: ["In the settings of the Discord channel open Integrations, Webhooks, add one and copy its URL."],
        settings: [url("The webhook URL.")],
    },
    ntfy: {
        label: "ntfy (phone push)",
        help: [
            "Think of a topic and subscribe to it in the ntfy app.",
            "On ntfy.sh and other open servers, whoever knows the name of a topic can read it. Use a long random name, or a server that asks for a token.",
        ],
        settings: [
            url("The server alone, without the topic.", "https://ntfy.sh"),
            { name: "topic", label: "Topic", hint: "Letters, digits, - and _. It is stored encrypted and not shown again.", secret: true },
            { name: "token", label: "Access token", hint: "Only for a server that asks for one. It starts with tk_.", optional: true, secret: true },
        ],
    },
    gotify: {
        label: "Gotify (phone push)",
        help: ["Create an application on your Gotify server and copy its token. A token of a client does not work."],
        settings: [
            url("The Gotify server.", "https://gotify.example.com"),
            { name: "token", label: "Application token", hint: "It is stored encrypted and not shown again.", secret: true },
        ],
    },
    bark: {
        label: "Bark (iPhone push)",
        help: [
            "Open the Bark app and copy the key from its example URL: the part after the server.",
            "A critical alert rings also when the phone is silent or in a focus mode.",
        ],
        settings: [
            url("The Bark server of the app.", "https://api.day.app"),
            { name: "device_key", label: "Device key", hint: "It is stored encrypted and not shown again.", secret: true },
        ],
    },
    json: {
        label: "JSON",
        settings: [url("Gets a POST with JSON."), signingKey("Optional. Lets the receiver check that a message is from this server.")],
    },
};

/** The severities, the worst first. */
export const SEVERITIES: readonly Severity[] = ["critical", "high", "medium", "low", "info"];

/** Its alerts have the severity of their finding, so its rules have none. */
export const severityOfFinding = (kind: string) => "min_severity" in (kindOf(kind)?.params ?? {});

/** kindOf also answers for a kind of a newer server. */
export const kindOf = (kind: string): Kind | undefined => ALERT_KINDS[kind as AlertKind];
