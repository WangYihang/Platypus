import Field from "@/components/Field";
import NumberInput from "@/components/NumberInput";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import type { AccessSeen } from "@/lib/api";
import { NAME_MAX } from "@/lib/names";
import type { Change } from "@/pages/access/AccessEditor";
import type { AccessDocument } from "@/pages/access/document";
import { dayIn } from "@/pages/access/Summary";
import type { AccessData } from "@/pages/access/useAccessData";

import AddressesField from "./AddressesField";
import ProjectsField from "./ProjectsField";

interface Props {
    doc: AccessDocument;
    change: Change;
    data: AccessData;
    /** The user's own address, as the server sees it. */
    seen: AccessSeen | undefined;
}

// TokenFields are what only a token has, and its name.
export default function TokenFields({ doc, change, data, seen }: Props) {
    const t = useT();
    const days = doc.expires_in_days;
    return (
        <>
            <div className="grid items-start gap-4 sm:grid-cols-2">
                <Field label={t("common:labels.name")}>
                    <Input
                        placeholder={t("account:tokens.new.example")}
                        value={doc.name}
                        maxLength={NAME_MAX}
                        onChange={(e) => change({ name: e.target.value })}
                    />
                </Field>
                {/* Only a new token has it. */}
                {days !== undefined && (
                    <Field label={t("account:tokens.new.days")} hint={days > 0 && t("access:summary.ends", { date: dayIn(days) })}>
                        <NumberInput
                            min={1}
                            max={365}
                            value={days || undefined}
                            onChange={(n) => change({ expires_in_days: Math.min(365, Math.max(0, Math.trunc(n ?? 0))) })}
                        />
                    </Field>
                )}
            </div>
            <Field label={t("common:labels.descriptionOptional")}>
                <Input
                    value={doc.description ?? ""}
                    onChange={(e) => change({ description: e.target.value || undefined })}
                />
            </Field>
            <ProjectsField projects={data.projects} value={doc.projects} onChange={(projects) => change({ projects })} />
            <AddressesField value={doc.addresses} onChange={(addresses) => change({ addresses })} seen={seen} />
        </>
    );
}
