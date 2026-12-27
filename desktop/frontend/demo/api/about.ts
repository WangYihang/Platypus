import type * as api from "@/lib/api/schema.gen";

import { RELEASE } from "../../../../website/site.config";
import { world } from "../world/current";

/** The release whose pages these are. */
export const VERSION = RELEASE;
export const USER: api.UserBody = { id: world.visitor.id, username: world.visitor.name, role: world.visitor.role };
