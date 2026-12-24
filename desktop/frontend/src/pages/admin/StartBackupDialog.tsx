import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { type ServerBackupFile, startServerBackup } from "@/lib/api";
import { ApiError } from "@/lib/apiError";

// StartBackupDialog asks for the password of the file and starts the backup.
export default function StartBackupDialog({ minPassword, onClose, onStarted }: { minPassword: number; onClose: () => void; onStarted: (file: ServerBackupFile) => void }) {
    const t = useT();
    const [password, setPassword] = useState("");
    const [repeated, setRepeated] = useState("");
    const [recordings, setRecordings] = useState(false);
    // The server counts characters too, not UTF-16 units.
    const longEnough = Array.from(password).length >= minPassword;

    async function start() {
        try {
            onStarted(await startServerBackup({ password, recordings }));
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
            submitDisabled={!longEnough || password !== repeated}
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
        </FormDialog>
    );
}
