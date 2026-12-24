import type { HostViewKey } from "@/pages/host/views";

const PROJECT = "/projects/:projectSlug";

/** The pages that the demo has no data for. */
export const MISSING_PAGES = new Set([
    ...["users", "access-control", "settings", "plugin-publishers"].map((p) => `/admin/${p}`), "/account/tokens", "/account/ai-agents", "/account/ai-agents/connect", "/marketplace",
    ...["hosts/enrollment/install", "hosts/enrollment/tokens", "settings/collection", "settings/members", "settings/port-forwarding"].map((p) => `${PROJECT}/${p}`),
]);

export const MISSING_VIEWS = new Set<HostViewKey>([
    "port-forwarding", "reports",
]);
