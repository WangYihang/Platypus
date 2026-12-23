import { Download } from "lucide-react";

import { Button } from "@/components/ui/button";
import { CA_FILE } from "@/lib/clientSetup";

// CertificateDownload saves the CA that a program on the user's machine has
// to trust.
export default function CertificateDownload({ pem }: { pem: string }) {
    return (
        <Button asChild size="sm" variant="outline" className="w-fit">
            <a href={`data:application/x-pem-file,${encodeURIComponent(pem)}`} download={CA_FILE}>
                <Download />
                {CA_FILE}
            </a>
        </Button>
    );
}
