import { useLocation, useNavigate } from "react-router-dom";

import ViewTabs from "@/components/ViewTabs";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";

const VIEWS = [
    { value: "hosts", label: "List" },
    { value: "hosts/topology", label: "Topology" },
] as const;

// HostsViewSwitch is the two ways to look at the hosts, each with its own
// address. The query goes along: it has the list's filters, for the way
// back.
export default function HostsViewSwitch({ value }: { value: (typeof VIEWS)[number]["value"] }) {
    const project = useCurrentProject();
    const { search } = useLocation();
    const navigate = useNavigate();
    return (
        <ViewTabs
            value={value}
            onChange={(path) => void navigate(projectHref(project.slug, path) + search)}
            options={VIEWS}
            pages
            data-testid="hosts-view-switch"
        />
    );
}
