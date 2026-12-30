import { useState } from "react";

import { lazyDialog } from "@/components/lazyPart";
import { withTexts } from "@/i18n";
import type { Host } from "@/lib/api";

const LookOnlyDialog = lazyDialog(withTexts(() => import("./LookOnlyDialog"), "lookOnly"));

/** The dialog that says what a look-only host allows, and what opens it. */
export function useRules(host: Host) {
    const [open, setOpen] = useState(false);
    const dialog = open && <LookOnlyDialog os={host.os} onClose={() => setOpen(false)} />;
    return { show: () => setOpen(true), dialog };
}
