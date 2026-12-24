import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { nth } from "@/lib/list";
import { useOnValueChange, useResetOnOpen } from "@/lib/useOnValueChange";
import {
    type IssueAccountPATResponse,
    issueAccountPAT,
    listMyPermissions,
} from "../../lib/api";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";
import { Textarea } from "@/components/ui/textarea";

import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import StateView from "@/components/StateView";
import PermissionMatrix from "@/pages/admin/access-control/PermissionMatrix";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    onOpenChange: (o: boolean) => void;
    onIssued: (r: IssueAccountPATResponse) => void;
}

export default function IssueAccountPATDialog({ open, onOpenChange, onIssued }: Props) {
    const t = useT();
    const [name, setName] = useState("");
    const [description, setDescription] = useState("");
    // available is the caller's effective permission set, fetched on open.
    // selected is the subset they want to put on the new PAT.
    // Fetched on open. useQuery rather than a hand-rolled load: it
    // owns the in-flight/error states and dedupes if the operator
    // opens the dialog twice in a row.
    const permsQuery = useQuery({
        queryKey: ["myPermissions"],
        queryFn: listMyPermissions,
        enabled: open,
        refetchOnWindowFocus: false,
        retry: false,
    });
    const available = permsQuery.data ?? null;
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [ttlDays, setTtlDays] = useState<number>(90);

    // Each opening starts from a clean form.
    useResetOnOpen(open, () => {
        setName("");
        setDescription("");
        setTtlDays(90);
        setSelected(new Set());
    });

    // Everything is pre-selected when the permission list lands, and
    // the operator narrows from there — so this is state seeded from
    // async data, not derived from it, and has to be written once per
    // arrival rather than recomputed.
    useOnValueChange(permsQuery.data, (perms) => {
        if (perms) setSelected(new Set(perms));
    });

    async function submit() {
        onIssued(
            await issueAccountPAT({
                name: name.trim(),
                description: description.trim() || undefined,
                scopes: Array.from(selected),
                ttl_seconds: ttlDays * 24 * 60 * 60,
            }),
        );
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("account:tokens.new.title")}
            description={t("account:tokens.new.description")}
            submitLabel={t("account:tokens.issue")}
            submitDisabled={!name.trim() || selected.size === 0}
            onSubmit={submit}
        >
            <Field label={t("common:labels.name")}>
                <Input
                    placeholder={t("account:tokens.new.example")}
                    value={name}
                    maxLength={NAME_MAX}
                    onChange={(e) => setName(e.target.value)}
                    autoFocus
                />
            </Field>
            <Field label={t("common:labels.descriptionOptional")}>
                <Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
            </Field>
            {available === null ? (
                <StateView
                    state="loading"
                    what={t("account:tokens.new.permissions")}
                    error={permsQuery.error}
                    onRetry={permsQuery.refetch}
                />
            ) : available.length === 0 ? (
                <p className="text-xs text-text-muted">
                    {t("account:tokens.new.noPermissions")}
                </p>
            ) : (
                <PermissionMatrix
                    label={t("account:tokens.scopes")}
                    permissions={available.map((slug) => ({ slug, resource: nth(slug.split(":"), 0) }))}
                    selected={selected}
                    onChange={setSelected}
                />
            )}
            <Field label={t("account:tokens.new.days")}>
                <Input
                    type="number"
                    min={1}
                    max={365}
                    value={ttlDays}
                    onChange={(e) => setTtlDays(Math.max(1, Math.min(365, Number(e.target.value) || 90)))}
                />
            </Field>
        </FormDialog>
    );
}
