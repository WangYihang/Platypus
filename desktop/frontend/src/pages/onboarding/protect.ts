/** The step after the first administrator was created: ProtectAccount. */
export const PROTECT = "/setup";

/** With where to go after it. Without this the step is not shown. */
export const protectState = (state: unknown) => ({ ...(state as object | null), firstAdmin: true });

export const isFirstAdmin = (state: unknown) => !!(state as { firstAdmin?: boolean } | null)?.firstAdmin;
