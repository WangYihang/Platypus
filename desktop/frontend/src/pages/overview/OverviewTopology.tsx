import type { Project } from "@/lib/api";
import HostTopology from "@/pages/fleet/HostTopology";

// OverviewTopology is a file of its own so that the build measures what the
// overview loads for it (vite/sizeLimits.json).
export default function OverviewTopology({ project }: { project: Project }) {
    return <HostTopology project={project} pageScrolls />;
}
