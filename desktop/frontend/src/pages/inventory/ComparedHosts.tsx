import HostLink from "@/components/HostLink";
import StateSign from "@/components/StateSign";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { ComparedHost } from "@/lib/api";
import { formatSeconds } from "@/lib/time";

import type { CompareSection } from "./compareSections";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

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
    const t = useT();
    const project = useCurrentProject();
    const times = hosts.flatMap((h) => h.collected_at_unix ?? []);
    const apart = Math.max(...times) - Math.min(...times);
    return (
        <div className="grid gap-2">
            <ul aria-label={t("inventory:compare.hosts")} className="divide-y divide-border rounded-lg border border-border text-sm">
                {hosts.map((h) => (
                    <li key={h.host_id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-4 py-2">
                        <HostLink project={project.slug} id={h.host_id} name={h.hostname} view={section.view} />
                        <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-text-secondary">
                            <Age host={h} section={section} />
                            {!!h.reading_since_unix && <span className="flex items-center gap-1"><StateSign state="running" />{t("inventory:compare.reading")}</span>}
                            {h.source && <span>{t("inventory:compare.source", { source: h.source })}</span>}
                            {h.not_updated && <span>{t("inventory:notUpdated.compared")}</span>}
                            {h.incomplete && <Badge tone="warning">{t("inventory:compare.incomplete")}</Badge>}
                        </span>
                        {(failed.has(h.host_id) || !!h.notes?.length) && (
                            <span className="min-w-0 basis-full wrap-anywhere text-text-secondary">
                                {[failed.has(h.host_id) && t("inventory:compare.notRead", { error: failed.get(h.host_id)! }), ...(h.notes ?? [])]
                                    .filter(Boolean)
                                    .join(t("inventory:compare.semicolon"))}
                            </span>
                        )}
                    </li>
                ))}
            </ul>
            {hosts.filter((h) => h.collected).length === 1 && (
                <p role="note" className="text-sm text-text-secondary">
                    {t("inventory:compare.onlyOne")}
                </p>
            )}
            {apart > DAY && (
                <p role="note" className="text-sm text-text-secondary">
                    {t("inventory:compare.apart", { time: formatSeconds(apart) })}
                </p>
            )}
        </div>
    );
}

function Age({ host, section }: { host: ComparedHost; section: CompareSection }) {
    const t = useT();
    if (!host.collected) return <Badge>{t("inventory:compare.noDataNotCompared")}</Badge>;
    if (!host.collected_at_unix) return null;
    return (
        <span>
            <Trans
                k={`inventory:compare.age.${section.seen ? "seen" : section.onRequest ? "read" : "collected"}`}
                parts={{ time: <RelativeTime value={new Date(host.collected_at_unix * 1000)} /> }}
            />
        </span>
    );
}
