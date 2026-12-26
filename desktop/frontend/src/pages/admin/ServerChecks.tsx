import { useQuery } from "@tanstack/react-query";
import { CircleAlert, CircleCheck, CircleQuestionMark, type LucideIcon, TriangleAlert } from "lucide-react";
import type { ReactElement } from "react";
import { Link } from "react-router-dom";

import Card from "@/components/Card";
import GuideLink from "@/components/GuideLink";
import InlineError from "@/components/InlineError";
import StateSign from "@/components/StateSign";
import { type TextGroup, type TextKey, locale, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type ServerCheck, type ServerCheckState, type ServerChecks as Checks, getServerChecks } from "@/lib/api";
import { cn } from "@/lib/cn";
import { reasonText } from "@/lib/detailText";
import type { Guide } from "@/lib/docsLinks";
import { formatBytes } from "@/lib/format";
import { qk } from "@/lib/queryKeys";
import { absoluteTimestamp, clockTime, fromNowShort } from "@/lib/time";

const POLL_MS = 10_000;

const SIGNS: Record<ServerCheckState, [LucideIcon, string]> = {
    ok: [CircleCheck, "text-success"],
    warning: [TriangleAlert, "text-warning"],
    problem: [CircleAlert, "text-danger"],
    unknown: [CircleQuestionMark, "text-text-secondary"],
};

/** The guide that <guide> in admin:checks.fix leads to. */
const GUIDE_OF: Record<string, Guide> = {
    database_structure: "upgrade",
    database_full: "diskFull",
    files_full: "diskFull",
    files_s3_down: "objectStorage",
    disk: "diskFull",
    disk_recordings: "diskFull",
    backup: "backup",
    backup_postgres: "backupPostgres",
    replicas_no_leader: "replicas",
    certificate: "certificate",
    security_fix: "upgrade",
};

// ServerChecks says in a sentence whether the server is well, and has a row
// for each thing that was checked.
export default function ServerChecks() {
    const t = useT();
    const { data, dataUpdatedAt, error, refetch } = useQuery({ queryKey: qk.serverChecks(), queryFn: getServerChecks, refetchInterval: POLL_MS });
    return (
        <Card
            flush
            data-testid="server-checks"
            header={
                <h2 className="flex items-center gap-2.5">
                    {data || error ? <Sign state={error ? "unknown" : overall(data!)} className="size-[18px]" /> : <StateSign state="running" className="size-[18px] text-text-secondary" />}
                    <span aria-live="polite">{error ? t("common:status.notKnown") : data ? sentence(t, data) : t("admin:checks.checking")}</span>
                </h2>
            }
        >
            {error ? (
                <div className="p-4">
                    <InlineError error={error} what={t("admin:checks.failed")} onRetry={refetch} />
                </div>
            ) : (
                data && (
                    <ul className="divide-y divide-border text-sm">
                        {data.checks.map((check) => (
                            <Row key={[check.name, check.about, check.replica, check.reason.code].join("\n")} check={check} at={dataUpdatedAt} />
                        ))}
                    </ul>
                )
            )}
        </Card>
    );
}

function overall({ checks, problems, unknown }: Checks): ServerCheckState {
    if (problems > 0) return checks.some((c) => c.state === "problem") ? "problem" : "warning";
    return unknown > 0 ? "unknown" : "ok";
}

function sentence(t: ReturnType<typeof useT>, { problems, unknown }: Checks): string {
    if (problems > 0) return t(unknown > 0 ? "admin:checks.problemsUnknown" : "admin:checks.problems", { count: problems, unknown });
    return unknown > 0 ? t("admin:checks.unknown", { count: unknown }) : t("admin:checks.well");
}

function Sign({ state, className }: { state: ServerCheckState; className?: string }) {
    const [Icon, color] = SIGNS[state];
    return <Icon aria-hidden className={cn("size-3.5 shrink-0", color, className)} />;
}

// On a phone the name and the state are above the rest.
function Row({ check, at }: { check: ServerCheck; at: number }) {
    const t = useT();
    const ok = check.state === "ok";
    return (
        <li
            className={cn(
                "grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-0.5 px-4 md:grid-cols-[72px_176px_minmax(0,1fr)_auto]",
                ok ? "py-2.5 text-text-secondary" : "py-3",
            )}
        >
            <span className="flex items-center gap-1.5 self-start whitespace-nowrap max-md:col-start-2 max-md:row-start-1 max-md:justify-self-end">
                <Sign state={check.state} />
                {t(`admin:checks.state.${check.state}`)}
            </span>
            <span className={cn("wrap-anywhere text-text-primary max-md:col-start-1 max-md:row-start-1", !ok && "font-medium")}>{nameOf(t, check)}</span>
            <div className={cn("wrap-anywhere max-md:row-start-2", !ok && "max-md:col-span-2")}>
                <Trans k={keyOf("reason", check.reason.code)} values={shown(check.reason.values)} parts={{}} />
                {check.fix && (
                    <p className="mt-1 text-text-secondary">
                        <Trans k={keyOf("fix", check.fix.code)} values={shown(check.fix.values)} parts={links(check)} />
                    </p>
                )}
            </div>
            <span className={cn("whitespace-nowrap text-text-secondary tabular-nums", ok ? "max-md:text-right" : "max-md:col-span-2 max-md:mt-1")}>
                <When check={check} at={at} />
            </span>
        </li>
    );
}

/** Where the words of a code are: those of another edition have its namespace
 *  in front, as in "sample:late". */
function wordsOf(group: "name" | "about" | "reason" | "fix", code: string): { in: TextGroup; id: string } {
    const [ns, id] = code.split(":", 2);
    return id ? { in: `${ns}:checks.${group}` as TextGroup, id } : { in: `admin:checks.${group}`, id: code };
}

const keyOf = (group: "reason" | "fix", code: string) => {
    const words = wordsOf(group, code);
    return `${words.in}.${words.id}` as TextKey;
};

function nameOf(t: ReturnType<typeof useT>, { name, about = "", replica }: ServerCheck): string {
    const words = (group: "name" | "about", fallback?: string) => {
        const { in: where, id } = wordsOf(group, name);
        return word(where, id, fallback);
    };
    const of = about && words("about", "");
    const full = of ? of.replace("{{about}}", () => about) : words("name");
    return replica ? t("admin:checks.onReplica", { name: full, replica }) : full;
}

// When it began, if that is known; else how old the fact is.
function When({ check: { state, since, as_of }, at }: { check: ServerCheck; at: number }) {
    const t = useT();
    if (since) {
        return (
            <time dateTime={since} title={absoluteTimestamp(since)}>
                {t("admin:checks.since", { time: clockTime(since) ?? "" })}
            </time>
        );
    }
    const ago = (
        <time dateTime={as_of} title={absoluteTimestamp(as_of)}>
            {fromNowShort(as_of, new Date(at))}
        </time>
    );
    // "Just now" alone would read as if it had begun then.
    return state === "ok" || state === "unknown" ? ago : <Trans k="admin:checks.checked" parts={{ time: ago }} />;
}

function links({ fix, link }: ServerCheck): Record<string, ReactElement> {
    const guide = GUIDE_OF[fix?.code ?? ""];
    const look = "underline underline-offset-2";
    return {
        ...(guide && { guide: <GuideLink guide={guide} className="text-text-primary" /> }),
        ...(link && { link: link.startsWith("/") ? <Link to={link} className={cn(look, "text-text-primary")} /> : <a href={link} target="_blank" rel="noopener noreferrer" className={cn(look, "text-text-primary")} /> }),
    };
}

/** The values of a text by what their names end in. */
function shown(values: Record<string, unknown> = {}): Record<string, string | number> {
    return Object.fromEntries(
        Object.entries(values).map(([name, value]) => {
            if (name.endsWith("_bytes")) return [name, formatBytes(Number(value))];
            if (name.endsWith("_at")) return [name, new Date(String(value)).toLocaleDateString(locale(), { dateStyle: "medium" })];
            if (name.endsWith("_part")) return [name, word("admin:storage.part", String(value))];
            if (name === "error") return [name, reasonText(String(value))];
            return [name, typeof value === "number" ? value : String(value)];
        }),
    );
}
