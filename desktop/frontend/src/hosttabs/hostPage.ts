import { withTexts } from "@/i18n";

/** The code of the page of a host, and its texts. */
export const loadHostPage = withTexts(
    () => import("@/routes/HostViewRoute"),
    "activities", "alerts", "collected", "findings", "host", "hosts", "inventory", "logs", "plugins", "prepare", "problems", "security", "system", "terminal",
);
