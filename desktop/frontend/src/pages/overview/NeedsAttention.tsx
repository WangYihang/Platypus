import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { Tone } from "@/layout/theme";
import type { Project } from "@/lib/api";
import { noneInLimit } from "@/lib/hostLimit";
import type { Access } from "@/lib/permissions";
import { spaced } from "@/lib/nouns";

import { allClear, attention, type Sources } from "./attention";
import PluginUpgradeButton from "./PluginUpgradeButton";
import { t, useT } from "@/i18n";

// NeedsAttention answers "does anything need me?": a row per kind of
// problem, with the one thing to do about it. It says that all is well
// only after everything the caller may see has answered.
export default function NeedsAttention({ project, sources }: { project: Project; sources: Sources }) {
    const t = useT();
    const { rows, checking, failed } = attention(project.slug, sources);
    const hosts = sources.hosts.data;
    const findings = sources.findings.data;
    return (
        <Section title={t("overview:attention.title")}>
            <div className="flex flex-col gap-3">
                {failed.map((f) => (
                    <InlineError key={f.what} what={t("common:state.failed", { what: spaced(f.what) })} error={f.error} onRetry={f.refetch} />
                ))}
                {(rows.length > 0 || checking) && (
                    <ul className="divide-y rounded-lg border">
                        {rows.map((r) => (
                            <Row
                                key={r.key}
                                id={r.key}
                                tone={r.tone}
                                title={r.title}
                                detail={
                                    <>
                                        {r.code && <Mono>{r.code}</Mono>} {r.detail}
                                    </>
                                }
                                action={
                                    "to" in r.action ? (
                                        <Button asChild size="sm" variant="outline">
                                            <Link to={r.action.to}>{r.action.label}</Link>
                                        </Button>
                                    ) : (
                                        <PluginUpgradeButton
                                            projectID={project.id}
                                            label={r.action.label}
                                            updates={r.action.upgrade}
                                        />
                                    )
                                }
                            />
                        ))}
                        {checking && (
                            <li className="flex flex-col gap-2 px-4 py-3" data-testid="attention-checking">
                                <span role="status" className="sr-only">
                                    {t("overview:attention.checking")}
                                </span>
                                <Skeleton className="h-4 w-1/2" />
                                <Skeleton className="h-3 w-2/3" />
                            </li>
                        )}
                    </ul>
                )}
                {rows.length === 0 && !checking && failed.length > 0 && (
                    <p className="text-sm text-text-secondary">{t("overview:attention.nothingElse")}</p>
                )}
                {rows.length === 0 && !checking && failed.length === 0 && hosts && findings && (
                    <ul className="rounded-lg border">
                        {hosts.approved > 0 ? (
                            <Row
                                id="all-clear"
                                tone="success"
                                title={t("overview:attention.nothing")}
                                detail={allClear(sources.access, hosts, findings, sources.problems.data)}
                            />
                        ) : (
                            <Row
                                id="no-hosts"
                                tone="neutral"
                                {...noHosts(hosts.pending, sources.access)}
                            />
                        )}
                    </ul>
                )}
            </div>
        </Section>
    );
}

function noHosts(pending: number, access: Access): { title: string; detail: string } {
    const limited = noneInLimit(access);
    if (limited) return { title: limited.title, detail: limited.description };
    const why = access.can("hosts:enroll") ? "enroll" : pending > 0 ? "pending" : "askAdmin";
    return { title: t("overview:noHosts.title"), detail: t(`overview:noHosts.${why}`) };
}

// Row is one item: on a phone its action moves below the text.
function Row({
    id,
    tone,
    title,
    detail,
    action,
}: {
    id: string;
    tone: Tone;
    title: string;
    detail: ReactNode;
    action?: ReactNode;
}) {
    return (
        <li
            data-testid={`attention-${id}`}
            className="flex flex-col gap-2 py-2.5 pr-3 pl-4 sm:flex-row sm:items-center sm:gap-4"
        >
            <div className="flex min-w-0 grow gap-3">
                <span className="flex h-5 items-center">
                    <StatusDot tone={tone} />
                </span>
                <div className="min-w-0 break-words">
                    <h3 className="text-base font-medium">{title}</h3>
                    <p className="text-sm text-text-secondary">{detail}</p>
                </div>
            </div>
            {action && <div className="ml-5 shrink-0 sm:ml-0">{action}</div>}
        </li>
    );
}
