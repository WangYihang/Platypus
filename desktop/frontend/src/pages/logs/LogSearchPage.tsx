import { useMemo, useState } from "react";
import { FileSearch } from "lucide-react";

import CopyButton from "@/components/CopyButton";
import InlineError from "@/components/InlineError";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostName } from "@/lib/hostName";
import { useT } from "@/i18n";

import LogEntries from "./LogEntries";
import LogHosts from "./LogHosts";
import LogSearchForm from "./LogSearchForm";
import { asText, merged, trouble } from "./found";
import { type Search, useLogSearch } from "./useLogSearch";

/** How many hosts the message above the results names. */
const NAMED = 5;

// LogSearchPage looks for a text in the logs of many hosts (#652).
export default function LogSearchPage() {
    const t = useT();
    const project = useCurrentProject();
    const { search, start, stop } = useLogSearch(project.id);
    const running = search?.state === "running";
    return (
        <PageBody>
            <LogSearchForm projectID={project.id} running={running} start={start} stop={stop} />
            {search?.state === "failed" && <InlineError what={t("logSearch:broken")} error={search.error} onRetry={() => start(search.asked, search.hosts, search.lookOnly)} />}
            {search && search.lookOnly > 0 && <p className="text-sm text-text-secondary">{t("logSearch:lookOnly", { count: search.lookOnly })}</p>}
            {running && (
                <>
                    <div role="status" className="text-sm text-text-secondary">
                        {t("logSearch:progress", { done: search.found.size, count: search.hosts.length })}
                    </div>
                    <LogHosts search={search} project={project.slug} />
                </>
            )}
            {/* Not while it runs: lines would move while they are read. */}
            {search && !running && (search.state !== "failed" || search.found.size > 0) && (
                <Results key={search.asked.until} search={search} project={project.slug} />
            )}
        </PageBody>
    );
}

function Results({ search, project }: { search: Search; project: string }) {
    const t = useT();
    const { asked, hosts, found, state, masked } = search;
    const [byHost, setByHost] = useState(false);
    const rows = useMemo(() => merged(found.values()), [found]);
    const text = useMemo(() => asText(rows), [rows]);
    const incomplete = hosts.flatMap((h) => {
        const got = found.get(h.agent_id!);
        const why = got ? trouble(got, asked.name ?? "") : t("logSearch:stopped.byUser");
        return why ? [{ id: h.id, name: hostName(h), why }] : [];
    });
    const withEntries = [...found.values()].filter((h) => h.entries.length > 0).length;
    const toggle = (
        <Button size="sm" variant="outline" aria-expanded={byHost} onClick={() => setByHost(!byHost)}>
            {t(byHost ? "logSearch:hosts.hide" : "logSearch:hosts.show")}
        </Button>
    );
    return (
        <>
            {incomplete.length > 0 && (
                <Alert
                    tone="warning"
                    title={t(state === "stopped" ? "logSearch:incomplete.stopped" : "logSearch:incomplete.title", { n: incomplete.length, count: hosts.length })}
                    action={toggle}
                >
                    <ul className="list-disc pl-4">
                        {incomplete.slice(0, NAMED).map((h) => (
                            <li key={h.id}><b className="font-medium text-text-primary">{h.name}</b>{t("logSearch:incomplete.colon")}{h.why}</li>
                        ))}
                        {incomplete.length > NAMED && <li>{t("logSearch:incomplete.more", { count: incomplete.length - NAMED })}</li>}
                    </ul>
                </Alert>
            )}
            {byHost && <LogHosts search={search} project={project} />}
            {rows.length === 0 ? (
                <StateView state="empty" icon={<FileSearch />} title={t("logSearch:nothing.title")} description={t("logSearch:nothing.hint")} />
            ) : (
                <>
                    <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-text-secondary">
                        <span className="min-w-0 flex-1 basis-60">
                            {[
                                t("logSearch:found", { hosts: withEntries, count: rows.length }),
                                t("logSearch:clocks"),
                                ...(masked > 0 ? [t("logSearch:masked", { count: masked })] : []),
                            ].join(t("logSearch:stopped.between"))}
                        </span>
                        <CopyButton text={text} label={t("logSearch:copy")} />
                    </div>
                    <LogEntries rows={rows} wanted={asked.text} project={project} />
                </>
            )}
        </>
    );
}
