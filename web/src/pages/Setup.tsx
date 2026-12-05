import { useEffect, useRef, useState, type FormEvent } from "react";
import { useNavigate } from "react-router";
import { ArrowRight, ShieldCheck } from "lucide-react";
import { auth as authApi, ApiError } from "@/lib/api";
import { useAuth } from "@/store/auth";
import { Logo } from "@/components/Logo";
import { Spinner } from "@/components/ui";
import { AuthShell } from "./Login";
import { suggestUsername } from "./Settings";

const usernameRe = /^[a-z0-9._-]{2,32}$/;

export function Setup() {
  const navigate = useNavigate();
  const setUser = useAuth((s) => s.setUser);
  const [displayName, setDisplayName] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const first = useRef<HTMLInputElement>(null);

  useEffect(() => {
    first.current?.focus();
    document.title = "Welcome – Foldstow";
  }, []);

  // Suggest a username from the display name until the user edits it.
  const [usernameTouched, setUsernameTouched] = useState(false);
  useEffect(() => {
    if (usernameTouched) return;
    setUsername(suggestUsername(displayName));
  }, [displayName, usernameTouched]);

  const problems: string[] = [];
  if (username && !usernameRe.test(username)) problems.push("Usernames are 2–32 characters: letters, numbers, dots, dashes, underscores.");
  if (password && password.length < 8) problems.push("Use at least 8 characters for the password.");
  if (confirm && confirm !== password) problems.push("The passwords don't match.");
  const ready = usernameRe.test(username) && password.length >= 8 && confirm === password && !busy;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    setBusy(true);
    setError(null);
    try {
      const u = await authApi.setup({ username, password, displayName: displayName.trim() || undefined });
      setUser(u);
      navigate("/", { replace: true });
    } catch (err) {
      const ae = err as ApiError;
      setError(
        ae.code === "already_setup"
          ? "Foldstow is already set up. Sign in instead."
          : ae.code === "setup_forbidden"
            ? "For safety, the first account can only be created from your own network (home, LAN, Tailscale or VPN). To set up from elsewhere, start Foldstow with FOLDSTOW_ADMIN_USER and FOLDSTOW_ADMIN_PASSWORD."
            : ae.code === "rate_limited"
              ? "Too many attempts. Wait a minute and try again."
              : ae.message || "Couldn't create the account.",
      );
      if (ae.code === "already_setup") setTimeout(() => navigate("/login", { replace: true }), 1200);
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell width={420}>
      <div className="mb-7 flex flex-col items-center text-center">
        <Logo size={56} />
        <h1 className="mt-5 text-xl font-semibold tracking-tight text-ink">Welcome to Foldstow</h1>
        <p className="mt-1 max-w-[34ch] text-sm text-ink-2">Create the first account. It becomes the administrator and can add more people later.</p>
      </div>
      <form onSubmit={submit} className="space-y-3">
        <label className="block">
          <span className="mb-1 block text-xs font-medium text-ink-2">Your name</span>
          <input ref={first} className="field h-9" value={displayName} onChange={(e) => setDisplayName(e.target.value)} autoComplete="name" placeholder="Alex" />
        </label>
        <label className="block">
          <span className="mb-1 block text-xs font-medium text-ink-2">Username</span>
          <input
            className="field h-9"
            value={username}
            onChange={(e) => {
              setUsernameTouched(true);
              setUsername(e.target.value.toLowerCase());
            }}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
          />
        </label>
        <div className="grid grid-cols-2 gap-3">
          <label className="block">
            <span className="mb-1 block text-xs font-medium text-ink-2">Password</span>
            <input className="field h-9" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" required />
          </label>
          <label className="block">
            <span className="mb-1 block text-xs font-medium text-ink-2">Confirm</span>
            <input className="field h-9" type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="new-password" required />
          </label>
        </div>
        <div className="min-h-5 text-xs text-danger" role="alert" aria-live="polite">
          {error ?? problems[0]}
        </div>
        <button type="submit" className="btn btn-primary h-9 w-full" disabled={!ready}>
          {busy ? <Spinner size={15} /> : <>Create admin account <ArrowRight size={14} /></>}
        </button>
      </form>
      <div className="mt-5 flex items-start gap-2 rounded-[var(--radius-md)] bg-surface-2 p-3 text-xs text-ink-2">
        <ShieldCheck size={14} className="mt-0.5 shrink-0 text-success" />
        <span>This screen only appears while Foldstow has no users. Passwords are stored hashed with Argon2id, on your server.</span>
      </div>
    </AuthShell>
  );
}
