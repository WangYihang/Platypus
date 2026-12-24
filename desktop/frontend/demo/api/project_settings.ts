import type * as api from "@/lib/api/schema.gen";
import { POLICY_KINDS } from "@/lib/inventoryKinds";

import { DAY, HOUR, OPENED, now } from "../world/time";
import { perProject } from "../world/world";
import { USER } from "./about";
import { HOST, P, type Routes } from "./server";

const REDACTED = ["*TOKEN*", "*SECRET*", "*PASSWORD*", "*PASSWD*", "*PASSPHRASE*", "*_KEY", "*_KEY_*", "*APIKEY*", "*CREDENTIAL*", "*PRIVATE*", "*AUTH*", "*COOKIE*", "*SESSION*", "*_DSN", "DATABASE_URL", "*_PASS", "*_PWD"];

/** Names whose values a report and an AI client get masked. */
const SECRET = new RegExp(REDACTED.map((p) => `^${p.replaceAll("*", ".*")}$`).join("|"), "i");
export const masked = (name: string, value = "") => (SECRET.test(name) ? "[redacted]" : value);

const policies = perProject(({ id }): api.InventoryPolicyView => ({
    project_id: id, mode: "full", inherited: false, collect_env: true, collect_history: true, collect: Object.fromEntries(POLICY_KINDS.map(({ kind }) => [kind, true])), default_redact_patterns: REDACTED, redact_patterns: [],
    updated_at_unix: OPENED - 201 * DAY - 6 * HOUR, updated_by: USER.id,
}));

export const projectSettingRoutes: Routes = {
    [`GET ${P}/inventory/policy`]: ({ at }) => policies(at.project),
    [`GET ${HOST}/inventory/policy`]: ({ at }) => ({ ...policies(at.project), inherited: true }),
    // It is kept, but what the pages show stays.
    [`PUT ${P}/inventory/policy`]: async (c) => Object.assign(policies(c.at.project), await c.json<api.SetInventoryPolicyRequest>(), { updated_at_unix: now(), updated_by: USER.id }),
};
