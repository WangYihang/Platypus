import Mono from "../../../../components/Mono";
import CheckboxLabel from "@/components/CheckboxLabel";

interface Props {
    autoApprove: boolean;
    onChange: (v: boolean) => void;
}

export default function AutoApproveStep({ autoApprove, onChange }: Props) {
    return (
        <div data-testid="enroll-wizard-auto-approve" className="rounded-lg border border-border p-3">
            <CheckboxLabel checked={autoApprove} onChange={onChange}>
                <span>
                    <span className="block font-medium text-text-primary">Skip admin approval (automation)</span>
                    When off (default), the new host lands in <Mono>pending</Mono> and an admin must
                    approve it before opening links.
                </span>
            </CheckboxLabel>
        </div>
    );
}
