import HostLink from "@/components/HostLink";
import { Badge } from "@/components/ui/badge";
import { hostName } from "@/lib/hostName";
import { useT } from "@/i18n";

import { stateOf, trouble } from "./found";
import type { Search } from "./useLogSearch";

const COLUMNS = "grid grid-cols-[minmax(0,1fr)_auto_3.5rem] items-center gap-x-4 gap-y-1 px-4 py-2 md:grid-cols-[12rem_7rem_4rem_minmax(0,1fr)]";

// LogHosts is how far each host is.
export default function LogHosts({ search, project }: { search: Search; project: string }) {
    const t = useT();
    const { hosts, found, state, asked } = search;
    return (
        <div role="table" aria-label={t("logSearch:hosts.title")} className="overflow-hidden rounded-lg border border-border text-sm">
            <div role="row" className={`${COLUMNS} text-xs font-medium text-text-secondary`}>
                <span role="columnheader">{t("logSearch:hosts.host")}</span>
                <span role="columnheader">{t("logSearch:hosts.state")}</span>
                <span role="columnheader" className="text-right">{t("logSearch:hosts.entries")}</span>
                <span role="columnheader" className="hidden md:block">{t("logSearch:hosts.note")}</span>
            </div>
            {hosts.map((h) => {
                const got = found.get(h.agent_id!);
                const { tone, label } = stateOf(got, state === "running");
                const why = got && trouble(got, asked.name ?? "");
                return (
                    <div role="row" key={h.id} className={`${COLUMNS} border-t border-border`}>
                        <span role="cell" className="truncate"><HostLink project={project} id={h.id} name={hostName(h)} /></span>
                        <span role="cell"><Badge dot tone={tone}>{label}</Badge></span>
                        <span role="cell" className="text-right tabular-nums">{got && got.state !== "failed" ? got.entries.length : "—"}</span>
                        <span role="cell" className={why ? "col-span-3 wrap-anywhere text-text-secondary md:col-span-1" : "hidden md:block"}>{why}</span>
                    </div>
                );
            })}
        </div>
    );
}
