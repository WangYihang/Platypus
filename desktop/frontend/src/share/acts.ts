import type { HostActPayload } from "@/lib/notify";

// More would hide what they are shown above.
const MAX_ACTS = 3;

/** acts with one more, without the oldest if there are too many. */
export const withAct = (acts: HostActPayload[] = [], act: HostActPayload) => [...acts, act].slice(-MAX_ACTS);
