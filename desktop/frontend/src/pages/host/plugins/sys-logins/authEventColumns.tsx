import type { ReactNode } from "react";

import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import { AUTH_EVENT_KINDS, AUTH_EVENT_SOURCES, type AuthEvent } from "@/lib/api";
import { formatSeconds } from "@/lib/time";

import HiddenValue from "../shared/HiddenValue";

export const NAME_HIDDEN =
    "Someone typed this name and did not get in, and it is no account here: it may be a password. Seeing it needs inventory:secrets";

export const KIND_OPTIONS = Object.entries(AUTH_EVENT_KINDS).map(([value, label]) => ({ value, label }));
export const RESULT_OPTIONS = [
    { value: "success", label: "Success" },
    { value: "failure", label: "Failure" },
];
export const SOURCE_OPTIONS = AUTH_EVENT_SOURCES.map((s) => ({ value: s, label: s }));

export const loginFrom = (e: { remote_ip?: string; remote_host?: string }) => e.remote_ip || e.remote_host;

const None = () => <span className="font-sans text-text-muted">None</span>;

// AUTH_EVENT_COLUMNS show the login timeline, of one host or of all.
export const AUTH_EVENT_COLUMNS = {
    time: {
        id: "time",
        header: "Time",
        phone: "left",
        className: "text-text-secondary",
        cell: (e) => (
            <span title={e.ts_inferred ? "The log has no year or time zone; they were worked out" : undefined}>
                {new Date(e.ts_us / 1000).toLocaleString()}
                {e.ts_inferred && " (about)"}
            </span>
        ),
    },
    kind: {
        id: "kind",
        header: "Event",
        phone: "beside",
        cell: (e) => (
            <>
                <Badge tone={e.success === false ? "danger" : "neutral"} dot={e.success !== false}>
                    {AUTH_EVENT_KINDS[e.kind] ?? e.kind}
                </Badge>
                {!!e.count && <span className="ml-1 text-xs text-text-muted">{e.count} times</span>}
            </>
        ),
    },
    user: {
        id: "user",
        header: "User",
        primary: true,
        cell: (e) => (
            <>
                {e.user ? <HiddenValue value={e.user} why={NAME_HIDDEN} /> : <None />}
                {e.target_user && (
                    <span className="text-text-secondary">
                        {" "}
                        as <span className="font-mono">{e.target_user}</span>
                    </span>
                )}
            </>
        ),
    },
    remote: {
        id: "remote",
        header: "From",
        phone: "right",
        className: "font-mono text-text-secondary",
        cell: (e) => loginFrom(e) || e.tty || <None />,
    },
    details: {
        id: "details",
        header: "Details",
        phone: "below",
        className: "min-w-60 text-xs whitespace-normal text-text-secondary",
        cell: (e) => <Details event={e} />,
    },
    source: {
        id: "source",
        header: "Log",
        className: "text-xs text-text-muted",
        cell: (e) => (
            <span title={e.duplicate_of && "Also recorded by another log"}>
                {e.sources.join(", ")}
                {e.duplicate_of && " (duplicate)"}
            </span>
        ),
    },
} satisfies Record<string, ServerColumn<AuthEvent>>;

const ENDS: Record<string, string> = {
    logout: "logged out",
    session_closed: "session closed",
    boot: "ended by a restart",
    shutdown: "ended by a shutdown",
};

function Details({ event: e }: { event: AuthEvent }) {
    const parts: ReactNode[] = [];
    if (e.command) parts.push(<span className="font-mono wrap-anywhere">{e.command}</span>);
    if (e.method) parts.push(e.method);
    if (e.key_fingerprint) parts.push(<span className="font-mono wrap-anywhere">{e.key_fingerprint}</span>);
    if (e.session) parts.push(`${ENDS[e.session.end] ?? e.session.end} after ${formatSeconds(e.session.seconds)}`);
    if (e.reason) parts.push(e.reason);
    if (parts.length === 0) return e.service ?? <None />;
    return (
        <span className="flex flex-wrap gap-x-3">
            {parts.map((p, i) => (
                <span key={i}>{p}</span>
            ))}
        </span>
    );
}
