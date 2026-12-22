import { LayoutGrid, Rows3 } from "lucide-react";

import { PageBody } from "@/components/PageShell";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useCurrentProject } from "@/layout/ProjectShell";
import { usePreference } from "@/lib/preferences";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";

import AgentUpgradeBanner from "./AgentUpgradeBanner";
import HostsCardPanel from "./HostsCardPanel";
import HostsPanel from "./HostsPanel";
import PluginUpdatesPanel from "./PluginUpdatesPanel";

type HostsLensView = "cards" | "table";
const VIEWS: readonly HostsLensView[] = ["cards", "table"] as const;

// HostsView is the host list, as cards or as a table. The preference has
// values of views that moved to sub-tabs of their own; they mean the table.
export default function HostsView() {
    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    const [stored, setStored] = usePreference("ui.fleet.defaultView");
    const view: HostsLensView = (VIEWS as readonly string[]).includes(stored)
        ? (stored as HostsLensView)
        : "table";

    return (
        <PageBody>
            {/* Agents too old for the current plugins (#408). Renders
                nothing when no host is affected. */}
            <AgentUpgradeBanner projectID={project.id} />
            {/* Plugins with a newer marketplace version (#475). */}
            {hasRole(role, "admin") && <PluginUpdatesPanel projectID={project.id} />}
            <span
                className="justify-self-end"
                data-testid="fleet-view-toggle"
                title={`Default view: ${view}. Change the default in Preferences (browser-local).`}
            >
                <ToggleGroup
                    type="single"
                    variant="outline"
                    size="sm"
                    value={view}
                    onValueChange={(v) => {
                        if (v === "cards" || v === "table") setStored(v);
                    }}
                >
                    <ToggleGroupItem value="cards" aria-label="Card view">
                        <LayoutGrid className="size-3.5" />
                        Cards
                    </ToggleGroupItem>
                    <ToggleGroupItem value="table" aria-label="Table view">
                        <Rows3 className="size-3.5" />
                        Table
                    </ToggleGroupItem>
                </ToggleGroup>
            </span>
            <div data-testid="fleet-panel-cards" aria-hidden={view !== "cards"} hidden={view !== "cards"}>
                <HostsCardPanel />
            </div>
            <div data-testid="fleet-panel-table" aria-hidden={view !== "table"} hidden={view !== "table"}>
                <HostsPanel />
            </div>
        </PageBody>
    );
}
