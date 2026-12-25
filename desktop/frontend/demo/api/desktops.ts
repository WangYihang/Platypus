import type * as api from "@/lib/api/schema.gen";

import { P, type Routes } from "./server";

/** No made-up host has a desktop to show, so the server has the switch off, as it comes. */
export const desktopRoutes: Routes = {
    [`GET ${P}/desktop_policy`]: (): api.DesktopPolicyResponse => ({ enabled: false, server_enabled: false, clipboard: false, recorded: true, ports: ["vnc:5900"] }),
};
