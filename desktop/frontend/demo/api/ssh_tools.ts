import type * as api from "@/lib/api/schema.gen";

import { perProject } from "../world/world";
import { P, type Routes } from "./server";

const policies = perProject((): api.SshPolicyResponse => ({ enabled: true, recorded: true }));

export const sshToolRoutes: Routes = {
    [`GET ${P}/ssh_policy`]: ({ at }) => policies(at.project),
    [`PUT ${P}/ssh_policy`]: async (c) => Object.assign(policies(c.at.project), await c.json<{ enabled: boolean }>()),
};
