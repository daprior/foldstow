import { useEffect, useRef, useState, type FormEvent } from "react";
import { useLocation, useNavigate } from "react-router";
import { ArrowRight } from "lucide-react";
import { auth as authApi, ApiError } from "@/lib/api";
import { useAuth } from "@/store/auth";
import { Logo } from "@/components/Logo";
import { Spinner } from "@/components/ui";

export function Login() {
  const navigate = useNavigate();
  const location = useLocation();
  const setUser = useAuth((s) => s.setUser);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const userRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    userRef.current?.focus();
    document.title = "Sign in – Foldstow";
  }, []);

  const from = (location.state as { from?: string } | null)?.from ?? "/";

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const u = await authApi.login({ username: username.trim().toLowerCase(), password });
      setUser(u);
      navigate(from, { replace: true });
    } catch (err) {
      const ae = err as ApiError;
      setError(
        ae.code === "invalid_credentials"
          ? "That username and password don't match."
          : ae.code === "rate_limited"
            ? "Too many attempts. Wait a minute and try again."
            : ae.message || "Couldn't sign in.",
      );
      setPassword("");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <div className="mb-7 flex flex-col items-center text-center">
        <Logo size={56} />
        <h1 className="mt-5 text-xl font-semibold tracking-tight text-ink">Sign in to Foldstow</h1>
        <p className="mt-1 text-sm text-ink-2">Your files, right where you left them.</p>
      </div>
      <form onSubmit={submit} className="space-y-3">
        <label className="block">
          <span className="mb-1 block text-xs font-medium text-ink-2">Username</span>
          <input
            ref={userRef}
            className="field h-9"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
          />
        </label>
        <label className="block">
          <span className="mb-1 block text-xs font-medium text-ink-2">Password</span>
          <input className="field h-9" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required />
        </label>
        <div className="min-h-5 text-xs text-danger" role="alert" aria-live="polite">
          {error}
        </div>
        <button type="submit" className="btn btn-primary h-9 w-full" disabled={busy || !username || !password}>
          {busy ? <Spinner size={15} /> : <>Sign in <ArrowRight size={14} /></>}
        </button>
      </form>
    </AuthShell>
  );
}

/** Centered card on the app ground, shared by sign-in and first-run setup. */
export function AuthShell({ children, width = 360 }: { children: React.ReactNode; width?: number }) {
  return (
    <div className="flex h-full items-center justify-center bg-app p-6">
      <div
        className="w-full rounded-[var(--radius-xl)] bg-surface p-8 shadow-lg"
        style={{ maxWidth: width, boxShadow: "0 0 0 1px var(--line), var(--shadow-lg)", animation: "pop-in 360ms var(--ease-out)" }}
      >
        {children}
      </div>
    </div>
  );
}
