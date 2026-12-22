import { useNavigate } from "react-router-dom";

import ProjectOverview from "../pages/ProjectOverview";
import { projectHref } from "../layout/nav";
import { useCurrentProject } from "../layout/ProjectShell";

export default function ProjectOverviewRoute() {
    const project = useCurrentProject();
    const navigate = useNavigate();
    return (
        <ProjectOverview
            project={project}
            onOpenMembers={() => navigate(projectHref(project.slug, "settings/members"))}
        />
    );
}
