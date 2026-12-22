import type { AlertKind, AlertRuleParams, ChannelKind, Severity } from "@/lib/api";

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
            `A security scan, the SSH audit or the collection of autostart or containers finds a new kind of problem on a host, of ${p.min_severity} severity${p.min_severity === "critical" ? "" : " or worse"}.`,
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
};

interface ChannelKindInfo {
    label: string;
    urlHint: string;
    /** What the signing key is; absent for a kind without one. */
    signing?: string;
}

export const CHANNEL_KINDS: Record<ChannelKind, ChannelKindInfo> = {
    slack: { label: "Slack", urlHint: "The incoming webhook URL of Slack, or of a service that takes Slack messages." },
    feishu: {
        label: "Feishu / Lark",
        urlHint: "The webhook URL of a custom bot.",
        signing: "Only for a bot with signature verification: its secret.",
    },
    json: {
        label: "JSON",
        urlHint: "Gets a POST with JSON.",
        signing: "Optional. Lets the receiver check that a message is from this server.",
    },
};

/** The severities, the worst first. */
export const SEVERITIES: readonly Severity[] = ["critical", "high", "medium", "low", "info"];

/** kindOf also answers for a kind of a newer server. */
export const kindOf = (kind: string): Kind | undefined => ALERT_KINDS[kind as AlertKind];
