import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import SubNav from "@/layout/SubNav";
import { useT } from "@/i18n";

// InventoryShell is what was collected from the project's hosts: a search
// over all of them, and some of them side by side.
export default function InventoryShell() {
    const t = useT();
    return (
        <PageShell
            title={t("inventory:title")}
            subtitle={t("inventory:subtitle")}
            tabs={<SubNav of="inventory" />}
            flush
        >
            <GatedOutlet />
        </PageShell>
    );
}
