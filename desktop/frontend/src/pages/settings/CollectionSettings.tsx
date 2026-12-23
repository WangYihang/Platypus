import { useCurrentProject, useShell } from "@/layout/ProjectShell";

import FileWatchCard from "./FileWatchCard";
import InventoryPolicyCard from "./InventoryPolicyCard";
import LogForwardingCard from "./LogForwardingCard";

// CollectionSettings is what the server collects from the project's hosts.
export default function CollectionSettings() {
    const project = useCurrentProject();
    const { refresh } = useShell();
    return (
        <div className="grid max-w-180 gap-4">
            <LogForwardingCard
                projectID={project.id}
                level={project.log_forward_level ?? "warn"}
                onChanged={refresh}
            />
            <InventoryPolicyCard projectID={project.id} />
            <FileWatchCard projectID={project.id} />
        </div>
    );
}
