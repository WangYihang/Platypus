import { Badge } from "@/components/ui/badge";
import { INVENTORY_MASK } from "@/lib/inventoryKinds";
import { useT } from "@/i18n";

// HiddenValue is a value from the inventory. One the server hides says so,
// rather than look empty or be taken for text on the host.
export default function HiddenValue({
    value,
    why,
}: {
    value: string;
    why?: string;
}) {
    const t = useT();
    if (value === INVENTORY_MASK) return <Badge title={why ?? t("system:shared.hidden.maybeSecret")}>{t("system:shared.hidden.label")}</Badge>;
    return <span className="font-mono wrap-anywhere">{value}</span>;
}
