import Mono from "../../../../components/Mono";
import CheckboxLabel from "@/components/CheckboxLabel";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

interface Props {
    autoApprove: boolean;
    onChange: (v: boolean) => void;
}

export default function AutoApproveStep({ autoApprove, onChange }: Props) {
    const t = useT();
    return (
        <div data-testid="enroll-wizard-auto-approve" className="rounded-lg border border-border p-3">
            <CheckboxLabel checked={autoApprove} onChange={onChange}>
                <span>
                    <span className="block font-medium text-text-primary">{t("enrollment:form.skipApproval")}</span>
                    <Trans k="enrollment:form.skipApprovalShort" parts={{ code: <Mono /> }} />
                </span>
            </CheckboxLabel>
        </div>
    );
}
