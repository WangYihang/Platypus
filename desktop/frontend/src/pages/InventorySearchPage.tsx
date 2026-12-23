import type { ComponentType } from "react";
import { useSearchParams } from "react-router-dom";

import { PageBody } from "@/components/PageShell";
import ViewTabs from "@/components/ViewTabs";
import { useCurrentProject } from "@/layout/ProjectShell";

import EnvSearch from "./inventory/EnvSearch";
import HistorySearch from "./inventory/HistorySearch";
import LoginSearch from "./inventory/LoginSearch";
import SSHKeySearch from "./inventory/SSHKeySearch";
import { type TextKey, useT } from "@/i18n";
import type { NonEmpty } from "@/lib/list";

const KINDS: NonEmpty<{ value: string; label: TextKey; Search: ComponentType }> = [
    { value: "env", label: "inventory:kind.environment", Search: EnvSearch },
    { value: "history", label: "inventory:kind.command_history", Search: HistorySearch },
    { value: "ssh-keys", label: "inventory:search.sshKeys", Search: SSHKeySearch },
    { value: "logins", label: "inventory:kind.auth_events", Search: LoginSearch },
];

// InventorySearchPage searches what was collected from every host of the
// project (#464). The server applies the same permissions and redaction
// as to the views of one host.
export default function InventorySearchPage() {
    const t = useT();
    const project = useCurrentProject();
    const [params, setParams] = useSearchParams();
    const { value, Search } = KINDS.find((k) => k.value === params.get("kind")) ?? KINDS[0];
    return (
        <PageBody>
            <ViewTabs
                value={value}
                onChange={(kind) => setParams({ kind }, { replace: true })}
                options={KINDS.map((k) => ({ value: k.value, label: t(k.label) }))}
            />
            <Search key={project.id} />
        </PageBody>
    );
}
