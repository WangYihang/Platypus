import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";

/** The release whose pages these are. */
export const VERSION = "v2.1.0";
export const USER: api.UserBody = { id: world.visitor.id, username: world.visitor.name, role: world.visitor.role };
