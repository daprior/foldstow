import { useEffect } from "react";
import { Navigate, Route, Routes, useLocation, useParams } from "react-router";
import { Tooltip } from "radix-ui";
import { useSources } from "./hooks/useFs";
import { Browser } from "./pages/Browser";
import { Login } from "./pages/Login";
import { Setup } from "./pages/Setup";
import { Settings } from "./pages/Settings";
import { SharePage } from "./pages/SharePage";
import { TrashPage } from "./pages/TrashPage";
import { Toasts } from "./components/Toasts";
import { Logo } from "./components/Logo";
import { useAuth } from "./store/auth";

function Home() {
  const { data, isLoading, error } = useSources();
  if (isLoading) return <Splash />;
  if (error || !data?.length)
    return <Splash message={error ? "Can't reach the Foldstow server." : "You don't have access to any sources yet. Ask an administrator."} />;
  return <Navigate to={`/s/${data[0].id}`} replace />;
}

function Splash({ message }: { message?: string }) {
  return (
    <div className="flex h-full items-center justify-center bg-app">
      <div className="flex flex-col items-center gap-4 text-center" style={{ animation: "pop-in 400ms var(--ease-out)" }}>
        <Logo size={56} />
        <div>
          <div className="text-lg font-semibold tracking-tight">Foldstow</div>
          <div className="mt-1 max-w-[40ch] text-sm text-ink-2">{message ?? "Opening your files…"}</div>
        </div>
      </div>
    </div>
  );
}

function BrowserRoute() {
  const { source = "", "*": splat = "" } = useParams();
  const path = splat
    .split("/")
    .filter(Boolean)
    .map((s) => {
      try {
        return decodeURIComponent(s);
      } catch {
        return s;
      }
    })
    .join("/");
  return <Browser key={source} source={source} path={path} />;
}

/** Routes the visitor by auth state: first-run setup, sign-in, or the app. */
function Gate() {
  const { state, refresh } = useAuth();
  const location = useLocation();

  useEffect(() => {
    void refresh();
  }, [refresh]);

  if (state === "loading") return <Splash />;
  if (state === "offline") return <Splash message="Can't reach the Foldstow server. Is it running?" />;

  const atLogin = location.pathname === "/login";
  const atSetup = location.pathname === "/setup";

  if (state === "setup") return atSetup ? <Setup /> : <Navigate to="/setup" replace />;
  if (state === "anonymous") return atLogin ? <Login /> : <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />;
  if (atLogin || atSetup) return <Navigate to="/" replace />;

  return (
    <Routes>
      <Route path="/" element={<Home />} />
      <Route path="/s/:source/*" element={<BrowserRoute />} />
      <Route path="/settings/*" element={<Settings />} />
      <Route path="/trash/:source" element={<TrashPage />} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

export function App() {
  const location = useLocation();
  // Public share pages live outside the auth gate.
  if (location.pathname.startsWith("/share/")) {
    return (
      <Tooltip.Provider delayDuration={600} skipDelayDuration={300}>
        <Routes>
          <Route path="/share/:token" element={<SharePage />} />
        </Routes>
        <Toasts />
      </Tooltip.Provider>
    );
  }
  return (
    <Tooltip.Provider delayDuration={600} skipDelayDuration={300}>
      <Gate />
      <Toasts />
    </Tooltip.Provider>
  );
}
