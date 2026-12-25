import type { T } from "@/i18n";
import { hostState } from "@/lib/time";

import type { TreeHost } from "./hostTree";

/** How the state of a host reads. */
export const presenceOf = (t: T, { state, machine }: TreeHost): ReturnType<typeof hostState> =>
    state === "waiting" ? { tone: "info", label: t("common:host.waiting") } : hostState(machine);
