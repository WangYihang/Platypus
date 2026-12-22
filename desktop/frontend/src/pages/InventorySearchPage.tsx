import type { ComponentType } from "react";
import { useSearchParams } from "react-router-dom";

import PageShell from "@/components/PageShell";
import ViewTabs from "@/components/ViewTabs";
import { useCurrentProject } from "@/layout/ProjectShell";

import EnvSearch from "./inventory/EnvSearch";
import HistorySearch from "./inventory/HistorySearch";
import LoginSearch from "./inventory/LoginSearch";
import SSHKeySearch from "./inventory/SSHKeySearch";

const KINDS: { value: string; label: string; Search: ComponentType }[] = [
    { value: "env", label: "Environment", Search: EnvSearch },
    { value: "history", label: "Command history", Search: HistorySearch },
    { value: "ssh-keys", label: "SSH keys", Search: SSHKeySearch },
    { value: "logins", label: "Logins", Search: LoginSearch },
];

// InventorySearchPage searches what was collected from every host of the
// project (#464). The server applies the same permissions and redaction
// as to the views of one host.
export default function InventorySearchPage() {
    const project = useCurrentProject();
    const [params, setParams] = useSearchParams();
    const { value, Search } = KINDS.find((k) => k.value === params.get("kind")) ?? KINDS[0];
    return (
        <PageShell
            title="Inventory"
            subtitle="Search what was collected from all of the project's hosts."
            tabs={
                <ViewTabs value={value} onChange={(kind) => setParams({ kind }, { replace: true })} options={KINDS} />
            }
        >
            <Search key={project.id} />
        </PageShell>
    );
}
