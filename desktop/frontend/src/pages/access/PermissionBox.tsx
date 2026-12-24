import CheckboxLabel from "@/components/CheckboxLabel";
import { useT } from "@/i18n";

interface Props {
    permission: string;
    /** What it allows, in words. */
    what: string;
    checked: boolean;
    /** Whether the caller has it: nobody gives more than they hold. */
    held: boolean;
    onChange: (on: boolean) => void;
}

// PermissionBox is one permission to tick. One that the caller does not
// have can still be taken away.
export default function PermissionBox({ permission, what, checked, held, onChange }: Props) {
    const t = useT();
    return (
        <div className="py-1.5">
            <CheckboxLabel checked={checked} disabled={!held && !checked} onChange={onChange}>
                <span>
                    <span className={held || checked ? "text-text-primary" : undefined}>{what}</span>{" "}
                    <span className="font-mono text-xs break-all text-text-muted">{permission}</span>
                    {!held && <span className="block text-xs">{t("access:notYours")}</span>}
                </span>
            </CheckboxLabel>
        </div>
    );
}
