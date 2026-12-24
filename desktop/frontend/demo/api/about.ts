import type * as api from "@/lib/api/schema.gen";

import { ADA } from "../world/people";

/** The release whose pages these are. */
export const VERSION = "v2.0.0";
/** The visitor is ada, an administrator, so that every page can be seen. */
export const USER: api.UserBody = { id: ADA.id, username: ADA.name, role: ADA.role };
