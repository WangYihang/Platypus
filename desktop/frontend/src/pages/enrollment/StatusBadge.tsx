import { EnrollmentStatus, STATUS_LABEL, STATUS_TONE } from "./status";
import { Badge } from "@/components/ui/badge";

// StatusBadge maps the four-state EnrollmentStatus enum onto a coloured
// Badge. The label / tone tables live in ./status so they can be
// unit-tested independently of any rendering surface.
export default function StatusBadge({ status }: { status: EnrollmentStatus }) {
    return <Badge tone={STATUS_TONE[status]}>{STATUS_LABEL[status]}</Badge>;
}
