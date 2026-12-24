import type { HostViewKey } from "@/pages/host/views";
import { HOST_VIEW_COMPONENTS as ALL } from "@/pages/host/plugins/registry";

import NotInDemo from "./NotInDemo";

const IN_DEMO = new Set<HostViewKey>(["info", "usage", "files", "processes", "services", "disks", "disk-space", "mounts", "containers", "network", "logs"]);

/** Takes the place of the registry: the views that the demo has data for. */
export const HOST_VIEW_COMPONENTS = Object.fromEntries(Object.entries(ALL).map(([key, View]) => [key, IN_DEMO.has(key as HostViewKey) ? View : NotInDemo])) as typeof ALL;
