import type * as t from "./api/types.gen.ts";

/** Chooses alerts. An alert must match all that is set. */
export interface AlertFilter {
    /** open, acknowledged or resolved, or several with commas. */
    state?: string;
    /** critical, high, medium, low or info, or several with commas. */
    severity?: string;
    /** By name or ID. */
    host?: string;
}

/** Something that a rule of the project noticed on a host. */
export interface Alert {
    id: string;
    kind: string;
    severity: string;
    state: string;
    /** The name it had when the alert opened. */
    host: string;
    hostId: string;
    title: string;
    detail: string;
    /** How often it happened. */
    count: number;
    opened: Date;
    lastSeen: Date;
}

export const newAlert = (a: t.AlertView): Alert => ({
    id: a.id, kind: a.kind, severity: a.severity, state: a.state, host: a.hostname ?? "", hostId: a.host_id ?? "",
    title: a.title, detail: a.detail ?? "", count: a.count, opened: new Date(a.opened_at_ms), lastSeen: new Date(a.last_seen_at_ms),
});

/** Chooses problems. A problem must match all that is set. */
export interface ProblemFilter {
    /** hardware, services or backups, or several with commas. */
    kind?: string;
    /** critical, high, medium, low or info, or several with commas. */
    severity?: string;
    /** By name or ID. */
    host?: string;
    /** Of the host: role=web, or role for any value. */
    tag?: string;
}

/** Something that is broken on a host now. */
export interface Problem {
    kind: string;
    severity: string;
    /** Empty for a problem of every host. */
    host: string;
    hostId: string;
    title: string;
    detail: string;
    /** What to do. */
    remedy: string;
    since: Date;
}

export const newProblem = (p: t.Problem): Problem => ({
    kind: p.kind, severity: p.severity, host: p.hostname ?? "", hostId: p.host_id ?? "", title: p.title,
    detail: p.detail ?? "", remedy: p.remediation ?? "", since: new Date(p.first_seen_unix * 1000),
});
