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
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditTable from "../shared/AuditTable";
import AuditView, { type HostProps } from "../shared/AuditView";
import { text } from "../shared/details";
import FileLink from "../shared/FileLink";
import { sourceLabel, toolColumns, toolLines } from "./tools";

const FILTERS = ["tool", "user"] as const;

// DeveloperToolsView is the stored inventory of language runtimes and
// developer tools, with every version of them (#452).
export default function DeveloperToolsView({ projectID, hostID, active }: PluginUIProps) {
    const host = { projectID, hostID, active };
    return (
        <AuditView
            {...host}
            kind="developer_tools"
            what="developer tools"
            noun={["version", "versions"]}
            icon={<Wrench />}
            hint="They are looked for when the agent connects, on a schedule, and with “Collect now”. No tool is started."
            queryKey={qk.hostDeveloperTools(projectID, hostID)}
            api={developerTools}
            findings={null}
        >
            {(audit) => (
                <>
                    <Tools {...host} audit={audit} />
                    <AuditCoverage audit={audit} counts={{}} one="place" many="places" none="Every place that was looked at could be read.">
                        Versions come from packages, the files of each tool and the directories of version managers; none was started,
                        so a program copied to the host has no known version. <em>Default</em> is what the plain name leads to, unless a
                        shell changes PATH. Not looked at: tools in projects, containers and other places.
                    </AuditCoverage>
                </>
            )}
        </AuditView>
    );
}

function Tools({ audit, ...host }: HostProps & { audit: HostAudit }) {
    const state = useTableState(FILTERS);
    const { tool, user } = state.filters;
    const columns = useMemo(() => toolColumns(audit.types, audit.users), [audit.types, audit.users]);
    return (
        <Section title="Tools" aside={audit.items_total > 0 && <CopyList {...host} />}>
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
                rowID={(t) => `${t.user} ${t.source} ${t.tool} ${t.path}`}
                search="Search tool, version or path"
                detail={(t) => (
                    <DataList
                        items={[
                            { label: "Path", value: <FileLink path={t.path} /> },
                            { label: "From", value: sourceLabel(t) },
                            ...text("Package", t.package && `${t.package} ${t.package_version ?? ""}`),
                            ...text("Architecture", t.arch),
                        ]}
                    />
                )}
                empty={<StateView state="empty" title="No developer tools found" />}
            />
        </Section>
    );
}

// CopyList copies every version as text, for a ticket or a chat.
function CopyList({ projectID, hostID }: HostProps) {
    const copy = useMutation({
        mutationFn: async () => {
            const tools: DeveloperTool[] = [];
            let cursor: string | undefined;
            do {
                const page = await developerTools.list(projectID, hostID, { limit: MAX_PAGE_LIMIT }, cursor);
                tools.push(...page.items);
                cursor = page.next_cursor;
            } while (cursor);
            await copyText(toolLines(tools), "Copied the list");
        },
    });
    return (
        <div className="flex items-center gap-2">
            <InlineError error={copy.error} />
            <Button size="sm" variant="outline" disabled={copy.isPending} onClick={() => copy.mutate()}>
                <Copy />
                Copy list
            </Button>
        </div>
    );
}
