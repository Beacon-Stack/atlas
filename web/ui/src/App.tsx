import { BrowserRouter, Routes, Route } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Toaster } from "sonner";
import "./index.css";

import { ConfirmProvider } from "@beacon-shared/ConfirmDialog";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import Shell from "@/layouts/Shell";
import ComingSoonPage from "@/pages/ComingSoonPage";
import LibrariesPage from "@/pages/libraries/LibrariesPage";
import LoginPage from "@/pages/login/LoginPage";
import SecurityPage from "@/pages/settings/security/SecurityPage";
import SystemPage from "@/pages/settings/system/SystemPage";
import LogsPage from "@/pages/settings/system/Logs";

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } },
});

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ConfirmProvider>
        <BrowserRouter>
          <ErrorBoundary>
            <Routes>
              <Route path="login" element={<LoginPage />} />
              <Route element={<Shell />}>
                <Route index element={<LibrariesPage />} />
                <Route
                  path="browse"
                  element={
                    <ComingSoonPage
                      title="Browse"
                      description="Every file in your libraries."
                      detail="This page will list every file with its video, audio and subtitle details, with filters and saved views."
                    />
                  }
                />
                <Route
                  path="duplicates"
                  element={
                    <ComingSoonPage
                      title="Duplicates"
                      description="Files you have more than once."
                      detail="This page will group copies of the same title, identical files and re-packaged copies of the same video, and show how much space each group could free."
                    />
                  }
                />
                <Route
                  path="findings"
                  element={
                    <ComingSoonPage
                      title="Findings"
                      description="Things in the library that need a look."
                      detail="This page will list untracked files, broken or incomplete files, leftovers and files missing a language you want."
                    />
                  }
                />
                <Route
                  path="reports"
                  element={
                    <ComingSoonPage
                      title="Reports"
                      description="Where the space goes."
                      detail="This page will chart disk use by library, resolution, codec and audio format."
                    />
                  }
                />
                <Route path="settings/security" element={<SecurityPage />} />
                <Route path="settings/system" element={<SystemPage />} />
                <Route path="settings/system/logs" element={<LogsPage />} />
              </Route>
            </Routes>
          </ErrorBoundary>
        </BrowserRouter>
      </ConfirmProvider>
      <Toaster
        theme="dark"
        position="bottom-right"
        expand
        toastOptions={{
          style: {
            background: "var(--color-bg-elevated)",
            border: "1px solid var(--color-border-default)",
            color: "var(--color-text-primary)",
          },
        }}
      />
    </QueryClientProvider>
  );
}
