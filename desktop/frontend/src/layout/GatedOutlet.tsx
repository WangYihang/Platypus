import { Outlet } from "react-router-dom";

import StateView from "@/components/StateView";

import { activePage, allPages, mayOpen } from "./nav";
import { useNavScope } from "./SubNav";
import { useT } from "@/i18n";

// GatedOutlet is the routed sub-page, or what it needs when someone follows
// a link to one that is not for them.
export default function GatedOutlet() {
    const t = useT();
    const { pages, path, access } = useNavScope();
    const page = activePage(allPages(pages), path);
    if (page?.needs && !mayOpen(access, page)) {
        if (!access.known) return <StateView state="loading" error={access.error} onRetry={access.refetch} />;
        return <StateView state="denied" what={t("layout:page", { page: page.label })} need={access.need(page.needs[0])} />;
    }
    return <Outlet />;
}
