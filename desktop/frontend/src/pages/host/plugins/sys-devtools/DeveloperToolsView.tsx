import { useMemo } from "react";
import { useMutation } from "@tanstack/react-query";
import { Copy, Wrench } from "lucide-react";

import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { type DeveloperTool, type HostAudit, developerTools, MAX_PAGE_LIMIT } from "@/lib/api";
import { copyText } from "@/lib/clipboard";
import { nameOf } from "@/lib/nouns";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditTable from "../shared/AuditTable";
import AuditView, { type HostProps } from "../shared/AuditView";
import { text } from "../shared/details";
import FileLink from "../shared/FileLink";
import { sourceLabel, toolColumns, toolLines } from "./tools";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const FILTERS = ["tool", "user"] as const;

// DeveloperToolsView is the stored inventory of language runtimes and
// developer tools, with every version of them (#452).
export default function DeveloperToolsView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const host = { projectID, hostID, active };
    return (
        <AuditView
            {...host}
            kind="developer_tools"
            what={t("collected:tools.what")}
            noun={[nameOf(t, "version", 1), nameOf(t, "version")]}
            icon={<Wrench />}
            hint={t("collected:tools.hint")}
            queryKey={qk.hostDeveloperTools(projectID, hostID)}
            api={developerTools}
            findings={null}
        >
            {(audit) => (
                <>
                    <Tools {...host} audit={audit} />
                    <AuditCoverage
                        audit={audit}
                        counts={{}}
                        one={t("collected:coverage.place")}
                        many={t("collected:coverage.places")}
                        none={t("collected:coverage.allRead")}
                    >
                        <Trans k="collected:tools.coverage" parts={{ em: <em /> }} />
                    </AuditCoverage>
                </>
            )}
        </AuditView>
    );
}

function Tools({ audit, ...host }: HostProps & { audit: HostAudit }) {
    const t = useT();
    const state = useTableState(FILTERS);
    const { tool, user } = state.filters;
    const columns = useMemo(() => toolColumns(t, audit.types, audit.users), [t, audit.types, audit.users]);
    return (
        <Section title={t("collected:tools.title")} aside={audit.items_total > 0 && <CopyList {...host} />}>
            <AuditTable<DeveloperTool>
                {...host}
                id="developer-tools"
                noun="version"
                audit={audit}
                queryKey={qk.hostDeveloperTools(host.projectID, host.hostID)}
                list={developerTools.list}
                filter={{ type: tool, user: user[0] }}
                state={state}
                columns={columns}
                rowID={(d) => `${d.user} ${d.source} ${d.tool} ${d.path}`}
                search={t("collected:tools.search")}
                detail={(d) => (
                    <DataList
                        items={[
                            { label: t("collected:facts.path"), value: <FileLink path={d.path} /> },
                            { label: t("collected:tools.from"), value: sourceLabel(d) },
                            ...text(t("collected:facts.package"), d.package && `${d.package} ${d.package_version ?? ""}`),
                            ...text(t("collected:tools.arch"), d.arch),
                        ]}
                    />
                )}
                empty={<StateView state="empty" title={t("collected:tools.none")} />}
            />
        </Section>
    );
}

// CopyList copies every version as text, for a ticket or a chat.
function CopyList({ projectID, hostID }: HostProps) {
    const t = useT();
    const copy = useMutation({
        mutationFn: async () => {
            const tools: DeveloperTool[] = [];
            let cursor: string | undefined;
            do {
                const page = await developerTools.list(projectID, hostID, { limit: MAX_PAGE_LIMIT }, cursor);
                tools.push(...page.items);
                cursor = page.next_cursor;
            } while (cursor);
            await copyText(toolLines(tools), t("collected:tools.copied"));
        },
    });
    return (
        <div className="flex items-center gap-2">
            <InlineError error={copy.error} />
            <Button size="sm" variant="outline" disabled={copy.isPending} onClick={() => copy.mutate()}>
                <Copy />
                {t("collected:tools.copy")}
            </Button>
        </div>
    );
}
