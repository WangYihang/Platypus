import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";
import StateView from "@/components/StateView";
import { useLanguage } from "@/i18n";

import { texts } from "../texts";
import { HOME } from "./addresses";

/** In place of a page whose data the demo does not have. */
export default function NotInDemo() {
    const text = texts(useLanguage());
    return (
        <StateView
            state="empty"
            title={text.notInDemo}
            description={text.notInDemoMore}
            action={
                <Button asChild variant="outline" size="sm">
                    <Link to={HOME}>{text.toOverview}</Link>
                </Button>
            }
        />
    );
}
