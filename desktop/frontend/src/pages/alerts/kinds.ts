import type { AlertKind, AlertRule } from "@/lib/api";

interface Kind {
    label: string;
    /** The view of the host that has what an alert is about. */
    view: string;
    /** When a rule opens an alert, to follow "Opens an alert when". */
    when: (p: AlertRule["params"]) => string;
}

const minutes = (n = 0) => (n === 1 ? "minute" : `${n} minutes`);

// The kinds of alert rules, in the order of the built-in ones.
export const ALERT_KINDS: Readonly<Record<AlertKind, Kind>> = {
    ssh_key_added: {
        label: "New SSH key",
        view: "ssh",
        when: () => "An account accepts an SSH key it did not accept before.",
    },
    login_after_failures: {
        label: "Login after failed attempts",
        view: "logins",
        when: (p) =>
            `A login succeeds from an address that failed ${p.failures} times or more on that host in the ${minutes(p.window_min)} before.`,
    },
    finding_new: {
        label: "New security finding",
        view: "security",
        when: (p) =>
            `A security scan or the SSH audit finds a new problem of ${p.min_severity} severity${p.min_severity === "critical" ? "" : " or worse"}.`,
    },
    login_failures: {
        label: "Many failed logins",
        view: "logins",
        when: (p) => `${p.failures} logins or more fail on a host within ${minutes(p.window_min)}, over all addresses.`,
    },
    host_offline: {
        label: "Host offline",
        view: "info",
        when: (p) => `A host has not been seen for ${minutes(p.offline_min)}.`,
    },
};

/** kindOf also answers for a kind of a newer server. */
export const kindOf = (kind: string): Kind | undefined => ALERT_KINDS[kind as AlertKind];
