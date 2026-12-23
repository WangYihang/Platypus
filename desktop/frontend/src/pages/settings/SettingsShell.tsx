import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import SubNav from "@/layout/SubNav";
import { useT } from "@/i18n";

// SettingsShell is the project's settings, one section per sub-tab. Every
// member may open it; the sections ask for the role they need.
export default function SettingsShell() {
    const t = useT();
    return (
        <PageShell title={t("layout:nav.settings")} tabs={<SubNav of="settings" />}>
            <GatedOutlet />
        </PageShell>
    );
}
