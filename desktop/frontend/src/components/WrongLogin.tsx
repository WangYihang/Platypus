import { useTranslation } from "react-i18next";

// WrongLogin is the inline message under the password field of a login
// form without its own field errors. Nothing while show is false.
export default function WrongLogin({ show }: { show: boolean }) {
    const { t } = useTranslation("common");
    if (!show) return null;
    return (
        <p role="alert" className="mt-1 text-sm text-destructive">
            {t("errors.wrongCredentials")}
        </p>
    );
}
