import { useParams } from "react-router-dom";

import HostView from "../pages/HostView";
import { useCurrentProject } from "../layout/ProjectShell";

// The key: what a view keeps (the open directory, a search) belongs to one
// host.
export default function HostViewRoute() {
    const project = useCurrentProject();
    const { hostId = "", view = "" } = useParams<{ hostId: string; view: string }>();
    return <HostView key={hostId} projectID={project.id} hostID={hostId} view={view} />;
}
