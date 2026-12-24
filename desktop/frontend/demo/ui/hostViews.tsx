import type { HostViewKey } from "@/pages/host/views";
import { HOST_VIEW_COMPONENTS as ALL } from "@/pages/host/plugins/registry";

import { MISSING_VIEWS } from "./missing";
import NotInDemo from "./NotInDemo";

/** Takes the place of the registry: the views that the demo has data for. */
export const HOST_VIEW_COMPONENTS = Object.fromEntries(Object.entries(ALL).map(([key, View]) => [key, MISSING_VIEWS.has(key as HostViewKey) ? NotInDemo : View])) as typeof ALL;
