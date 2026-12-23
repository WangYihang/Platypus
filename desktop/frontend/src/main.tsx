import React from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ReactQueryDevtools } from "@tanstack/react-query-devtools";

import "./style.css";
import { startLanguage } from "./i18n";
import { pageCode, router } from "./routes";
import UploadQuestions from "@/components/UploadQuestions";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { isForbidden } from "./lib/apiError";
import { loadFonts } from "./lib/fonts";
import { sayReloaded } from "./lib/staleCode";
import { openLinksInBrowser } from "./platform/desktop";

openLinksInBrowser();

// One QueryClient for all pages. Data is fresh for 30 s and read again on focus; one retry
// bridges a short failure without hiding a real one.
const queryClient = new QueryClient({
    defaultOptions: {
        queries: {
            staleTime: 30_000,
            refetchOnWindowFocus: true,
            // A role that may not does not on the second try either.
            retry: (failures, error) => failures < 1 && !isForbidden(error),
        },
    },
});

void loadFonts(queryClient, pageCode);

const container = document.getElementById("root");
const root = createRoot(container!);

const App = () => (
    <React.StrictMode>
        <QueryClientProvider client={queryClient}>
            {/* TooltipProvider is a no-cost wrapper that lets any shadcn
                Tooltip below render without needing a local provider.
                Toaster renders the sonner portal for toast.* calls. */}
            <TooltipProvider delayDuration={200}>
                <RouterProvider router={router} />
                <UploadQuestions />
                {/* 88 keeps the toast clear of the status bar (32 px): sonner's own padding
                    takes about as much again. A test in e2e measures the gap. */}
                <Toaster position="bottom-right" offset={88} richColors closeButton />
            </TooltipProvider>
            {import.meta.env.DEV && <ReactQueryDevtools buttonPosition="bottom-left" initialIsOpen={false} />}
        </QueryClientProvider>
    </React.StrictMode>
);

// The code of the page is on its way already: routes.tsx asked for it. No
// top-level await here, which would cut the first load into many files.
void startLanguage().then(() => {
    root.render(<App />);
    sayReloaded();
});
