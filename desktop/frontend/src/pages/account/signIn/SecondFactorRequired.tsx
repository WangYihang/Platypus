import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import Card from "@/components/Card";
import CenteredPage from "@/components/CenteredPage";
import { Button } from "@/components/ui/button";
import { getSession, logout, setMustSetUp } from "@/lib/auth";
import { usePageTitle } from "@/lib/pageTitle";
import { useT } from "@/i18n";

import RecoveryCodesDialog from "./RecoveryCodesDialog";
import SecondFactorSetup from "./SecondFactorSetup";

// SecondFactorRequired is all that a user without a second factor sees on a
// server that requires one. The page they wanted comes after it.
export default function SecondFactorRequired() {
    const t = useT();
    const heading = usePageTitle();
    const queryClient = useQueryClient();
    const [session] = useState(getSession);
    const [codes, setCodes] = useState<string[]>();

    function finish() {
        // What was refused in the meantime.
        queryClient.clear();
        if (session) setMustSetUp(session.serverId, false);
    }

    return (
        <CenteredPage wide>
            <h1 ref={heading} className="text-xl font-semibold">
                {t("account:secondFactor.required.title")}
            </h1>
            <p className="mt-2 mb-6 text-text-secondary">
                {t("account:secondFactor.required.why", { user: session?.user.username ?? "" })}
            </p>
            <Card>
                {codes ? (
                    <RecoveryCodesDialog codes={codes} onSaved={finish} />
                ) : (
                    <SecondFactorSetup
                        typedPassword={session?.typedPassword}
                        onDone={setCodes}
                        otherAction={
                            <Button type="button" variant="outline" onClick={() => void logout()}>
                                {t("layout:user.logOut")}
                            </Button>
                        }
                    />
                )}
            </Card>
        </CenteredPage>
    );
}
