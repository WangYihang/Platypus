import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, RenderOptions, RenderResult } from "@testing-library/react";
import { ReactElement, ReactNode } from "react";

// Renders a component with a QueryClient of its own, so that tests share no cache.

export function renderWithQueryClient(
    ui: ReactElement,
    options?: RenderOptions,
): RenderResult {
    const client = new QueryClient({
        defaultOptions: {
            queries: {
                retry: false,
                // Disable refetch-on-mount churn in tests so a single
                // assertion sequence doesn't have to race a refetch.
                refetchOnMount: false,
                refetchOnWindowFocus: false,
            },
        },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return (
            <QueryClientProvider client={client}>{children}</QueryClientProvider>
        );
    }
    return render(ui, { wrapper: Wrapper, ...options });
}
