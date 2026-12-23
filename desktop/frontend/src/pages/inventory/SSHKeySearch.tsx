import { useMemo } from "react";

import type { ServerColumn } from "@/components/DataTable";
import OptionSelect from "@/components/OptionSelect";
import { type SSHKeyMatch, searchProjectSSHKeys } from "@/lib/api";
import { sshKeyColumns, sshKeyID } from "@/pages/host/plugins/sys-ssh-audit/sshKeyColumns";

import SearchPanel, { SearchField } from "./SearchPanel";
import { type T, useT } from "@/i18n";

const BLANK = { text: "", kind: "" };

// A SHA256 fingerprint is 43 characters of base64.
const FINGERPRINT = /^(SHA256:)?[A-Za-z0-9+/]{43}=?$/;

const matchColumns = (t: T): ServerColumn<SSHKeyMatch>[] =>
    sshKeyColumns(t).map((c) => (c.id === "user" ? { ...c, primary: false, phone: "beside" } : c));

// SSHKeySearch finds where a key is trusted, or which host has it.
export default function SSHKeySearch() {
    const t = useT();
    const columns = useMemo(() => matchColumns(t), [t]);
    return (
        <SearchPanel
            id="ssh-key-matches"
            noun="SSH key"
            view="ssh"
            blank={BLANK}
            fields={(d, change, choose) => (
                <>
                    <SearchField
                        label="Fingerprint, or part of the comment"
                        className="w-80 max-w-full"
                        value={d.text}
                        onChange={(text) => change({ text })}
                    />
                    <OptionSelect
                        aria-label="Kind"
                        size="sm"
                        value={d.kind}
                        onChange={(kind) => choose({ kind })}
                        options={[
                            { value: "", label: "All keys" },
                            { value: "authorized", label: "Authorized keys" },
                            { value: "host", label: "Host keys" },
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
            columns={columns}
            rowID={sshKeyID}
        />
    );
}
