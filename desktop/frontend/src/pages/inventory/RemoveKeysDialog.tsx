import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import CheckboxLabel from "@/components/CheckboxLabel";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import FormDialog from "@/components/FormDialog";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import { MAX_BULK_AGENTS, type SSHKeyMatch, listMatchingHosts, removeSSHKeys, searchProjectSSHKeys } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";
import { targetsFromHosts } from "@/pages/fleet/bulk/bulkTargets";
import { keyType, sshKeyID } from "@/pages/host/plugins/sys-ssh-audit/sshKeyColumns";
import { useOpenTask } from "@/pages/tasks/useOpenTask";
import { type T, useT } from "@/i18n";

const placeColumns = (t: T): CompleteColumn<SSHKeyMatch>[] => [
    { id: "host", header: t("common:column.host"), primary: true, cell: (k) => k.hostname },
    { id: "user", header: t("collected:facts.user"), phone: "beside", cell: (k) => <Mono>{k.user}</Mono> },
    { id: "file", header: t("collected:facts.file"), phone: "below", className: "font-mono text-xs text-text-secondary", cell: (k) => k.path },
    { id: "comment", header: t("collected:ssh.comment"), phone: "left", className: "text-text-secondary", cell: (k) => k.comment },
];

/** Every place of the project where the keys are, as last collected. */
async function placesOf(projectID: string, fingerprints: readonly string[]): Promise<SSHKeyMatch[]> {
    const found: SSHKeyMatch[] = [];
    for (const fingerprint of fingerprints) {
        let cursor: string | undefined;
        do {
            const page = await searchProjectSSHKeys(projectID, { fingerprint, kind: "authorized", cursor });
            found.push(...page.items);
            cursor = page.next_cursor;
        } while (cursor);
    }
    return found;
}

// RemoveKeysDialog removes keys from every host that is known to have them
// and, unless unticked, from the hosts where nobody has seen them yet (#650).
export default function RemoveKeysDialog({ projectID, keys, onClose }: { projectID: string; keys: readonly SSHKeyMatch[]; onClose: () => void }) {
    const t = useT();
    const openTask = useOpenTask();
    const [everywhere, setEverywhere] = useState(true);
    const [typed, setTyped] = useState("");
    const fingerprints = keys.map((k) => k.fingerprint);
    const { data, error, refetch } = useQuery({
        queryKey: qk.inventorySearch(projectID, "ssh-key-places", fingerprints),
        queryFn: async () => {
            const [places, hosts] = await Promise.all([placesOf(projectID, fingerprints), listMatchingHosts(projectID, {})]);
            const having = new Set(places.map((k) => k.host_id));
            const taking = hosts.filter((h) => !h.look_only);
            return {
                places,
                lookOnly: hosts.filter((h) => h.look_only && having.has(h.id)).length,
                known: targetsFromHosts(taking.filter((h) => having.has(h.id))),
                others: targetsFromHosts(
                    taking.filter((h) => !having.has(h.id) && h.os === "linux" && h.approval_status === "approved"),
                ),
            };
        },
        // What is confirmed must not change under the reader.
        staleTime: Infinity,
        gcTime: 0,
    });
    const agentIDs = data ? [...data.known, ...(everywhere ? data.others : [])] : [];
    const n = agentIDs.length;
    return (
        <FormDialog
            open
            wide
            destructive
            onOpenChange={(open) => !open && onClose()}
            title={t("inventory:removeKeys.title", { count: keys.length })}
            description={t("inventory:removeKeys.description")}
            submitLabel={t("inventory:removeKeys.submit", { count: n })}
            submitDisabled={n === 0 || n > MAX_BULK_AGENTS || !countTyped(n, typed)}
            onSubmit={async (here) => {
                const task = await removeSSHKeys(projectID, { agent_ids: agentIDs, fingerprints });
                if (!here()) return;
                onClose();
                openTask(task);
            }}
            data-testid="remove-keys-dialog"
        >
            <ul className="grid gap-2 text-sm">
                {keys.map((k) => (
                    <li key={k.fingerprint}>
                        {k.comment || t("collected:facts.none")} <span className="text-text-secondary">· {keyType(k.key_type, k.bits)}</span>
                        <div className="font-mono text-xs wrap-anywhere text-text-muted">{k.fingerprint}</div>
                    </li>
                ))}
            </ul>
            {!data ? (
                <StateView state="loading" what={t("inventory:removeKeys.loading")} error={error} onRetry={refetch} />
            ) : (
                <>
                    <section className="grid gap-1.5">
                        <h3 className="text-sm font-medium">
                            {t("inventory:removeKeys.known", { count: data.known.length, places: data.places.length })}
                        </h3>
                        <div className="max-h-64 overflow-auto">
                            <DataTable<SSHKeyMatch>
                                mode="complete"
                                id="ssh-key-places"
                                noun="SSH key"
                                state={FIXED_TABLE}
                                columns={placeColumns(t)}
                                rows={data.places}
                                rowID={sshKeyID}
                                empty={null}
                            />
                        </div>
                    </section>
                    {data.others.length > 0 && (
                        <div>
                            <CheckboxLabel checked={everywhere} onChange={setEverywhere}>
                                <span className="text-text-primary">{t("inventory:removeKeys.others", { count: data.others.length })}</span>
                            </CheckboxLabel>
                            <p className="pl-6 text-sm text-text-secondary">{t("inventory:removeKeys.othersHint")}</p>
                        </div>
                    )}
                    {data.lookOnly > 0 && <p className="text-sm text-text-secondary">{t("inventory:removeKeys.lookOnly", { count: data.lookOnly })}</p>}
                    <p className="text-sm text-text-secondary">{t("inventory:removeKeys.lastWayIn")}</p>
                    {n > MAX_BULK_AGENTS && (
                        <p className="text-sm text-danger">{t("inventory:removeKeys.tooMany", { max: MAX_BULK_AGENTS, n })}</p>
                    )}
                    <TypedCount n={n} typed={typed} onChange={setTyped} />
                </>
            )}
        </FormDialog>
    );
}
