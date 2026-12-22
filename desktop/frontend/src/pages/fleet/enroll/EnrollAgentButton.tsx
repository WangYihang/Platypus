import { CloudDownload } from "lucide-react";
import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";

// EnrollAgentButton opens the enroll wizard: in the page's heading, or in
// the middle of the page while there is no host.
export default function EnrollAgentButton() {
    return (
        <Button asChild size="sm">
            <Link to="?enroll=1" data-testid="hosts-enroll-trigger">
                <CloudDownload />
                Enroll agent
            </Link>
        </Button>
    );
}
