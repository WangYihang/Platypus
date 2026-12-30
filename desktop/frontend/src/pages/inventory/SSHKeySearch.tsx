import { Suspense, useState } from "react";
import { Trash2 } from "lucide-react";

import type { ServerColumn } from "@/components/DataTable";
import OptionSelect from "@/components/OptionSelect";
import { lazyPart } from "@/components/lazyPart";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { MAX_SSH_KEYS, type SSHKeyMatch, searchProjectSSHKeys } from "@/lib/api";
import { useAccess } from "@/lib/useAccess";
import { sshKeyColumns, sshKeyID } from "@/pages/host/plugins/sys-ssh-audit/sshKeyColumns";

import SearchPanel, { SearchField } from "./SearchPanel";
import { type T, useT, withTexts } from "@/i18n";

const RemoveKeysDialog = lazyPart(
    withTexts(() => import("./RemoveKeysDialog"), "collected", "hosts", "inventory", "system"),
    ({ onClose }) => ({ open: true, onOpenChange: onClose }),
);

const BLANK = { text: "", kind: "" };

// A SHA256 fingerprint is 43 characters of base64.
const FINGERPRINT = /^(SHA256:)?[A-Za-z0-9+/]{43}=?$/;

const matchColumns = (t: T): ServerColumn<SSHKeyMatch>[] =>
    sshKeyColumns(t).map((c) => (c.id === "user" ? { ...c, primary: false, phone: "beside" } : c));

/** The keys that let somebody in, each once. */
const keysOf = (rows: readonly SSHKeyMatch[]) => [
    ...new Map(rows.filter((k) => k.kind === "authorized").map((k) => [k.fingerprint, k])).values(),
];

// SSHKeySearch finds where a key is trusted, or which host has it.
export default function SSHKeySearch() {
    const t = useT();
    const project = useCurrentProject();
    const { can } = useAccess(project.id);
    const [removing, setRemoving] = useState<SSHKeyMatch[] | null>(null);
    const remove = (rows: SSHKeyMatch[]) => {
        const keys = keysOf(rows);
        return (
            <Button size="sm" variant="outline" disabled={keys.length === 0 || keys.length > MAX_SSH_KEYS} onClick={() => setRemoving(keys)}>
                <Trash2 />
                {t("inventory:removeKeys.open")}
            </Button>
        );
    };
    return (
        <>
            <SearchPanel
                id="ssh-key-matches"
                noun="SSH key"
                kind="ssh_audit"
                view="ssh"
                blank={BLANK}
                fields={(d, change, choose) => (
                    <>
                        <SearchField
                            label={t("inventory:search.key")}
                            className="w-80 max-w-full"
                            value={d.text}
                            onChange={(text) => change({ text })}
                        />
                        <OptionSelect
                            aria-label={t("inventory:search.kind")}
                            size="sm"
                            value={d.kind}
                            onChange={(kind) => choose({ kind })}
                            options={[
                                { value: "", label: t("inventory:search.allKeys") },
                                { value: "authorized", label: t("inventory:search.authorizedKeys") },
                                { value: "host", label: t("inventory:search.hostKeys") },
                            ]}
                        />
                    </>
                )}
                search={(projectID, d, cursor) => {
                    const text = d.text.trim();
                    return searchProjectSSHKeys(projectID, {
                        [FINGERPRINT.test(text) ? "fingerprint" : "comment"]: text,
                        kind: d.kind,
                        cursor,
                    });
                }}
                columns={matchColumns}
                rowID={sshKeyID}
                selection={
                    can("hosts:exec") ? { label: (k) => `${k.hostname} ${k.user ?? ""} ${k.fingerprint}`, actions: remove } : undefined
                }
            />
            {removing && (
                <Suspense fallback={null}>
                    <RemoveKeysDialog projectID={project.id} keys={removing} onClose={() => setRemoving(null)} />
                </Suspense>
            )}
        </>
    );
}
