import type { ServerColumn } from "@/components/DataTable";
import OptionSelect from "@/components/OptionSelect";
import { type SSHKeyMatch, searchProjectSSHKeys } from "@/lib/api";
import { SSH_KEY_COLUMNS, sshKeyID } from "@/pages/host/plugins/sys-ssh-audit/sshKeyColumns";

import SearchPanel, { SearchField } from "./SearchPanel";
import { useT } from "@/i18n";

const BLANK = { text: "", kind: "" };

// A SHA256 fingerprint is 43 characters of base64.
const FINGERPRINT = /^(SHA256:)?[A-Za-z0-9+/]{43}=?$/;

const columns = (): ServerColumn<SSHKeyMatch>[] =>
    SSH_KEY_COLUMNS.map((c) => (c.id === "user" ? { ...c, primary: false, phone: "beside" } : c));

// SSHKeySearch finds where a key is trusted, or which host has it.
export default function SSHKeySearch() {
    const t = useT();
    return (
        <SearchPanel
            id="ssh-key-matches"
            noun="SSH key"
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
            columns={columns}
            rowID={sshKeyID}
        />
    );
}
