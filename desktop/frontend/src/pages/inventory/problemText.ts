import type { Problem } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";
import { word } from "@/i18n";

/** The views of the host that show a problem's thing. */
export const PROBLEM_VIEWS: Partial<Record<InventoryKind, string>> = { hardware: "hardware", services: "services", backups: "backups" };

export const problemTitle = (p: Problem) => word("problems:title", p.problem, p.title);

/** Which thing it is, and what the host says about it. */
export const problemDetail = (p: Problem) =>
    // Most details start with the name.
    [p.detail?.includes(p.name ?? "") ? "" : p.name, p.detail].filter(Boolean).join(": ");
