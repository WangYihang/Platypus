// The steps of the wizard, in order.
export { type PlatformsState } from "../../enrollment/platforms";

export const STEPS = [
    "pick_preset",
    "server",
    "download_tls",
    "os",
    "arch",
    "ttl",
    "pat_max_uses",
    "auto_approve",
    "baseline_plugins",
    "description",
    "review",
    "run",
] as const;
export type Step = (typeof STEPS)[number];
