import { type FormEvent, type ReactNode, useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import Field from "@/components/Field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { humanizeError } from "@/lib/humanizeError";

interface Texts {
    title: string;
    label: string;
    hint: string;
    placeholder: string;
    none: string;
    duplicate: (name: string) => string;
    removeTitle: (name: string) => string;
    removeText: string;
}

interface Props {
    names: string[];
    texts: Texts;
    canChange: boolean;
    // What to say under an entry.
    remark?: (name: string) => ReactNode;
    // Each saves at once. The server says what is wrong with an entry.
    onAdd: (name: string) => Promise<void>;
    onRemove: (name: string) => Promise<void>;
}

// EntryList are short texts that a project allows, one per row.
export default function EntryList({ names, texts, canChange, remark, onAdd, onRemove }: Props) {
    const t = useT();
    const [removing, setRemoving] = useState<string | null>(null);
    return (
        <div className="grid gap-4">
            {canChange && <AddEntry names={names} texts={texts} onAdd={onAdd} />}
            {names.length === 0 && <p className="text-sm text-text-secondary">{texts.none}</p>}
            <ul className="divide-y divide-border empty:hidden" aria-label={texts.title}>
                {names.map((name) => (
                    <li key={name} className="flex items-center justify-between gap-3 py-2">
                        <div className="grid min-w-0 justify-items-start gap-1">
                            <span className="font-mono text-xs break-all">{name}</span>
                            {remark?.(name)}
                        </div>
                        {canChange && (
                            <Button
                                size="sm"
                                variant="ghost"
                                aria-label={t("common:removeNamed", { name })}
                                onClick={() => setRemoving(name)}
                            >
                                {t("common:actions.remove")}
                            </Button>
                        )}
                    </li>
                ))}
            </ul>
            <ConfirmDialog
                open={removing !== null}
                onOpenChange={(open) => !open && setRemoving(null)}
                title={texts.removeTitle(removing ?? "")}
                description={texts.removeText}
                confirmLabel={t("common:actions.remove")}
                destructive
                onConfirm={() => onRemove(removing!)}
            />
        </div>
    );
}

function AddEntry({ names, texts, onAdd }: Pick<Props, "names" | "texts" | "onAdd">) {
    const t = useT();
    const [text, setText] = useState("");
    const [error, setError] = useState("");
    const [saving, setSaving] = useState(false);
    const name = text.trim();

    async function add(e: FormEvent) {
        e.preventDefault();
        if (names.includes(name)) {
            setError(texts.duplicate(name));
            return;
        }
        setSaving(true);
        setError("");
        try {
            await onAdd(name);
            setText("");
        } catch (err) {
            setError(humanizeError(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <form className="grid gap-3" onSubmit={(e) => void add(e)}>
            <Field label={texts.label} hint={texts.hint} error={error}>
                <Input
                    className="font-mono text-xs"
                    value={text}
                    placeholder={texts.placeholder}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) => {
                        setText(e.target.value);
                        setError("");
                    }}
                />
            </Field>
            <Button type="submit" size="sm" className="w-fit" loading={saving} disabled={!name}>
                {t("common:actions.add")}
            </Button>
        </form>
    );
}
