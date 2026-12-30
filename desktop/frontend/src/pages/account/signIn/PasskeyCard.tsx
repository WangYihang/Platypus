import { type ReactNode, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import GuideLink from "@/components/GuideLink";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { getSecondFactor } from "@/lib/api";
import { type OwnPasskeys, type Passkey, addPasskey, listPasskeys, newPasskey, removePasskey, renamePasskey } from "@/lib/api/passkeys";
import { getSession } from "@/lib/auth";
import { ceremony } from "@/lib/ceremony";
import { NAME_MAX } from "@/lib/names";
import { noPasskeysHere } from "@/lib/passkeysHere";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
import { useT } from "@/i18n";

const MAX = 20;

type Doing = { what: "add" } | { what: "rename"; passkey: Passkey } | { what: "remove"; passkey: Passkey };

// PasskeyCard lists the passkeys of the user, for each address of the server.
export default function PasskeyCard() {
    const t = useT();
    const queryClient = useQueryClient();
    const own = useQuery({ queryKey: qk.passkeys(), queryFn: listPasskeys });
    const [doing, setDoing] = useState<Doing>();
    const list = own.data?.passkeys ?? [];
    const cannot = own.data && (own.data.unavailable || noPasskeysHere(getSession()?.serverURL));
    const close = () => setDoing(undefined);

    async function done(message?: string) {
        if (message) toast.success(message);
        close();
        await queryClient.invalidateQueries({ queryKey: qk.passkeys() });
    }

    return (
        <Card
            header={t("account:passkeys.title")}
            actions={
                own.data && !cannot && (
                    <Button size="sm" disabled={list.length >= MAX} onClick={() => setDoing({ what: "add" })}>
                        <Plus />
                        {t("account:passkeys.add")}
                    </Button>
                )
            }
        >
            {!own.data ? (
                <StateView state="loading" error={own.error} onRetry={() => own.refetch()} />
            ) : cannot ? (
                <Cannot why={cannot} />
            ) : (
                <p className="text-sm text-text-secondary">
                    {list.length >= MAX ? t("account:passkeys.full", { count: MAX }) : t("account:passkeys.what")}
                </p>
            )}
            {list.length > 0 && (
                <ul className="mt-1">
                    {list.map((p) => (
                        <Row key={p.id} passkey={p} onDo={(what) => setDoing({ what, passkey: p })} />
                    ))}
                </ul>
            )}
            {doing && <Dialog doing={doing} list={list} onDone={done} onClose={close} />}
        </Card>
    );
}

/** Why none can be added here, and what to do. */
function Cannot({ why }: { why: Exclude<OwnPasskeys["unavailable"], ""> | NonNullable<ReturnType<typeof noPasskeysHere>> }) {
    const t = useT();
    return (
        <div className="grid justify-items-start gap-1 text-sm text-text-secondary">
            <p className="font-medium text-text-primary">{t(`account:passkeys.cannot.${why}`)}</p>
            <p>{t(`account:passkeys.cannot.${why}_todo`)}</p>
            {why !== "app" && why !== "browser" && (
                <GuideLink guide="passkeys" className="mt-3">
                    {t("account:passkeys.guide")}
                </GuideLink>
            )}
        </div>
    );
}

function Dialog({ doing, list, ...rest }: DialogProps & { doing: Doing; list: Passkey[] }) {
    switch (doing.what) {
        case "add":
            return <AddDialog {...rest} />;
        case "rename":
            return <RenameDialog passkey={doing.passkey} {...rest} />;
        case "remove":
            return <RemoveDialog passkey={doing.passkey} last={doing.passkey.usable && list.filter((p) => p.usable).length === 1} {...rest} />;
    }
}

function Row({ passkey: p, onDo }: { passkey: Passkey; onDo: (what: "rename" | "remove") => void }) {
    const t = useT();
    return (
        <li className="flex items-center justify-between gap-4 border-b border-border py-3 last:border-b-0 last:pb-0">
            <div className="min-w-0">
                <div className="truncate text-sm font-medium">{p.name}</div>
                <div className="mt-1 flex flex-wrap gap-x-4 text-xs text-text-muted">
                    <span>{t("account:passkeys.added", { time: clockTime(p.created_at) ?? "" })}</span>
                    <span>
                        {t("account:passkeys.used")}
                        {p.last_used_at ? <RelativeTime value={p.last_used_at} /> : t("account:passkeys.never")}
                    </span>
                    {(!p.usable || p.host !== location.hostname) && (
                        <span className="wrap-anywhere">{t(p.usable ? "account:passkeys.only" : "account:passkeys.gone", { host: p.host })}</span>
                    )}
                </div>
            </div>
            <div className="flex shrink-0 gap-1">
                <Button variant="ghost" size="icon-sm" aria-label={t("account:passkeys.rename", { name: p.name })} onClick={() => onDo("rename")}>
                    <Pencil />
                </Button>
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    aria-label={t("account:passkeys.remove.button", { name: p.name })}
                    onClick={() => onDo("remove")}
                >
                    <Trash2 />
                </Button>
            </div>
        </li>
    );
}

interface DialogProps {
    onDone: (message?: string) => Promise<void>;
    onClose: () => void;
}

/** What the user is likely to call this device. */
function thisDevice(): string {
    const agent = navigator.userAgent;
    // i18n-ignore: names of products
    return ["iPhone", "iPad", "Android", "Windows", "Mac", "CrOS", "Linux"].find((name) => agent.includes(name))?.replace("CrOS", "Chromebook") ?? "";
}

/** Makes a passkey for this address. onDone gets what to say about it. */
export function AddDialog({ typedPassword, onDone, onClose }: DialogProps & { typedPassword?: string }) {
    const t = useT();
    const [name, setName] = useState(thisDevice);
    // Kept when the browser's dialog was canceled, so that the password is not
    // asked for again. The server takes them for 5 minutes.
    const [asked, setAsked] = useState<{ options: PublicKeyCredentialCreationOptionsJSON; until: number }>();

    async function add() {
        let current = asked && asked.until > Date.now() ? asked : undefined;
        const code = ceremony();
        if (!current) {
            current = { options: await newPasskey(typedPassword), until: Date.now() + 4 * 60_000 };
            setAsked(current);
        }
        const credential = await (await code).createPasskey(current.options);
        setAsked(undefined);
        const made = await addPasskey(name.trim(), credential);
        await onDone(t("account:passkeys.done", { name: made.name }));
    }

    return (
        <NameDialog
            title={t("account:passkeys.add")}
            description={t("account:passkeys.addNote")}
            submitLabel={t("account:passkeys.continue")}
            name={name}
            onName={setName}
            onSubmit={add}
            onClose={onClose}
        />
    );
}

function RenameDialog({ passkey, onDone, onClose }: DialogProps & { passkey: Passkey }) {
    const t = useT();
    const [name, setName] = useState(passkey.name);
    return (
        <NameDialog
            title={t("account:passkeys.rename", { name: passkey.name })}
            name={name}
            onName={setName}
            onSubmit={async () => {
                await renamePasskey(passkey.id, name.trim());
                await onDone();
            }}
            onClose={onClose}
        />
    );
}

interface NameDialogProps {
    title: ReactNode;
    description?: string;
    submitLabel?: string;
    name: string;
    onName: (name: string) => void;
    onSubmit: () => Promise<void>;
    onClose: () => void;
}

function NameDialog({ title, description, submitLabel, name, onName, onSubmit, onClose }: NameDialogProps) {
    const t = useT();
    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={title}
            description={description}
            submitLabel={submitLabel}
            submitDisabled={!name.trim()}
            onSubmit={onSubmit}
            stays
        >
            <Field label={t("account:passkeys.name")}>
                <Input autoFocus maxLength={NAME_MAX} value={name} onChange={(e) => onName(e.target.value)} />
            </Field>
        </FormDialog>
    );
}

function RemoveDialog({ passkey: { id, name }, last, onDone, onClose }: DialogProps & { passkey: Passkey; last: boolean }) {
    const t = useT();
    const factor = useQuery({ queryKey: qk.secondFactor(), queryFn: getSecondFactor });
    const mustSetUp = last && factor.data?.required && !factor.data.enabled;
    return (
        <ConfirmDialog
            open
            onOpenChange={onClose}
            title={t("account:passkeys.remove.title", { name })}
            description={t("account:passkeys.remove.description")}
            confirmLabel={t("common:actions.remove")}
            destructive
            onConfirm={async () => {
                await removePasskey(id);
                await onDone(t("account:passkeys.remove.done", { name }));
            }}
            stays
        >
            {mustSetUp && <Alert tone="warning">{t("account:passkeys.remove.last")}</Alert>}
        </ConfirmDialog>
    );
}
