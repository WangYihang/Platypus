import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import SubNav from "@/layout/SubNav";

// InventoryShell is what was collected from the project's hosts: a search
// over all of them, and some of them side by side.
export default function InventoryShell() {
    return (
        <PageShell
            title="Inventory"
            subtitle="What was collected from the project's hosts."
            tabs={<SubNav of="inventory" />}
            flush
        >
            <GatedOutlet />
        </PageShell>
    );
}
