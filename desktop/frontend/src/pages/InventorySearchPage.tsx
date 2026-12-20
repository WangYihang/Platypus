// Fleet-wide inventory search (#464): environment variables and
// command history across every host of the project, grouped by host,
// with CSV / JSON export of the same filters. The server applies the
// same permissions and redaction as the per-host tabs.
import { useSearchParams } from "react-router-dom";

import PageShell from "../components/PageShell";
import { useCurrentProject } from "../layout/ProjectShell";
import { useProjectHosts } from "../lib/queries/hosts";

import EnvSearchPanel from "./inventory/EnvSearchPanel";
import HistorySearchPanel from "./inventory/HistorySearchPanel";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

type Kind = "env" | "history";

export default function InventorySearchPage() {
    const project = useCurrentProject();
    const hosts = useProjectHosts(project.id).data ?? [];
    const [params, setParams] = useSearchParams();
    const kind: Kind = params.get("kind") === "history" ? "history" : "env";
    const panelProps = { projectID: project.id, projectSlug: project.slug, hosts };
    return (
        <PageShell
            title="Inventory"
            subtitle="Search environment variables and command history across the project's hosts."
            tabs={
                <ToggleGroup
                    type="single"
                    size="sm"
                    value={kind}
                    onValueChange={(v) => v && setParams({ kind: v }, { replace: true })}
                >
                    <ToggleGroupItem value="env">Environment</ToggleGroupItem>
                    <ToggleGroupItem value="history">Command history</ToggleGroupItem>
                </ToggleGroup>
            }
        >
            {kind === "env" ? <EnvSearchPanel {...panelProps} /> : <HistorySearchPanel {...panelProps} />}
        </PageShell>
    );
}
