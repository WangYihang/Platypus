import { Link } from "react-router-dom";

import type { AutostartKind } from "@/lib/api";
import { useT } from "@/i18n";

// ToAutostart leads from a live list to the stored inventory of what starts
// by itself.
export function ToAutostart({ kind }: { kind: AutostartKind }) {
    const t = useT();
    return (
        <Link
            to={`../autostart?kind=${kind}`}
            relative="path"
            className="text-xs text-text-secondary underline underline-offset-2 hover:text-text-primary"
        >
            {t("system:autostart.whatOfThis")}
        </Link>
    );
}
