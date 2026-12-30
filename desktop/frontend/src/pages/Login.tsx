import { useState } from "react";
import { ArrowLeft } from "lucide-react";
import { usePageTitle } from "@/lib/pageTitle";
import { t, useT } from "@/i18n";
import { NAME_MAX } from "@/lib/names";
import { toast } from "sonner";
import { humanizeError } from "../lib/humanizeError";
import { type Control, type Path, useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";
import { useLocation, useNavigate } from "react-router-dom";

import Card from "../components/Card";
import Mono from "../components/Mono";
import Trans from "@/i18n/Trans";
import CenteredPage from "../components/CenteredPage";
import { SignInCodeField, useSignInCode } from "../components/CodeField";
import { ApiError } from "../lib/apiError";
import { bootstrap, InvalidCredentialsError, login } from "../lib/auth";
import { initialBootstrapSecret } from "../lib/bootstrapLink";
import { showAdminCreatedToast } from "../lib/bootstrapToast";
import { defaultServerURL, getServer, listServers } from "../lib/servers";
import { returnTo } from "../layout/Redirect";
import { longEnough, passwordRefused, tooShort, useShortestPassword } from "../lib/newPassword";
import { font, palette, space } from "../layout/theme";
import { edition } from "@edition/index";

import PasskeySignIn from "./login/PasskeySignIn";
import { PROTECT, protectState } from "./onboarding/protect";
import RestoreBackup from "./restore/RestoreBackupPart";
import { Button } from "@/components/ui/button";
import {
    Form,
    FormControl,
    FormDescription,
    FormField,
    FormItem,
    FormLabel,
    FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

const loginSchema = z.object({
    url: z.string().url({ error: () => t("login:url") }),
    username: z.string().min(1, { error: () => t("login:required") }),
    password: z.string().min(1, { error: () => t("login:required") }),
});
type LoginFormValues = z.infer<typeof loginSchema>;

const bootstrapSchema = (shortest: number) => z.object({
    url: z.string().url({ error: () => t("login:url") }),
    secret: z.string().min(1, { error: () => t("login:required") }),
    username: z.string().min(1, { error: () => t("login:required") }),
    password: z.string().refine((v) => longEnough(v, shortest), { error: () => tooShort(shortest) }),
});
type BootstrapFormValues = z.infer<ReturnType<typeof bootstrapSchema>>;

/** The form of the setup, with the shortest password of its server, which is asked once the form is open. */
function useBootstrapForm(open: boolean, url: string, secret: string) {
    // The address in the form, once somebody has left its field.
    const [server, setServer] = useState(url);
    const shortest = useShortestPassword(open ? server : "");
    const form = useForm<BootstrapFormValues>({
        resolver: zodResolver(bootstrapSchema(shortest)),
        defaultValues: { url, secret, username: "admin", password: "" },
    });
    return { form, shortest, setServer };
}

interface Props {
    onLoggedIn: () => void;
    initialURL?: string;
    // Pinned to a specific saved ServerProfile when the rail sent
    // the user here to re-auth (e.g. clicking a signed-out tile).
    // Hides the URL field, the First-time setup tab, and the
    // bootstrap flow.
    pinnedServerId?: string;
}

// Login is the auth gate for both web and desktop modes. Two flows in
// one card via a tab control: standard username+password login, and
// the one-shot bootstrap flow that creates the first admin from the
// API secret printed on server startup.
export default function Login({ onLoggedIn, initialURL, pinnedServerId }: Props) {
    const [busy, setBusy] = useState(false);
    const navigate = useNavigate();
    const { state } = useLocation();
    const t = useT();
    const heading = usePageTitle();
    const code = useSignInCode();
    const [passkeyWanted, setPasskeyWanted] = useState<string>();

    const pinnedProfile = pinnedServerId ? getServer(pinnedServerId) : null;
    // Default to the page's own origin so the embedded server bundle
    // (platypus-server serves the UI at /) just works on first visit.
    // Standalone-preview flows (`task web-ui:serve` on :7777 talking to a
    // server on :9443) need the user to overwrite this once; the value
    // persists in the saved server profile after that.
    const defaultURL = pinnedProfile?.url || initialURL || defaultServerURL();
    const hasSavedServers = listServers().length > 0;
    // A first-admin link (#bootstrap=<secret>) opens the setup tab
    // pre-filled. Read once: the fragment is stripped on read.
    const [linkSecret] = useState(() => initialBootstrapSecret(Boolean(pinnedProfile)));

    const [tab, setTab] = useState(linkSecret ? "bootstrap" : "login");
    const [restoring, setRestoring] = useState(false);

    const loginForm = useForm<LoginFormValues>({
        resolver: zodResolver(loginSchema),
        defaultValues: { url: defaultURL, username: "", password: "" },
    });
    const server = useWatch({ control: loginForm.control, name: "url" });
    const { form: bootstrapForm, shortest, setServer: setSetupServer } = useBootstrapForm(tab === "bootstrap", defaultURL, linkSecret);

    async function doLogin(v: LoginFormValues) {
        setBusy(true);
        try {
            await login(pinnedProfile ?? v.url, v.username, v.password, code.given);
            onLoggedIn();
        } catch (err) {
            if (code.refused(err)) return;
            if (err instanceof ApiError && err.body.passkey_hosts) {
                setPasskeyWanted(humanizeError(err));
                return;
            }
            if (err instanceof InvalidCredentialsError) {
                code.reset();
                loginForm.setError("password", { message: t("common:errors.wrongCredentials") });
                return;
            }
            toast.error(t("onboarding:login.failed", { error: humanizeError(err) }));
        } finally {
            setBusy(false);
        }
    }

    async function doBootstrap(v: BootstrapFormValues) {
        setBusy(true);
        try {
            await bootstrap(pinnedProfile ?? v.url, v.secret, v.username, v.password);
            showAdminCreatedToast();
            void navigate(PROTECT, { replace: true, state: protectState(state) });
        } catch (err) {
            if (err instanceof InvalidCredentialsError) {
                bootstrapForm.setError("secret", { message: t("common:errors.wrongBootstrapSecret") });
                return;
            }
            const refused = passwordRefused(err);
            if (refused) {
                bootstrapForm.setError("password", { message: refused });
                return;
            }
            toast.error(t("onboarding:bootstrap.failed", { error: humanizeError(err) }));
        } finally {
            setBusy(false);
        }
    }

    if (restoring) {
        const url = bootstrapForm.getValues("url"); // the pinned one, if there is one
        const leaveTo = (to: "login" | "bootstrap") => () => {
            loginForm.setValue("url", url);
            setTab(to);
            setRestoring(false);
        };
        return (
            <CenteredPage>
                <Card>
                    <RestoreBackup url={url} secret={bootstrapForm.getValues("secret")} onBack={leaveTo("bootstrap")} onSignIn={leaveTo("login")} />
                </Card>
            </CenteredPage>
        );
    }
    return (
        <CenteredPage>
            <div style={{ marginBottom: space[6], textAlign: "left" }}>
                {hasSavedServers && (
                    <Button
                        type="button"
                        variant="ghost"
                        size="xs"
                        className="mb-2 -ml-1.5 text-text-muted"
                        onClick={() =>
                            // /projects is gated by RequireAuth, so without a
                            // session it just bounces back here pinned to the
                            // active server. Route through /onboarding instead
                            // — that page is unauthenticated and lets the user
                            // probe a different URL or finish first-time setup.
                            navigate(pinnedProfile ? "/onboarding" : "/projects", { state })
                        }
                    >
                        <ArrowLeft />
                        {t("login:backToServers")}
                    </Button>
                )}
                <h1
                    ref={heading}
                    style={{
                        margin: 0,
                        color: palette.textPrimary,
                        fontWeight: 600,
                        fontSize: font.size.xl,
                        lineHeight: 1.2,
                        letterSpacing: -0.2,
                    }}
                >
                    {code.needed ? t("common:secondFactor.enter") : pinnedProfile ? pinnedProfile.name : t("login:title")}
                </h1>
                <p
                    hidden={code.needed}
                    style={{
                        margin: `${space[2]} 0 0`,
                        color: palette.textSecondary,
                        fontSize: font.size.base,
                        lineHeight: 1.5,
                    }}
                >
                    {pinnedProfile
                        ? t("login:subtitlePinned", { url: pinnedProfile.url })
                        : t("login:subtitleDefault")}
                </p>
            </div>

            {code.needed ? (
                <Card>
                    <form onSubmit={loginForm.handleSubmit(doLogin)} className="space-y-4">
                        <SignInCodeField step={code} />
                        <Button type="submit" className="w-full" loading={busy} disabled={!code.ready}>
                            {t("common:actions.logIn")}
                        </Button>
                        <Button type="button" variant="ghost" className="w-full" onClick={code.reset}>
                            {t("common:actions.back")}
                        </Button>
                    </form>
                </Card>
            ) : (
                <Card>
                    <Tabs value={tab} onValueChange={setTab} className="w-full">
                        <TabsList className="mb-4 grid w-full grid-cols-2">
                            <TabsTrigger value="login">{t("login:tabs.login")}</TabsTrigger>
                            <TabsTrigger value="bootstrap">{t("login:tabs.bootstrap")}</TabsTrigger>
                        </TabsList>

                        <TabsContent value="login">
                            <Form {...loginForm}>
                                <form
                                    onSubmit={loginForm.handleSubmit(doLogin)}
                                    className="space-y-4"
                                >
                                    <ServerField control={loginForm.control} pinned={pinnedProfile?.url} placeholder="http://127.0.0.1:7331" />
                                    <FormField
                                        control={loginForm.control}
                                        name="username"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>{t("common:labels.username")}</FormLabel>
                                                <FormControl>
                                                    <Input autoFocus placeholder="admin" {...field} />
                                                </FormControl>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <FormField
                                        control={loginForm.control}
                                        name="password"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>{t("common:labels.password")}</FormLabel>
                                                <FormControl>
                                                    <Input type="password" {...field} />
                                                </FormControl>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <Button type="submit" className="w-full" loading={busy}>
                                        {t("common:actions.logIn")}
                                    </Button>
                                </form>
                            </Form>
                            <PasskeySignIn server={server} wanted={passkeyWanted} onSignedIn={onLoggedIn} />
                            {edition.SignIn && <edition.SignIn server={server} from={returnTo(state)} />}
                        </TabsContent>

                        <TabsContent value="bootstrap">
                            <p
                                style={{
                                    margin: `0 0 ${space[4]}`,
                                    color: palette.textSecondary,
                                    fontSize: font.size.sm,
                                    lineHeight: 1.5,
                                }}
                            >
                                <Trans
                                    k="login:bootstrap.intro"
                                    parts={{ mono: <Mono /> }}
                                />
                            </p>
                            <Form {...bootstrapForm}>
                                <form
                                    onSubmit={bootstrapForm.handleSubmit(doBootstrap)}
                                    className="space-y-4"
                                >
                                    <ServerField control={bootstrapForm.control} pinned={pinnedProfile?.url} onLeave={setSetupServer} />
                                    <FormField
                                        control={bootstrapForm.control}
                                        name="secret"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>{t("login:bootstrap.secretLabel")}</FormLabel>
                                                <FormControl>
                                                    <Input type="password" {...field} />
                                                </FormControl>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <FormField
                                        control={bootstrapForm.control}
                                        name="username"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>{t("login:bootstrap.adminUsername")}</FormLabel>
                                                <FormControl>
                                                    <Input maxLength={NAME_MAX} {...field} />
                                                </FormControl>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <FormField
                                        control={bootstrapForm.control}
                                        name="password"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>{t("login:bootstrap.adminPassword")}</FormLabel>
                                                <FormControl>
                                                    <Input type="password" {...field} />
                                                </FormControl>
                                                <FormDescription>{t("common:password.hint", { count: shortest })}</FormDescription>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <Button type="submit" className="w-full" loading={busy}>
                                        {t("login:bootstrap.submit")}
                                    </Button>
                                    <Button type="button" variant="link" size="sm" className="w-full" onClick={() => setRestoring(true)}>
                                        {t("onboarding:restore.link")}
                                    </Button>
                                </form>
                            </Form>
                        </TabsContent>
                    </Tabs>
                </Card>
            )}
        </CenteredPage>
    );
}

// ServerField asks for the address of the server, or shows the pinned one.
function ServerField<V extends { url: string }>({ control, pinned, placeholder, onLeave }: { control: Control<V>; pinned?: string; placeholder?: string; onLeave?: (url: string) => void }) {
    const t = useT();
    if (pinned) {
        return <div style={{ fontFamily: font.mono, fontSize: font.size.xs, color: palette.textMuted, marginBottom: space[2] }}>{pinned}</div>;
    }
    return (
        <FormField
            control={control}
            name={"url" as Path<V>}
            render={({ field }) => (
                <FormItem>
                    <FormLabel>{t("common:labels.serverUrl")}</FormLabel>
                    <FormControl>
                        <Input
                            placeholder={placeholder}
                            {...field}
                            onBlur={(e) => {
                                field.onBlur();
                                onLeave?.(e.target.value);
                            }}
                        />
                    </FormControl>
                    <FormMessage />
                </FormItem>
            )}
        />
    );
}
