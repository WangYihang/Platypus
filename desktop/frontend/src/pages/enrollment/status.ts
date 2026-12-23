// What the UI calls the states of install commands and tokens, and their tones (ui/badge).
// "pending" is blue, "ready to be used": green would read as done and grey as stale.

import type { ReactNode } from "react";
import { t } from "@/i18n";

export type EnrollmentStatus =
    | "pending"
    | "active"
    | "consumed"
    | "expired"
    | "revoked";

export type StatusTone = "neutral" | "success" | "warning" | "danger" | "info";

export const STATUS_LABEL: Record<EnrollmentStatus, string> = {
    get pending() { return t("enrollment:status.pending"); },
    get active() { return t("enrollment:status.active"); },
    get consumed() { return t("enrollment:status.consumed"); },
    get expired() { return t("enrollment:status.expired"); },
    get revoked() { return t("enrollment:status.revoked"); },
};

export const STATUS_TONE: Record<EnrollmentStatus, StatusTone> = {
    pending: "info",
    active: "info",
    consumed: "success",
    expired: "warning",
    revoked: "danger",
};

// Re-exported as a function so call sites stay short. The component
// import lives in the consuming pages (EnrollmentPage / PATs list)
// so this module stays a pure-data leaf — easier to unit-test.
export type StatusBadgeRenderer = (status: EnrollmentStatus) => ReactNode;
