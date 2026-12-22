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
            `A security scan, the SSH audit or the collection of autostart, containers, credential files or network security finds a new kind of problem on a host, of ${p.min_severity} severity${p.min_severity === "critical" ? "" : " or worse"}.`,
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
        when: (p) =>
            `${p.metric === "disk" ? "A disk" : p.metric === "cpu" ? "The CPU" : "The memory"} of a host is ${p.limit_percent}% used or more for ${p.high_min === 1 ? "a minute" : minutes(p.high_min)}. The alert ends below ${(p.limit_percent ?? 0) - 2}%.`,
        params: { metric: "disk", limit_percent: 90, high_min: 15 },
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
