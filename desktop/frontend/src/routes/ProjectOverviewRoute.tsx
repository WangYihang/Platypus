import { useCurrentProject } from "../layout/ProjectShell";
import ProjectOverview from "../pages/ProjectOverview";

export default function ProjectOverviewRoute() {
    return <ProjectOverview project={useCurrentProject()} />;
}
