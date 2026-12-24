import { useState } from "react";
import { toast } from "sonner";

import AccountPasswordField from "@/components/AccountPasswordField";
import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { type ServerBackupFile, linkServerBackup, startServerBackup } from "@/lib/api";
import { ApiError } from "@/lib/apiError";

// StartBackupDialog asks for the two passwords and starts the backup.
export function StartBackupDialog({ minPassword, onClose, onStarted }: { minPassword: number; onClose: () => void; onStarted: (file: ServerBackupFile) => void }) {
    const t = useT();
    const [password, setPassword] = useState("");
    const [repeated, setRepeated] = useState("");
    const [recordings, setRecordings] = useState(false);
    const [account, setAccount] = useState("");
    // The server counts characters too, not UTF-16 units.
    const longEnough = Array.from(password).length >= minPassword;

    async function start() {
        try {
            onStarted(await startServerBackup({ account_password: account, password, recordings }));
        } catch (e) {
            // The general text for this code speaks of a host.
            if (e instanceof ApiError && e.code === "no_space") throw new Error(t("admin:backup.web.noSpace"), { cause: e });
            throw e;
        }
    }

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={t("admin:backup.web.form.title")}
            description={t("admin:backup.web.form.description")}
            submitLabel={t("admin:backup.web.form.submit")}
            submitDisabled={!longEnough || password !== repeated || !account}
            onSubmit={start}
        >
            <Field label={t("admin:backup.web.form.password")} hint={t("admin:backup.web.form.passwordHint", { count: minPassword })}>
                <Input type="password" autoComplete="new-password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            <Field
                label={t("admin:backup.web.form.repeat")}
                error={repeated && !password.startsWith(repeated) && t("admin:backup.web.form.mismatch")}
            >
                <Input type="password" autoComplete="new-password" value={repeated} onChange={(e) => setRepeated(e.target.value)} />
            </Field>
            <div>
                <CheckboxLabel checked={recordings} onChange={setRecordings}>
                    {t("admin:backup.web.form.recordings")}
                </CheckboxLabel>
                <p className="text-xs text-text-muted">{t("admin:backup.web.form.recordingsHint")}</p>
            </div>
            <AccountPasswordField value={account} onChange={setAccount} />
        </FormDialog>
    );
}

// DownloadBackupDialog asks for the password and lets the browser download
// the file, which shows how far it is and can go on after a break.
export function DownloadBackupDialog({ onClose }: { onClose: () => void }) {
    const t = useT();
    const [account, setAccount] = useState("");

    async function download() {
        const a = document.createElement("a");
        a.href = await linkServerBackup(account);
        a.download = "";
        a.click();
        toast.success(t("admin:backup.web.downloadForm.busy"));
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={t("admin:backup.web.downloadForm.title")}
            description={t("admin:backup.web.downloadForm.description")}
            submitLabel={t("admin:backup.web.download")}
            submitDisabled={!account}
            onSubmit={download}
        >
            <AccountPasswordField value={account} onChange={setAccount} autoFocus />
        </FormDialog>
    );
}
