import CenteredPage from "@/components/CenteredPage";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useLanguage } from "@/i18n";

import { texts } from "../texts";

/** In place of the login: a reload signs in again. */
export default function SignedOut() {
    const text = texts(useLanguage());
    return (
        <CenteredPage>
            <StateView state="empty" title={text.signedOut} action={<Button onClick={() => location.reload()}>{text.again}</Button>} />
        </CenteredPage>
    );
}
