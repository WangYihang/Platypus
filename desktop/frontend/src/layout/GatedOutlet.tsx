import { Outlet } from "react-router-dom";

import StateView from "@/components/StateView";
import { hasRole } from "@/lib/roles";

import { activePage, allPages } from "./nav";
import { useNavScope } from "./SubNav";

// GatedOutlet is the routed sub-page, or which role it needs when someone
// follows a link to one their role does not reach.
export default function GatedOutlet() {
    const { pages, path, role } = useNavScope();
    const page = activePage(allPages(pages), path);
    if (page?.minRole && !hasRole(role, page.minRole)) {
        if (!role) return <StateView state="loading" />;
        return <StateView state="denied" what={`the page "${page.label}"`} role={page.minRole} />;
    }
    return <Outlet />;
}
