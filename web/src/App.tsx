import { lazy, Suspense } from "react";
import { BrowserRouter, Route, Routes } from "react-router";
import { ConfirmHost } from "./components/Confirm";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { AppShell } from "./layouts/AppShell";
import { AuthProvider, BootScreen, OptionalAuth, RequireAuth } from "./lib/auth";
import { InstanceProvider } from "./lib/instance";
import { ThemeProvider } from "./lib/theme";
import { ToastProvider } from "./lib/toast";
import Home from "./pages/Home";
import ListPage from "./pages/ListPage";
import Login from "./pages/Login";
import NotFound from "./pages/NotFound";

const Viewer = lazy(() => import("./pages/viewer/Viewer"));
const NewArtifact = lazy(() => import("./pages/New"));
const Settings = lazy(() => import("./pages/settings/Settings"));
const Admin = lazy(() => import("./pages/admin/Admin"));
const OAuthConsent = lazy(() => import("./pages/OAuthConsent"));
const SpacePage = lazy(() => import("./pages/Space"));

export default function App() {
  return (
    <ThemeProvider>
      <InstanceProvider>
        <ToastProvider>
          <AuthProvider>
            <BrowserRouter>
              <ErrorBoundary>
                <Suspense fallback={<BootScreen />}>
                  <Routes>
                    <Route path="/login" element={<Login />} />
                    <Route path="/oauth/consent" element={<OAuthConsent />} />
                    <Route
                      path="/a/:id"
                      element={
                        <OptionalAuth>
                          <Viewer />
                        </OptionalAuth>
                      }
                    />
                    <Route
                      path="/a/:id/v/:n"
                      element={
                        <OptionalAuth>
                          <Viewer />
                        </OptionalAuth>
                      }
                    />
                    <Route
                      element={
                        <RequireAuth>
                          <AppShell />
                        </RequireAuth>
                      }
                    >
                      <Route index element={<Home />} />
                      <Route path="shared" element={<ListPage key="shared" filter="shared" />} />
                      <Route path="explore" element={<ListPage key="org" filter="org" />} />
                      <Route path="favorites" element={<ListPage key="favorites" filter="favorites" />} />
                      <Route path="templates" element={<ListPage key="templates" filter="templates" />} />
                      <Route path="trash" element={<ListPage key="trash" filter="trash" />} />
                      <Route path="tags/:tag" element={<ListPage filter="all" />} />
                      <Route path="s/:id" element={<SpacePage />} />
                      <Route path="new" element={<NewArtifact />} />
                      <Route path="settings/:tab?" element={<Settings />} />
                      <Route
                        path="admin/:tab?"
                        element={
                          <RequireAuth admin>
                            <Admin />
                          </RequireAuth>
                        }
                      />
                      <Route path="*" element={<NotFound />} />
                    </Route>
                  </Routes>
                </Suspense>
              </ErrorBoundary>
            </BrowserRouter>
            <ConfirmHost />
          </AuthProvider>
        </ToastProvider>
      </InstanceProvider>
    </ThemeProvider>
  );
}
