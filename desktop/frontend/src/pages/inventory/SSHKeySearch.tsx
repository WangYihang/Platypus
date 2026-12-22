import type { ServerColumn } from "@/components/DataTable";
import OptionSelect from "@/components/OptionSelect";
import { type SSHKeyMatch, searchProjectSSHKeys } from "@/lib/api";
import { SSH_KEY_COLUMNS, sshKeyID } from "@/pages/host/plugins/sys-ssh-audit/sshKeyColumns";

import SearchPanel, { SearchField } from "./SearchPanel";

const BLANK = { text: "", kind: "" };

// A SHA256 fingerprint is 43 characters of base64.
const FINGERPRINT = /^(SHA256:)?[A-Za-z0-9+/]{43}=?$/;

const COLUMNS: ServerColumn<SSHKeyMatch>[] = SSH_KEY_COLUMNS.map((c) =>
    c.id === "user" ? { ...c, primary: false, phone: "beside" } : c,
);

// SSHKeySearch finds where a key is trusted, or which host has it.
export default function SSHKeySearch() {
    return (
        <SearchPanel
            id="ssh-key-matches"
            noun="SSH key"
            view="ssh"
            blank={BLANK}
            fields={(d, change) => (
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
                        onChange={(kind) => change({ kind })}
                        options={[
                            { value: "", label: "All keys" },
                            { value: "authorized", label: "Authorized keys" },
                            { value: "host", label: "Host keys" },
                        ]}
                    />
                </>
            )}
            ready={(d) => d.text.trim() !== ""}
            search={(projectID, d, cursor) => {
                const text = d.text.trim();
                return searchProjectSSHKeys(projectID, {
                    [FINGERPRINT.test(text) ? "fingerprint" : "comment"]: text,
                    kind: d.kind,
                    cursor,
                });
            }}
            columns={COLUMNS}
            rowID={sshKeyID}
        />
    );
}
