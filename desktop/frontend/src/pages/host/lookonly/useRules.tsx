import { useState } from "react";

import { lazyDialog } from "@/components/lazyPart";
import { withTexts } from "@/i18n";
import type { LookOnlyHost } from "@/lib/lookOnly";

const LookOnlyDialog = lazyDialog(withTexts(() => import("./LookOnlyDialog"), "lookOnly"));

/** The dialog that says what a look-only host of this kind allows, and what opens it. */
export function useRules(host: LookOnlyHost) {
    const [open, setOpen] = useState(false);
    const dialog = open && <LookOnlyDialog host={host} onClose={() => setOpen(false)} />;
    return { show: () => setOpen(true), dialog };
}
