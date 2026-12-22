import { Badge } from "@/components/ui/badge";
import { INVENTORY_MASK } from "@/lib/inventoryKinds";

// HiddenValue is a value from the inventory. One the server hides says so,
// rather than look empty or be taken for text on the host.
export default function HiddenValue({
    value,
    why = "This may hold a secret. Seeing it needs inventory:secrets",
}: {
    value: string;
    why?: string;
}) {
    if (value === INVENTORY_MASK) return <Badge title={why}>Hidden</Badge>;
    return <span className="font-mono wrap-anywhere">{value}</span>;
}
