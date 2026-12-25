import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import { type ProjectSecret, createProjectSecret, listProjectSecrets } from "@/lib/api";
import { useT } from "@/i18n";

/** The id in {"$secret": "sec_..."}, or "". */
export function secretID(value: unknown): string {
    const id = value && typeof value === "object" ? (value as { $secret?: unknown }).$secret : undefined;
    return typeof id === "string" ? id : "";
}

// SecretPicker chooses a secret of the project by its name, or makes a new one. Its value
// is the reference that the server replaces with the secret.
export default function SecretPicker({
    id,
    projectID,
    value,
    onChange,
    whyNot,
}: {
    id: string;
    projectID: string;
    value: unknown;
    onChange: (reference: { $secret: string } | undefined) => void;
    /** Why the caller may not choose secrets, or "". */
    whyNot: string;
}) {
    const t = useT();
    const [adding, setAdding] = useState(false);
    const secrets = useQuery({
        queryKey: ["project-secrets", projectID],
        queryFn: () => listProjectSecrets(projectID),
        enabled: whyNot === "",
        retry: false,
    });
    const chosen = secretID(value);
    if (whyNot) {
        return (
            <div className="space-y-1">
                <OptionSelect id={id} disabled title={whyNot} value={chosen} onChange={() => undefined}
                    options={[{ value: "", label: t("plugins:secret.none") }, ...(chosen ? [{ value: chosen, label: t("plugins:secret.chosen") }] : [])]} />
                <p className="text-xs text-text-muted">{whyNot}</p>
            </div>
        );
    }
    const now = current(secrets.data ?? [], chosen);
    const gone = chosen && secrets.data && now?.revoked !== false;
    const options = [
        { value: "", label: t("plugins:secret.none") },
        ...(gone ? [{ value: chosen, label: now ? t("plugins:secret.gone", { name: now.name }) : t("plugins:secret.unknown") }] : []),
        ...(secrets.data ?? []).filter((s) => !s.revoked).map((s) => ({ value: s.secret_id, label: s.name })),
    ];
    return (
        <div className="space-y-2">
            <div className="flex gap-2">
                <OptionSelect
                    id={id}
                    className="min-w-0 flex-1"
                    disabled={!secrets.data}
                    placeholder={t("plugins:secret.choose")}
                    value={gone ? chosen : (now?.secret_id ?? "")}
                    onChange={(v) => onChange(v ? { $secret: v } : undefined)}
                    options={options}
                />
                <Button type="button" variant="outline" aria-expanded={adding} onClick={() => setAdding(!adding)}>
                    <Plus className="size-3.5" />
                    {t("plugins:secret.add")}
                </Button>
            </div>
            <InlineError error={secrets.error} onRetry={secrets.refetch} />
            {adding && (
                <NewSecret
                    projectID={projectID}
                    onCreated={(s) => {
                        onChange({ $secret: s.secret_id });
                        setAdding(false);
                    }}
                />
            )}
        </div>
    );
}

// current is the secret that a choice of id means now: after a revocation the one that has
// its name, as on the server.
function current(secrets: ProjectSecret[], id: string): ProjectSecret | undefined {
    const picked = secrets.find((s) => s.secret_id === id);
    return picked?.revoked ? (secrets.find((s) => !s.revoked && s.name === picked.name) ?? picked) : picked;
}

function NewSecret({ projectID, onCreated }: { projectID: string; onCreated: (s: ProjectSecret) => void }) {
    const t = useT();
    const client = useQueryClient();
    const [name, setName] = useState("");
    const [value, setValue] = useState("");
    const create = useMutation({
        mutationFn: () => createProjectSecret(projectID, { name: name.trim(), value }),
        onSuccess: async (s) => {
            await client.invalidateQueries({ queryKey: ["project-secrets", projectID] });
            onCreated(s);
        },
    });
    const ready = name.trim() !== "" && value !== "";
    return (
        <div
            role="group"
            aria-label={t("plugins:secret.add")}
            className="grid gap-3 rounded-md border border-border p-3"
            onKeyDown={(e) => {
                // Not the form around it.
                if (e.key !== "Enter" || !(e.target instanceof HTMLInputElement)) return;
                e.preventDefault();
                if (ready && !create.isPending) create.mutate();
            }}
        >
            <Field label={t("plugins:secret.name")}>
                <Input value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" />
            </Field>
            <Field label={t("plugins:secret.value")} hint={t("plugins:secret.valueHint")}>
                <Input type="password" value={value} onChange={(e) => setValue(e.target.value)} autoComplete="new-password" />
            </Field>
            <InlineError error={create.error} />
            <Button type="button" variant="secondary" className="justify-self-end" disabled={!ready} loading={create.isPending} onClick={() => create.mutate()}>
                {t("plugins:secret.create")}
            </Button>
        </div>
    );
}
