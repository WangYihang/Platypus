import type { ReactNode } from "react";

import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import { AUTH_EVENT_KINDS, AUTH_EVENT_SOURCES, type AuthEvent } from "@/lib/api";
import { reasonText } from "@/lib/detailText";
import { formatSeconds } from "@/lib/time";

import HiddenValue from "../shared/HiddenValue";
import { locale, type T, type TextKey, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";

export const NAME_HIDDEN: TextKey = "collected:logins.nameHidden";

export const kindOptions = (t: T) => AUTH_EVENT_KINDS.map((value) => ({ value, label: t(`collected:logins.kinds.${value}`) }));
export const resultOptions = (t: T) => [
    { value: "success", label: t("collected:logins.success") },
    { value: "failure", label: t("collected:logins.failure") },
];
export const SOURCE_OPTIONS = AUTH_EVENT_SOURCES.map((s) => ({ value: s, label: s }));

export const loginFrom = (e: { remote_ip?: string; remote_host?: string }) => e.remote_ip || e.remote_host;

/** That it is a sum of failed logins: old ones are kept so. */
export const sumText = (t: T, { count, sum_from_us }: AuthEvent) =>
    count && sum_from_us ? t("collected:logins.sum", { time: new Date(sum_from_us / 1000).toLocaleTimeString(locale()) }) : undefined;

const None = () => <span className="font-sans text-text-muted">{useT()("collected:facts.none")}</span>;

// authEventColumns show the login timeline, of one host or of all.
export const authEventColumns = (t: T) => ({
    time: {
        id: "time",
        header: t("collected:logins.time"),
        phone: "left",
        className: "text-text-secondary",
        cell: (e) => {
            const time = new Date(e.ts_us / 1000).toLocaleString(locale());
            return e.ts_inferred ? (
                <span title={t("collected:logins.inferred")}>{t("collected:logins.about", { time })}</span>
            ) : (
                <span>{time}</span>
            );
        },
    },
    kind: {
        id: "kind",
        header: t("collected:logins.event"),
        phone: "beside",
        cell: (e) => (
            <>
                <Badge tone={e.success === false ? "danger" : "neutral"} dot={e.success !== false}>
                    {word("collected:logins.kinds", e.kind)}
                </Badge>
                {!!e.count && <span className="ml-1 text-xs text-text-muted">{t("collected:logins.times", { count: e.count })}</span>}
            </>
        ),
    },
    user: {
        id: "user",
        header: t("collected:facts.user"),
        primary: true,
        cell: (e) => (
            <>
                {e.user ? <HiddenValue value={e.user} why={t(NAME_HIDDEN)} /> : <None />}
                {e.target_user && (
                    <span className="text-text-secondary">
                        {" "}
                        <Trans k="collected:logins.as" parts={{ user: <span className="font-mono">{e.target_user}</span> }} />
                    </span>
                )}
            </>
        ),
    },
    remote: {
        id: "remote",
        header: t("collected:logins.from"),
        phone: "right",
        className: "font-mono text-text-secondary",
        cell: (e) => loginFrom(e) || e.tty || <None />,
    },
    details: {
        id: "details",
        header: t("collected:logins.details"),
        phone: "below",
        className: "min-w-60 text-xs whitespace-normal text-text-secondary",
        cell: (e) => <Details event={e} />,
    },
    source: {
        id: "source",
        header: t("collected:logins.log"),
        className: "text-xs text-text-muted",
        cell: (e) => (
            <span title={e.duplicate_of && t("collected:logins.alsoRecorded")}>
                {e.duplicate_of ? t("collected:logins.duplicate", { logs: e.sources.join(", ") }) : e.sources.join(", ")}
            </span>
        ),
    },
}) satisfies Record<string, ServerColumn<AuthEvent>>;

const ENDS = ["logout", "session_closed", "boot", "shutdown"] as const;

/** How a session ended, and how long it was. */
function ended({ end, seconds }: NonNullable<AuthEvent["session"]>, t: T) {
    const known = ENDS.find((e) => e === end);
    return t(known ? `collected:logins.ended.${known}` : "collected:logins.ended.other", { how: end, time: formatSeconds(seconds) });
}

function Details({ event: e }: { event: AuthEvent }) {
    const t = useT();
    const parts: ReactNode[] = [];
    const sum = sumText(t, e);
    if (sum) parts.push(sum);
    if (e.command) parts.push(<span className="font-mono wrap-anywhere">{e.command}</span>);
    if (e.method) parts.push(e.method);
    if (e.key_fingerprint) parts.push(<span className="font-mono wrap-anywhere">{e.key_fingerprint}</span>);
    if (e.session) parts.push(ended(e.session, t));
    if (e.reason) parts.push(reasonText(e.reason));
    if (parts.length === 0) return e.service ?? <None />;
    return (
        <span className="flex flex-wrap gap-x-3">
            {parts.map((p, i) => (
                <span key={i}>{p}</span>
            ))}
        </span>
    );
}
