import Card from "@/components/Card";
import Toolbar from "@/components/Toolbar";
import { useCurrentProject } from "@/layout/ProjectShell";

import HostsViewSwitch from "./HostsViewSwitch";
import TopologyWithHistory from "./TopologyWithHistory";

// TopologyPanel is the hosts as a graph. It is the other view of the host
// list and is loaded, with its graph library, when it is opened.
export default function TopologyPanel() {
    const project = useCurrentProject();
    return (
        // The margins are PageBody's: the switch is where the list has it.
        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-4 pt-1 pb-8 md:px-8">
            <Toolbar leading={<HostsViewSwitch value="hosts/topology" />} />
            <Card flush className="relative min-h-100 max-md:min-h-135 grow basis-0 max-md:has-data-past:min-h-160">
                <div className="absolute inset-0">
                    <TopologyWithHistory project={project} />
                </div>
            </Card>
        </div>
    );
}
