import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { parseTarget } from "@/tunnels/command";

/** What a connection check is asked for, as typed. */
export interface ConnectionInput {
    target: string;
    /** null until somebody ticks or unticks it: then the port decides. */
    tls: boolean | null;
}

export const NO_CONNECTION: ConnectionInput = { target: "", tls: null };

// Ports of services that start with TLS at once.
const TLS_PORTS = [443, 465, 636, 853, 993, 995, 6443, 8443];

/** The body of the request, or null while it is not one address and port. */
export function connectionOf({ target, tls }: ConnectionInput) {
    const parsed = parseTarget(target);
    return parsed && { address: parsed.host.replace(/^\[|\]$/g, ""), port: parsed.port, tls: tls ?? TLS_PORTS.includes(parsed.port) };
}

// ConnectionFields asks for one address and port, for one host or many (#606).
export default function ConnectionFields({ value, onChange }: { value: ConnectionInput; onChange: (next: ConnectionInput) => void }) {
    const t = useT();
    const parsed = connectionOf(value);
    return (
        <div className="grid gap-2">
            <Field
                label={t("hosts:bulk.connect.target")}
                hint={t("hosts:bulk.connect.targetHint")}
                error={/:\S/.test(value.target) && !parsed && t("hosts:bulk.connect.targetError")}
            >
                <Input
                    className="font-mono text-xs"
                    value={value.target}
                    placeholder="db.internal:5432"
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) => onChange({ ...value, target: e.target.value })}
                />
            </Field>
            <CheckboxLabel checked={parsed?.tls ?? !!value.tls} onChange={(tls) => onChange({ ...value, tls })}>
                {t("hosts:bulk.connect.tls")}
            </CheckboxLabel>
        </div>
    );
}
