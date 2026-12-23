import { Link } from "react-router-dom";

import Mono from "@/components/Mono";
import OsName from "@/components/OsName";
import RelativeTime from "@/components/RelativeTime";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref, projectHref } from "@/layout/nav";
import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useAccess } from "@/lib/useAccess";

import { ApproveButton, PendingConflict, RejectButton } from "./HostConflict";
import { useApprovalMutations } from "./useApprovalMutations";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// More than these are decided on the approvals page.
const SHOWN = 3;

// PendingHosts are the hosts waiting for approval, above the host list
// whatever it is filtered by.
export default function PendingHosts({ hosts }: { hosts: readonly Host[] }) {
    const t = useT();
    const project = useCurrentProject();
    const canDecide = useAccess(project.id).can("hosts:manage");
    const { approveMu, rejectMu } = useApprovalMutations(project.id);
    const more = hosts.length - SHOWN;
    return (
        <>
            {hosts.slice(0, SHOWN).map((h) => (
                <div
                    key={h.id}
                    data-testid="pending-host"
                    className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-border bg-muted/50 px-4 py-2 text-sm text-text-secondary"
                >
                    <span className="flex items-center gap-2 text-warning">
                        <StatusDot tone="warning" />
                        {t("common:host.pending")}
                    </span>
                    <Link to={hostHref(project.slug, h.id)} className="font-medium text-text-primary hover:underline">
                        {hostName(h)}
                    </Link>
                    <OsName host={h} />
                    {h.primary_ip && <Mono>{h.primary_ip}</Mono>}
                    <span>
                        <Trans k="hosts:pending.enrolled" parts={{ time: <RelativeTime value={h.first_seen_at} /> }} />
                    </span>
                    <PendingConflict host={h} />
                    {canDecide && (
                        <span className="flex gap-2 md:ml-auto">
                            <ApproveButton
                                variant="outline"
                                host={h}
                                disabled={approveMu.isPending || rejectMu.isPending}
                                approving={approveMu.isPending && approveMu.variables.hid === h.id}
                                onApprove={() => approveMu.mutate({ hid: h.id, reason: "" })}
                                data-testid="pending-host-approve"
                            />
                            <RejectButton
                                host={h}
                                disabled={approveMu.isPending}
                                rejecting={rejectMu.isPending && rejectMu.variables.hid === h.id}
                                onReject={() => rejectMu.mutateAsync({ hid: h.id, reason: "" })}
                                data-testid="pending-host-reject"
                            />
                        </span>
                    )}
                </div>
            ))}
            {more > 0 && (
                <div className="flex items-center gap-2 border-b border-border bg-muted/50 px-4 py-2 text-sm text-text-secondary">
                    {t("hosts:pending.more", { n: more })}
                    <Button asChild size="xs" variant="link">
                        <Link to={projectHref(project.slug, "hosts/enrollment/approvals")}>{t("hosts:pending.reviewAll")}</Link>
                    </Button>
                </div>
            )}
        </>
    );
}
