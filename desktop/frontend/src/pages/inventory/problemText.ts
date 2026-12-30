import type { Problem } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";
import { detailText } from "@/lib/detailText";
import { findingText, findingsTitled } from "@/lib/findingText";
import { nth } from "@/lib/list";

/** The views of the host that show a problem's thing. */
export const PROBLEM_VIEWS: Partial<Record<InventoryKind, string>> = { hardware: "hardware", services: "services", backups: "backups" };
export const PROBLEM_KINDS: readonly InventoryKind[] = ["hardware", "services", "backups"];

/** In the user's language: its title, what it means and what to do. */
export const problemText = (p: Problem) => findingText(`${p.kind}.${p.problem}`, p);

/** The problems with q in the title that the user reads, for the server, which
 *  searches the English one. */
export const problemsTitled = (q: string) => findingsTitled(q).filter((id) => nth(id.split("."), 0) in PROBLEM_VIEWS);

/** Which thing it is, and what the host says about it. */
export const problemDetail = (p: Problem) =>
    // Most details start with the name.
    [p.detail?.includes(p.name ?? "") ? "" : p.name, p.detail && detailText(p.detail)].filter(Boolean).join(": ");
