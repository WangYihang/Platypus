import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";

import FormDialog from "@/components/FormDialog";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { t, useT } from "@/i18n";
import { createDisplay } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import { z } from "@/lib/zod";

const schema = z.object({
    name: z.string().trim().min(1, { error: () => t("settings:displays.nameRequired") }),
    names: z.boolean(),
    addresses: z.string(),
});
type Values = z.infer<typeof schema>;

interface Props {
    projectID: string;
    onClose: () => void;
    onMade: (display: { name: string; secret: string }) => void;
}

// NewDisplayDialog makes the link of a display. Mount it to open it.
export default function NewDisplayDialog({ projectID, onClose, onMade }: Props) {
    const t = useT();
    const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { name: "", names: false, addresses: "" } });

    async function create({ name, names, addresses }: Values) {
        const from = addresses.split(/[\s,;]+/).filter(Boolean);
        const secret = await createDisplay(projectID, { name, names, ...(from.length > 0 && { addresses: from }) });
        onClose();
        onMade({ name, secret });
    }

    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title={t("settings:displays.add")}
                description={t("settings:displays.addNote")}
                submitLabel={t("settings:displays.create")}
                onSubmit={() => form.handleSubmit(create)()}
                stays
            >
                <FormRow control={form.control} name="name" label={t("settings:displays.name")} description={t("settings:displays.nameHint")}>
                    {(field) => <Input autoFocus maxLength={NAME_MAX} placeholder={t("settings:displays.nameExample")} {...field} />}
                </FormRow>
                <FormRow control={form.control} name="names" label={t("settings:displays.showNames")} description={t("settings:displays.showNamesHint")}>
                    {({ value, onChange, ...field }) => <Switch checked={value} onCheckedChange={onChange} {...field} />}
                </FormRow>
                <FormRow control={form.control} name="addresses" label={t("settings:displays.onlyFrom")} description={t("settings:displays.onlyFromHint")}>
                    {(field) => (
                        <Textarea
                            rows={2}
                            spellCheck={false}
                            className="font-mono"
                            placeholder="203.0.113.0/24" // i18n-ignore: an address
                            {...field}
                        />
                    )}
                </FormRow>
            </FormDialog>
        </Form>
    );
}
