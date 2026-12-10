// Entry point: one QueryClient, the router, and the global 401 handler that sends the user to
// the login page when a session ends mid-use.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ToastProvider } from "./components/ui/Toast";
import "./index.css";
import { onUnauthorized, retryable } from "./lib/api";
import { captureSetupToken } from "./lib/setupToken";
import { applyStartupTheme } from "./lib/theme";
import { makeRouter } from "./router";

// Take a setup token out of the address bar before anything renders (lib/setupToken.ts).
captureSetupToken();

// public/theme-init.js already applied the theme; this catches a saved one that no longer exists.
applyStartupTheme();

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // A 401, 403 or 404 will not fix itself by retrying (R11 Opus N-B5: a missing job was a
      // skeleton for 5 to 10 s, three 404s, before "There is no job"); everything else gets two more
      // tries.
      retry: retryable,
      refetchOnWindowFocus: true,
    },
  },
});
const router = makeRouter(queryClient);

onUnauthorized(() => {
  if (router.state.location.pathname === "/login") return;
  queryClient.clear();
  void router.navigate({ to: "/login", search: { redirect: router.state.location.href } });
});

const root = document.getElementById("root");
if (!root) throw new Error("index.html is missing #root");
// iOS Safari ignores user-scalable=no for pinch; its gesture events can be cancelled. Only fires on touch devices.
for (const name of ["gesturestart", "gesturechange", "gestureend"]) {
  document.addEventListener(name, (event) => event.preventDefault());
}

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ToastProvider>
        <RouterProvider router={router} />
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
);
