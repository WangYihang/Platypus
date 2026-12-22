import type { ReactNode } from "react";
import { ArrowLeft } from "lucide-react";
import { Link } from "react-router-dom";

import { PageHeading } from "@/components/PageShell";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { Host } from "@/lib/api";
import { hostState } from "@/lib/time";

interface Props {
    project: { slug: string };
    host: Host;
    actions?: ReactNode;
}

// HostHeaderBar is the heading of one host's page. The back link stays on
// wide screens too, where the host list is beside it.
export default function HostHeaderBar({ project, host, actions }: Props) {
    const name =
        host.primary_alias || host.hostname || host.machine_id?.slice(0, 8) || "unknown";
    const state = hostState(host);

    return (
        <div data-testid="host-header-bar" className="shrink-0 border-b border-border">
            <PageHeading
                title={
                    <span className="flex items-center gap-2">
                        <Button asChild variant="ghost" size="icon-sm" className="-ml-2">
                            <Link
                                to={`/projects/${project.slug}/hosts`}
                                aria-label="Back to hosts"
                                title="Back to hosts"
                            >
                                <ArrowLeft />
                            </Link>
                        </Button>
                        <span className="truncate">{name}</span>
                    </span>
                }
                status={
                    <>
                        <Badge tone={state.tone} dot>
                            {state.label}
                        </Badge>
                        {host.approval_status === "rejected" && <Badge tone="danger">Rejected</Badge>}
                        {host.os && <Badge title="Reported OS">{host.os}</Badge>}
                        {host.primary_ip && (
                            <Badge className="font-mono" title="Primary IP">
                                {host.primary_ip}
                            </Badge>
                        )}
                        {host.fingerprint_fallback && (
                            <Badge
                                tone="warning"
                                title="Agent didn't report a stable platform machine_id"
                            >
                                fp-fallback
                            </Badge>
                        )}
                    </>
                }
                actions={actions}
            />
        </div>
    );
}
