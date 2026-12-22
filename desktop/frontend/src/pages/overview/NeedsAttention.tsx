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
import { hasRole } from "@/lib/roles";

import { allClear, attention, type Sources } from "./attention";
import PluginUpgradeButton from "./PluginUpgradeButton";

// NeedsAttention answers "does anything need me?": a row per kind of
// problem, with the one thing to do about it. It says that all is well
// only after everything the caller may see has answered.
export default function NeedsAttention({ project, sources }: { project: Project; sources: Sources }) {
    const { rows, checking, failed } = attention(project.slug, sources);
    const hosts = sources.hosts.data;
    const findings = sources.findings.data;
    return (
        <Section title="Needs attention">
            <div className="flex flex-col gap-3">
                {failed.map((f) => (
                    <InlineError key={f.what} what={`Could not load ${f.what}`} error={f.error} onRetry={f.refetch} />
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
                                    Checking what needs attention
                                </span>
                                <Skeleton className="h-4 w-1/2" />
                                <Skeleton className="h-3 w-2/3" />
                            </li>
                        )}
                    </ul>
                )}
                {rows.length === 0 && !checking && failed.length > 0 && (
                    <p className="text-sm text-text-secondary">Nothing else needs attention.</p>
                )}
                {rows.length === 0 && !checking && failed.length === 0 && hosts && findings && (
                    <ul className="rounded-lg border">
                        {hosts.approved > 0 ? (
                            <Row
                                id="all-clear"
                                tone="success"
                                title="Nothing needs attention"
                                detail={allClear(sources.role.role, hosts, findings)}
                            />
                        ) : (
                            <Row
                                id="no-hosts"
                                tone="neutral"
                                title="No hosts yet"
                                detail={noHosts(hosts.pending, hasRole(sources.role.role, "admin"))}
                            />
                        )}
                    </ul>
                )}
            </div>
        </Section>
    );
}

function noHosts(pending: number, isAdmin: boolean): string {
    if (isAdmin) return "Enroll an agent on a machine to manage it from here.";
    return pending > 0 ? "The first host waits for an admin to approve it." : "An admin can enroll the first one.";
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
