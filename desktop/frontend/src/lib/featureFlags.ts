// featureFlags — compile-time gates for in-progress UI.
//
// Features sit behind a flag while their backend lands on a staggered
// schedule. Flip to true once the full stack is wired and QA signs
// off. Kept dead-simple — no runtime toggle, no remote config — so
// there's no doubt about what a given build shipped.

export const featureFlags = {
    // The graph of the hosts.
    topology: true,
} as const;

export type FeatureName = keyof typeof featureFlags;
