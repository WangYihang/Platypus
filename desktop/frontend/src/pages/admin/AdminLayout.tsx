import ConfirmIdentity from "@/components/ConfirmIdentity";
import GatedOutlet from "@/layout/GatedOutlet";
import SubNav from "@/layout/SubNav";

// AdminLayout is the sub-tabs of /admin/*. Each page below keeps its own
// heading.
export default function AdminLayout() {
    return (
        <div className="flex h-full flex-col">
            <div className="shrink-0 px-4 pt-4 empty:hidden md:px-8">
                <SubNav of="admin" />
            </div>
            <div className="min-h-0 flex-1 overflow-auto">
                <GatedOutlet />
            </div>
            <ConfirmIdentity />
        </div>
    );
}
