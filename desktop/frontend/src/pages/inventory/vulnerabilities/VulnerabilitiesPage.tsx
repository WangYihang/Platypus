import { PageBody } from "@/components/PageShell";
import { useCurrentProject } from "@/layout/ProjectShell";

import VulnerabilityList from "./VulnerabilityList";

// VulnerabilitiesPage is what the packages of all hosts of the project have,
// one row for each vulnerability in a package (#603).
export default function VulnerabilitiesPage() {
    const { id, slug } = useCurrentProject();
    return (
        <PageBody>
            <VulnerabilityList projectID={id} slug={slug} />
        </PageBody>
    );
}
