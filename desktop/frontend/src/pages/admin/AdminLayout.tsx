import { Outlet, useLocation, useNavigate } from "react-router-dom";

import { palette, space } from "../../layout/theme";
import ViewTabs from "@/components/ViewTabs";
import StateView from "@/components/StateView";
import { getSessionUser } from "@/lib/auth";

// AdminLayout is the parent route for /admin/* — Users, Access Control,
// Settings and Plugin publishers share one strip of tabs. Each child page
// keeps its own PageShell.
const TABS = ["users", "access-control", "settings", "plugin-publishers"] as const;
type AdminTab = (typeof TABS)[number];

const TAB_LABELS: Record<AdminTab, string> = {
    users: "Users",
    "access-control": "Access Control",
    settings: "Settings",
    "plugin-publishers": "Plugin publishers",
};

export default function AdminLayout() {
    const navigate = useNavigate();
    const { pathname } = useLocation();
    const segments = pathname.split("/").filter(Boolean);
    const last = segments[segments.length - 1] ?? "users";
    const activeTab: AdminTab = (TABS as readonly string[]).includes(last)
        ? (last as AdminTab)
        : "users";

    return (
        <div style={{ display: "flex", flexDirection: "column", height: "100%" }}>
            <div
                style={{
                    flexShrink: 0,
                    padding: `${space[2]} ${space[4]}`,
                    background: palette.rail,
                    borderBottom: `1px solid ${palette.border}`,
                }}
            >
                <ViewTabs
                    value={activeTab}
                    onChange={(v) => navigate(`/admin/${v}`)}
                    options={TABS.map((t) => ({ value: t, label: TAB_LABELS[t] }))}
                />
            </div>
            <div style={{ flex: 1, minHeight: 0, overflow: "auto" }}>
                {getSessionUser()?.role === "admin" ? (
                    <Outlet />
                ) : (
                    <StateView state="denied" what="server administration" role="admin" />
                )}
            </div>
        </div>
    );
}
