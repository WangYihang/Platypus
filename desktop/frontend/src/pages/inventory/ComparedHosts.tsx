import HostLink from "@/components/HostLink";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { ComparedHost } from "@/lib/api";
import { formatSeconds } from "@/lib/time";

import type { CompareSection } from "./compareSections";

const DAY = 24 * 3600;

interface Props {
    hosts: readonly ComparedHost[];
    section: CompareSection;
    /** Why a host could not be read just now, by its id. */
    failed: ReadonlyMap<string, string>;
}

// ComparedHosts says of each host from when its data is and what is
// missing in it, as the rows below are only as good as that.
export default function ComparedHosts({ hosts, section, failed }: Props) {
    const project = useCurrentProject();
    const times = hosts.flatMap((h) => h.collected_at_unix ?? []);
    const apart = Math.max(...times) - Math.min(...times);
    return (
        <div className="grid gap-2">
            <ul aria-label="Compared hosts" className="divide-y divide-border rounded-lg border border-border text-sm">
                {hosts.map((h) => (
                    <li key={h.host_id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-4 py-2">
                        <HostLink project={project.slug} id={h.host_id} name={h.hostname} view={section.view} />
                        <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-text-secondary">
                            <Age host={h} section={section} />
                            {h.source && <span>from {h.source}</span>}
                            {h.incomplete && <Badge tone="warning">Incomplete</Badge>}
                        </span>
                        {(failed.has(h.host_id) || !!h.notes?.length) && (
                            <span className="min-w-0 basis-full wrap-anywhere text-text-secondary">
                                {[failed.has(h.host_id) && `Could not be read now: ${failed.get(h.host_id)}`, ...(h.notes ?? [])]
                                    .filter(Boolean)
                                    .join("; ")}
                            </span>
                        )}
                    </li>
                ))}
            </ul>
            {hosts.filter((h) => h.collected).length === 1 && (
                <p role="note" className="text-sm text-text-secondary">
                    Only one of the hosts has data, so there is nothing to compare it with.
                </p>
            )}
            {apart > DAY && (
                <p role="note" className="text-sm text-text-secondary">
                    The hosts&apos; data is up to {formatSeconds(apart)} apart: a difference may only be a change since then.
                </p>
            )}
        </div>
    );
}

function Age({ host, section }: { host: ComparedHost; section: CompareSection }) {
    if (!host.collected) return <Badge>No data, not compared</Badge>;
    if (!host.collected_at_unix) return null;
    return (
        <span>
            {section.seen ? "Last seen" : section.onRequest ? "Read" : "Collected"}{" "}
            <RelativeTime value={new Date(host.collected_at_unix * 1000)} />
        </span>
    );
}
