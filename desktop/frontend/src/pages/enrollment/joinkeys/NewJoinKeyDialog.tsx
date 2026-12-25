import { useEffect } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { type Control, useForm } from "react-hook-form";

import Disclosure from "@/components/Disclosure";
import FormDialog from "@/components/FormDialog";
import NumberInput from "@/components/NumberInput";
import { Alert } from "@/components/ui/alert";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { t, useT } from "@/i18n";
import { type CreatedJoinKey, createJoinKey } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import { z } from "@/lib/zod";

import { usualEndpoint } from "../usualEndpoint";
import { tagOf, words } from "./words";

const DAY = 24 * 60 * 60;

const schema = z.object({
    description: z.string(),
    server: z.string().trim().min(1, { error: () => t("enrollment:form.required") }),
    include: z.boolean(),
    days: z.number().int().min(1).max(365).optional(),
    uses: z.number().int().min(1).max(10_000).optional(),
    hosts: z.string(),
    networks: z.string(),
    tags: z.string(),
});
type Values = z.infer<typeof schema>;

interface Props {
    projectID: string;
    /** Hosts of the project answer new ones in their network. */
    search: boolean;
    onClose: () => void;
    onMade: (key: CreatedJoinKey) => void;
}

// NewJoinKeyDialog makes a join key. Mount it to open it.
export default function NewJoinKeyDialog({ projectID, search, onClose, onMade }: Props) {
    const t = useT();
    const form = useForm<Values>({
        resolver: zodResolver(schema),
        mode: "onBlur",
        defaultValues: { description: "", server: "", include: true, hosts: "", networks: "", tags: "" },
    });
    useEffect(() => {
        void usualEndpoint().then((at) => {
            if (!form.getValues("server")) form.setValue("server", at);
        });
    }, [form]);

    async function create(v: Values) {
        const made = await createJoinKey(projectID, {
            description: v.description.trim(),
            server_endpoint: v.server,
            include_server: v.include || !search,
            ttl_seconds: v.days && v.days * DAY,
            max_uses: v.uses,
            hosts: words(v.hosts),
            networks: words(v.networks),
            tags: words(v.tags).map(tagOf),
        });
        onClose();
        onMade(made);
    }

    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title={t("enrollment:joinKey.new")}
                description={t("enrollment:joinKey.newHint")}
                submitLabel={t("enrollment:joinKey.create")}
                onSubmit={form.handleSubmit(create)}
                data-testid="new-join-key"
            >
                <FormRow control={form.control} name="description" label={t("enrollment:form.note")} description={t("enrollment:form.noteHint")}>
                    {(field) => <Input autoFocus maxLength={NAME_MAX} placeholder={t("enrollment:joinKey.noteExample")} {...field} />}
                </FormRow>
                <div className="grid gap-4 sm:grid-cols-2">
                    <FormRow control={form.control} name="uses" label={t("enrollment:joinKey.hosts")} description={t("enrollment:joinKey.hostsHint")}>
                        {(field) => <NumberInput min={1} max={10_000} placeholder="10" {...field} />}
                    </FormRow>
                    <FormRow control={form.control} name="days" label={t("enrollment:joinKey.days")} description={t("enrollment:joinKey.daysHint")}>
                        {(field) => <NumberInput min={1} max={365} placeholder="7" {...field} />}
                    </FormRow>
                </div>
                <FormRow control={form.control} name="server" label={t("enrollment:form.dial")} description={t("enrollment:joinKey.serverHint")}>
                    {(field) => <Input placeholder="platypus.example.com:443" {...field} />}
                </FormRow>
                {search ? (
                    <FormRow control={form.control} name="include" label={t("enrollment:joinKey.include")} description={t("enrollment:joinKey.includeHint")}>
                        {({ value, onChange, ...field }) => <Switch checked={value} onCheckedChange={onChange} {...field} />}
                    </FormRow>
                ) : (
                    <Alert>{t("enrollment:joinKey.noSearch")}</Alert>
                )}
                <Disclosure summary={t(search ? "enrollment:joinKey.more" : "enrollment:joinKey.limits")}>
                    <ListRow control={form.control} name="networks" example="10.0.0.0/8" />
                    <ListRow control={form.control} name="tags" example="env=prod role=web" />
                    {search && <ListRow control={form.control} name="hosts" example="10.0.0.5 10.0.0.6" />}
                </Disclosure>
            </FormDialog>
        </Form>
    );
}

function ListRow({ control, name, example }: { control: Control<Values>; name: "networks" | "tags" | "hosts"; example: string }) {
    const t = useT();
    return (
        <FormRow control={control} name={name} label={t(`enrollment:joinKey.list.${name}`)} description={t(`enrollment:joinKey.listHint.${name}`)}>
            {(field) => <Textarea rows={2} spellCheck={false} className="font-mono" placeholder={example} {...field} />}
        </FormRow>
    );
}
