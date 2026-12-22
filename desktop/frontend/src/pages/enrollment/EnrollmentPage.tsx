import { PageBody } from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import SubNav from "@/layout/SubNav";

// EnrollmentPage is how agents get into the project: the ones waiting for
// approval, install commands, and enrollment tokens for scripts. Adding a
// host now is the wizard's job (?enroll=1); this manages what was issued.
//
// They are "enrollment tokens" here, though the code still says PAT: they
// are not account API tokens and are used up by enrolling.
export default function EnrollmentPage() {
    return (
        <PageBody>
            <SubNav of="hosts/enrollment" />
            <GatedOutlet />
        </PageBody>
    );
}
