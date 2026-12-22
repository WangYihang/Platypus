import { useParams } from "react-router-dom";

import HostView from "../pages/HostView";
import { useCurrentProject } from "../layout/ProjectShell";
import StateView from "@/components/StateView";

export default function HostViewRoute() {
    const project = useCurrentProject();
    const { hostId } = useParams<{ hostId: string }>();
    if (!hostId) {
        return <StateView state="empty" title="Missing host id" />;
    }
    return <HostView projectID={project.id} hostID={hostId} />;
}
