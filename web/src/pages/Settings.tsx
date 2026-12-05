import { useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import { NavLink, Navigate, Route, Routes, useNavigate } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Check, Copy, KeyRound, Plus, ShieldCheck, Trash2, UserRound, Users as UsersIcon, Pencil, HardDrive, Lock, Link2, Ban, Download } from "lucide-react";
import { shareUrl } from "@/components/ShareSheet";
import { FileIcon } from "@/components/FileIcon";
import { clsx } from "clsx";
import { admin, auth as authApi, shares as sharesApi, ApiError, type UserInput } from "@/lib/api";
import type { Grant, GrantLevel, Role, Share, Source, Token, User } from "@/lib/types";
import { isAdmin, useAuth } from "@/store/auth";
import { toast } from "@/store/toasts";
import { formatDate } from "@/lib/format";
import { Logo } from "@/components/Logo";
import { Sheet, Spinner, Tip } from "@/components/ui";
import { Avatar } from "@/components/UserMenu";
import { keys } from "@/hooks/useFs";

export function Settings() {
  const user = useAuth((s) => s.user);
  const navigate = useNavigate();
  useEffect(() => {
    document.title = "Settings – Foldstow";
  }, []);

  const nav = [
    { to: "/settings/account", label: "Account", Icon: UserRound },
    { to: "/settings/shares", label: "Shared links", Icon: Link2 },
    { to: "/settings/tokens", label: "API tokens", Icon: KeyRound },
    ...(isAdmin(user) ? [{ to: "/settings/users", label: "Users", Icon: UsersIcon }] : []),
  ];

  return (
    <div className="flex h-full bg-app">
      <aside className="flex w-[232px] shrink-0 flex-col bg-panel max-md:hidden">
        <div className="flex h-12 items-center gap-2 px-4">
          <Logo size={22} />
          <span className="text-sm font-semibold tracking-tight">Foldstow</span>
        </div>
        <div className="px-2.5">
          <button onClick={() => navigate("/")} className="flex h-7 w-full items-center gap-2 rounded-[var(--radius-sm)] px-2 text-sm text-ink-2 hover:bg-ink/[0.05] hover:text-ink dark:hover:bg-white/[0.06]">
            <ArrowLeft size={14} /> Back to files
          </button>
          <div className="px-2 pt-4 pb-1 text-2xs font-semibold tracking-[0.02em] text-ink-3 uppercase">Settings</div>
          <nav className="space-y-px">
            {nav.map(({ to, label, Icon }) => (
              <NavLink
                key={to}
                to={to}
                className={({ isActive }) =>
                  clsx(
                    "flex h-7 items-center gap-2 rounded-[var(--radius-sm)] px-2 text-sm transition-colors duration-100",
                    isActive ? "bg-ink/[0.08] text-ink dark:bg-white/[0.1]" : "text-ink hover:bg-ink/[0.05] dark:hover:bg-white/[0.06]",
                  )
                }
              >
                <Icon size={15} className="text-accent" strokeWidth={1.75} />
                {label}
              </NavLink>
            ))}
          </nav>
        </div>
      </aside>
      <main className="sheet my-2 mr-2 min-w-0 flex-1 overflow-y-auto scroll-quiet max-md:m-0 max-md:rounded-none">
        <div className="sticky top-0 z-10 flex items-center gap-1 overflow-x-auto px-3 py-2 glass hairline-b md:hidden">
          <button onClick={() => navigate("/")} className="tb shrink-0" aria-label="Back to files">
            <ArrowLeft size={16} />
          </button>
          {nav.map(({ to, label }) => (
            <NavLink
              key={to}
              to={to}
              className={({ isActive }) => clsx("shrink-0 rounded-full px-3 py-1 text-sm", isActive ? "seg-thumb text-ink" : "text-ink-2")}
            >
              {label}
            </NavLink>
          ))}
        </div>
        <div className="mx-auto w-full max-w-[720px] px-8 py-10 max-md:px-4 max-md:py-6">
          <Routes>
            <Route path="account" element={<Account />} />
            <Route path="tokens" element={<Tokens />} />
            <Route path="shares" element={<Shares />} />
            {isAdmin(user) && <Route path="users" element={<UsersPage />} />}
            <Route path="*" element={<Navigate to="/settings/account" replace />} />
          </Routes>
        </div>
      </main>
    </div>
  );
}

function PageTitle({ title, body, action }: { title: string; body?: string; action?: ReactNode }) {
  return (
    <div className="mb-8 flex items-start justify-between gap-4">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-ink">{title}</h1>
        {body && <p className="mt-1 max-w-[60ch] text-sm text-ink-2">{body}</p>}
      </div>
      {action}
    </div>
  );
}

function Card({ title, children, className }: { title?: string; children: ReactNode; className?: string }) {
  return (
    <section className={clsx("mb-6 rounded-[var(--radius-lg)] bg-surface", className)} style={{ boxShadow: "0 0 0 1px var(--line), var(--shadow-sm)" }}>
      {title && <h2 className="px-5 pt-4 text-base font-semibold tracking-tight text-ink">{title}</h2>}
      <div className="p-5">{children}</div>
    </section>
  );
}

function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <label className="block">
      <span className="mb-1 block text-xs font-medium text-ink-2">{label}</span>
      {children}
      {hint && <span className="mt-1 block text-xs text-ink-3">{hint}</span>}
    </label>
  );
}

// ---------------------------------------------------------------------------
// Account
// ---------------------------------------------------------------------------
function Account() {
  const { user, setUser } = useAuth();
  const [displayName, setDisplayName] = useState(user?.displayName ?? "");
  const [current, setCurrent] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");

  const saveName = useMutation({
    mutationFn: () => authApi.updateMe({ displayName: displayName.trim() }),
    onSuccess: (u) => {
      setUser(u);
      toast.success("Name updated");
    },
    onError: (e: ApiError) => toast.error("Couldn't save", e.message),
  });

  const savePw = useMutation({
    mutationFn: () => authApi.updateMe({ password: pw, currentPassword: current }),
    onSuccess: () => {
      setCurrent("");
      setPw("");
      setPw2("");
      toast.success("Password changed");
    },
    onError: (e: ApiError) => toast.error(e.code === "wrong_password" ? "Current password is wrong" : "Couldn't change password", e.code === "wrong_password" ? undefined : e.message),
  });

  if (!user) return null;
  const pwReady = current.length > 0 && pw.length >= 8 && pw === pw2;

  return (
    <>
      <PageTitle title="Account" body="How you appear to others and how you sign in." />
      <Card>
        <div className="flex items-center gap-4">
          <Avatar name={user.displayName || user.username} size={56} />
          <div className="min-w-0">
            <div className="truncate text-lg font-semibold tracking-tight">{user.displayName || user.username}</div>
            <div className="text-sm text-ink-2">
              @{user.username} · {user.role === "admin" ? "Administrator" : "Member"}
              {user.lastLoginAt && <span className="text-ink-3"> · last sign-in {formatDate(user.lastLoginAt)}</span>}
            </div>
          </div>
        </div>
        <form
          className="mt-5 flex items-end gap-3"
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            saveName.mutate();
          }}
        >
          <div className="flex-1">
            <Field label="Display name">
              <input className="field" value={displayName} onChange={(e) => setDisplayName(e.target.value)} maxLength={64} />
            </Field>
          </div>
          <button className="btn btn-secondary" disabled={saveName.isPending || displayName.trim() === user.displayName || !displayName.trim()}>
            {saveName.isPending ? <Spinner size={14} /> : "Save"}
          </button>
        </form>
      </Card>

      <Card title="Change password">
        <form
          className="space-y-3"
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            if (pwReady) savePw.mutate();
          }}
        >
          <Field label="Current password">
            <input className="field" type="password" value={current} onChange={(e) => setCurrent(e.target.value)} autoComplete="current-password" />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="New password" hint="At least 8 characters.">
              <input className="field" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="new-password" />
            </Field>
            <Field label="Confirm new password">
              <input className="field" type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} autoComplete="new-password" />
            </Field>
          </div>
          <div className="flex items-center justify-between pt-1">
            <span className="text-xs text-danger">{pw2 && pw !== pw2 ? "The passwords don't match." : ""}</span>
            <button className="btn btn-primary" disabled={!pwReady || savePw.isPending}>
              {savePw.isPending ? <Spinner size={14} /> : "Change password"}
            </button>
          </div>
        </form>
      </Card>

      <Card title="Your access">
        {user.role === "admin" ? (
          <div className="flex items-center gap-2 text-sm text-ink-2">
            <ShieldCheck size={15} className="text-success" /> Administrators can read and write every source and manage users.
          </div>
        ) : user.grants.length === 0 ? (
          <div className="text-sm text-ink-2">You don't have access to any sources yet.</div>
        ) : (
          <ul className="divide-y divide-line text-sm">
            {user.grants.map((g) => (
              <li key={g.sourceId} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
                <HardDrive size={15} className="text-accent" strokeWidth={1.75} />
                <span className="font-medium">{g.sourceId}</span>
                {g.path && <span className="truncate text-ink-3">/{g.path}</span>}
                <LevelBadge level={g.level} className="ml-auto" />
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  );
}

function LevelBadge({ level, className }: { level: GrantLevel; className?: string }) {
  return (
    <span className={clsx("inline-flex h-5 items-center gap-1 rounded-full px-2 text-2xs font-semibold tracking-[0.02em] uppercase", level === "write" ? "bg-accent-soft text-accent" : "bg-surface-3 text-ink-2", className)}>
      {level === "read" && <Lock size={10} />}
      {level === "write" ? "Read & write" : "Read only"}
    </span>
  );
}

// ---------------------------------------------------------------------------
// API tokens
// ---------------------------------------------------------------------------
function Tokens() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["tokens"], queryFn: authApi.tokens });
  const [open, setOpen] = useState(false);
  const [secret, setSecret] = useState<{ token: Token; secret: string } | null>(null);
  const del = useMutation({
    mutationFn: (id: number) => authApi.deleteToken(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["tokens"] });
      toast.success("Token revoked");
    },
    onError: (e: ApiError) => toast.error("Couldn't revoke token", e.message),
  });

  return (
    <>
      <PageTitle
        title="API tokens"
        body="Use a token instead of your password in scripts and other apps. Send it as a Bearer token in the Authorization header."
        action={
          <button className="btn btn-primary" onClick={() => setOpen(true)}>
            <Plus size={14} /> New token
          </button>
        }
      />
      <Card>
        {q.isLoading ? (
          <div className="flex justify-center py-6 text-ink-3">
            <Spinner />
          </div>
        ) : !q.data?.length ? (
          <div className="py-6 text-center text-sm text-ink-2">No tokens yet. Create one to use Foldstow from the command line.</div>
        ) : (
          <ul className="divide-y divide-line">
            {q.data.map((t) => {
              const expired = t.expiresAt && new Date(t.expiresAt) < new Date();
              return (
                <li key={t.id} className="flex items-center gap-4 py-3 first:pt-0 last:pb-0">
                  <KeyRound size={16} className="text-ink-3" />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-sm font-medium">{t.name}</span>
                      <LevelBadge level={t.scope} />
                      {expired && <span className="text-2xs font-semibold text-danger uppercase">Expired</span>}
                    </div>
                    <div className="mt-0.5 text-xs text-ink-3 tnum">
                      <span className="font-mono">{t.prefix}…</span> · created {formatDate(t.createdAt)}
                      {t.lastUsedAt ? ` · last used ${formatDate(t.lastUsedAt)}` : " · never used"}
                      {t.expiresAt ? ` · expires ${formatDate(t.expiresAt)}` : ""}
                    </div>
                  </div>
                  <Tip label="Revoke">
                    <button className="tb text-ink-3 hover:text-danger" onClick={() => del.mutate(t.id)} aria-label={`Revoke ${t.name}`}>
                      <Trash2 size={15} />
                    </button>
                  </Tip>
                </li>
              );
            })}
          </ul>
        )}
      </Card>
      <div className="rounded-[var(--radius-md)] bg-surface-2 p-4 text-xs text-ink-2">
        <div className="mb-1 font-medium text-ink">Example</div>
        <pre className="overflow-x-auto font-mono text-[11.5px] leading-5 text-ink-2 selectable">{`curl -H "Authorization: Bearer foldstow_…" ${window.location.origin}/api/fs/<source>/`}</pre>
      </div>

      <NewTokenSheet
        open={open}
        onClose={() => setOpen(false)}
        onCreated={(r) => {
          setOpen(false);
          setSecret(r);
          void qc.invalidateQueries({ queryKey: ["tokens"] });
        }}
      />
      <SecretSheet secret={secret} onClose={() => setSecret(null)} />
    </>
  );
}

function NewTokenSheet({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: (r: { token: Token; secret: string }) => void }) {
  const user = useAuth((s) => s.user);
  const [name, setName] = useState("");
  const [scope, setScope] = useState<GrantLevel>("read");
  const [expiry, setExpiry] = useState<"never" | "30" | "90" | "365">("never");
  useEffect(() => {
    if (open) {
      setName("");
      setScope("read");
      setExpiry("never");
    }
  }, [open]);
  const canWrite = user?.role === "admin" || user?.grants.some((g) => g.level === "write");
  const create = useMutation({
    mutationFn: () =>
      authApi.createToken({
        name: name.trim(),
        scope,
        expiresAt: expiry === "never" ? null : new Date(Date.now() + Number(expiry) * 86_400_000).toISOString(),
      }),
    onSuccess: onCreated,
    onError: (e: ApiError) => toast.error("Couldn't create token", e.message),
  });
  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()} title="New API token" description="You'll see the token once. Store it somewhere safe.">
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) create.mutate();
        }}
      >
        <Field label="Name" hint="What will use it, e.g. “backup script” or “Shortcuts on iPhone”.">
          <input className="field" value={name} onChange={(e) => setName(e.target.value)} autoFocus maxLength={64} />
        </Field>
        <Field label="Scope">
          <Segmented
            value={scope}
            onChange={setScope}
            options={[
              { v: "read", label: "Read only" },
              { v: "write", label: "Read & write", disabled: !canWrite },
            ]}
          />
        </Field>
        <Field label="Expires">
          <Segmented
            value={expiry}
            onChange={setExpiry}
            options={[
              { v: "never", label: "Never" },
              { v: "30", label: "30 days" },
              { v: "90", label: "90 days" },
              { v: "365", label: "1 year" },
            ]}
          />
        </Field>
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="btn btn-primary" disabled={!name.trim() || create.isPending}>
            {create.isPending ? <Spinner size={14} /> : "Create token"}
          </button>
        </div>
      </form>
    </Sheet>
  );
}

function SecretSheet({ secret, onClose }: { secret: { token: Token; secret: string } | null; onClose: () => void }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => setCopied(false), [secret]);
  return (
    <Sheet open={!!secret} onOpenChange={(o) => !o && onClose()} title={secret ? `Token “${secret.token.name}” created` : ""} description="Copy it now. For your safety Foldstow can't show it again.">
      {secret && (
        <>
          <div className="flex items-center gap-2 rounded-[var(--radius-md)] bg-surface-2 p-3">
            <code className="min-w-0 flex-1 truncate font-mono text-sm text-ink selectable">{secret.secret}</code>
            <button
              className={clsx("btn h-7 px-2.5", copied ? "btn-secondary text-success" : "btn-primary")}
              onClick={() => {
                void navigator.clipboard.writeText(secret.secret).then(() => setCopied(true));
              }}
            >
              {copied ? (
                <>
                  <Check size={13} /> Copied
                </>
              ) : (
                <>
                  <Copy size={13} /> Copy
                </>
              )}
            </button>
          </div>
          <div className="mt-4 flex justify-end">
            <button className="btn btn-secondary" onClick={onClose}>
              Done
            </button>
          </div>
        </>
      )}
    </Sheet>
  );
}

function Segmented<T extends string>({ value, onChange, options }: { value: T; onChange: (v: T) => void; options: { v: T; label: string; disabled?: boolean }[] }) {
  return (
    <div className="inline-flex h-8 w-full items-center rounded-[var(--radius-sm)] bg-surface-3 p-0.5" role="radiogroup">
      {options.map((o) => (
        <button
          key={o.v}
          type="button"
          role="radio"
          aria-checked={value === o.v}
          disabled={o.disabled}
          onClick={() => onChange(o.v)}
          className={clsx(
            "h-7 flex-1 rounded-[5px] text-sm transition-[background-color,color,box-shadow] duration-150 disabled:opacity-40",
            value === o.v ? "seg-thumb font-medium text-ink" : "text-ink-2 hover:text-ink",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Users (admin)
// ---------------------------------------------------------------------------
function UsersPage() {
  const me = useAuth((s) => s.user);
  const qc = useQueryClient();
  const users = useQuery({ queryKey: ["admin-users"], queryFn: admin.users });
  const sources = useQuery({ queryKey: ["admin-sources"], queryFn: admin.sources });
  const [editing, setEditing] = useState<User | "new" | null>(null);
  const [deleting, setDeleting] = useState<User | null>(null);

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ["admin-users"] });
    void qc.invalidateQueries({ queryKey: keys.sources });
  };

  const del = useMutation({
    mutationFn: (id: number) => admin.deleteUser(id),
    onSuccess: () => {
      refresh();
      setDeleting(null);
      toast.success("User deleted");
    },
    onError: (e: ApiError) => toast.error(e.code === "last_admin" ? "Foldstow needs at least one administrator" : "Couldn't delete user", e.code === "last_admin" ? undefined : e.message),
  });

  return (
    <>
      <PageTitle
        title="Users"
        body="Who can sign in, and which folders they can see and change."
        action={
          <button className="btn btn-primary" onClick={() => setEditing("new")}>
            <Plus size={14} /> Add user
          </button>
        }
      />
      <Card className="overflow-hidden" >
        {users.isLoading ? (
          <div className="flex justify-center py-6 text-ink-3">
            <Spinner />
          </div>
        ) : (
          <ul className="-m-5 divide-y divide-line">
            {(users.data ?? []).map((u) => {
              const name = u.displayName || u.username;
              return (
                <li key={u.id} className={clsx("flex items-center gap-3 px-5 py-3", u.disabled && "opacity-60")}>
                  <Avatar name={name} size={34} />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-sm font-medium">{name}</span>
                      {u.id === me?.id && <span className="text-2xs text-ink-3">(you)</span>}
                      {u.role === "admin" && (
                        <span className="inline-flex h-5 items-center gap-1 rounded-full bg-accent-soft px-2 text-2xs font-semibold tracking-[0.02em] text-accent uppercase">
                          <ShieldCheck size={10} /> Admin
                        </span>
                      )}
                      {u.disabled && <span className="text-2xs font-semibold text-danger uppercase">Disabled</span>}
                    </div>
                    <div className="mt-0.5 truncate text-xs text-ink-3">
                      @{u.username} · {u.role === "admin" ? "all sources" : u.grants.length === 0 ? "no access yet" : summarizeGrants(u.grants)}
                      {u.lastLoginAt && ` · signed in ${formatDate(u.lastLoginAt)}`}
                    </div>
                  </div>
                  <Tip label="Edit">
                    <button className="tb" onClick={() => setEditing(u)} aria-label={`Edit ${name}`}>
                      <Pencil size={15} />
                    </button>
                  </Tip>
                  <Tip label="Delete">
                    <button className="tb text-ink-3 hover:text-danger" onClick={() => setDeleting(u)} aria-label={`Delete ${name}`} disabled={u.id === me?.id}>
                      <Trash2 size={15} />
                    </button>
                  </Tip>
                </li>
              );
            })}
          </ul>
        )}
      </Card>

      <UserSheet user={editing} sources={sources.data ?? []} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); refresh(); }} />

      <Sheet open={!!deleting} onOpenChange={(o) => !o && setDeleting(null)} title={deleting ? `Delete ${deleting.displayName || deleting.username}?` : ""} description="They won't be able to sign in anymore. Their files stay where they are.">
        <div className="flex justify-end gap-2">
          <button className="btn btn-secondary" onClick={() => setDeleting(null)}>
            Cancel
          </button>
          <button className="btn btn-danger" onClick={() => deleting && del.mutate(deleting.id)} disabled={del.isPending}>
            {del.isPending ? <Spinner size={14} /> : "Delete user"}
          </button>
        </div>
      </Sheet>
    </>
  );
}

export function suggestUsername(name: string): string {
  return name
    .toLowerCase()
    .replace(/ø/g, "o")
    .replace(/æ/g, "ae")
    .replace(/å/g, "a")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-z0-9._-]+/g, "")
    .slice(0, 32);
}

function summarizeGrants(grants: Grant[]): string {
  return grants.map((g) => `${g.sourceId}${g.path ? "/" + g.path : ""} (${g.level === "write" ? "rw" : "ro"})`).join(", ");
}

function UserSheet({ user, sources, onClose, onSaved }: { user: User | "new" | null; sources: Source[]; onClose: () => void; onSaved: () => void }) {
  const me = useAuth((s) => s.user);
  const isNew = user === "new";
  const existing = user && user !== "new" ? user : null;
  const open = user !== null;

  const [displayName, setDisplayName] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<Role>("user");
  const [disabled, setDisabled] = useState(false);
  const [grants, setGrants] = useState<Record<string, { on: boolean; level: GrantLevel; path: string }>>({});
  const [usernameTouched, setUsernameTouched] = useState(false);

  useEffect(() => {
    if (!isNew || usernameTouched) return;
    setUsername(suggestUsername(displayName));
  }, [displayName, isNew, usernameTouched]);

  useEffect(() => {
    if (!open) return;
    setUsernameTouched(false);
    setDisplayName(existing?.displayName ?? "");
    setUsername(existing?.username ?? "");
    setPassword("");
    setRole(existing?.role ?? "user");
    setDisabled(existing?.disabled ?? false);
    const g: Record<string, { on: boolean; level: GrantLevel; path: string }> = {};
    for (const s of sources) {
      const ex = existing?.grants.find((x) => x.sourceId === s.id);
      g[s.id] = { on: !!ex, level: ex?.level ?? "write", path: ex?.path ?? "" };
    }
    setGrants(g);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, existing?.id, sources.length]);

  const body = useMemo((): UserInput => {
    const out: UserInput = { displayName: displayName.trim(), role };
    if (isNew) out.username = username.trim().toLowerCase();
    else out.disabled = disabled;
    if (password) out.password = password;
    out.grants =
      role === "admin"
        ? []
        : Object.entries(grants)
            .filter(([, g]) => g.on)
            .map(([sourceId, g]) => ({ sourceId, level: g.level, path: g.path.replace(/^\/+|\/+$/g, "") }));
    return out;
  }, [displayName, role, disabled, isNew, username, password, grants]);

  const save = useMutation({
    mutationFn: () => (isNew ? admin.createUser(body) : admin.updateUser(existing!.id, body)),
    onSuccess: () => {
      toast.success(isNew ? "User created" : "User updated");
      onSaved();
    },
    onError: (e: ApiError) =>
      toast.error(
        e.code === "conflict" ? "Username already taken" : e.code === "last_admin" ? "Foldstow needs at least one administrator" : "Couldn't save user",
        e.code === "conflict" || e.code === "last_admin" ? undefined : e.message,
      ),
  });

  const usernameOk = /^[a-z0-9._-]{2,32}$/.test(username.trim().toLowerCase());
  const ready = (isNew ? usernameOk && password.length >= 8 : password.length === 0 || password.length >= 8) && !save.isPending;
  const isSelf = existing?.id === me?.id;

  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()} title={isNew ? "Add user" : `Edit ${existing?.displayName || existing?.username}`} width={520}>
      <form
        className="space-y-5"
        onSubmit={(e) => {
          e.preventDefault();
          if (ready) save.mutate();
        }}
      >
        <div className="grid grid-cols-2 gap-3">
          <Field label="Name">
            <input className="field" value={displayName} onChange={(e) => setDisplayName(e.target.value)} autoFocus={isNew} maxLength={64} />
          </Field>
          <Field label="Username" hint={isNew ? "Letters, numbers, dots, dashes." : "Usernames can't be changed."}>
            <input
              className="field disabled:opacity-60"
              value={username}
              onChange={(e) => {
                setUsernameTouched(true);
                setUsername(e.target.value.toLowerCase());
              }}
              disabled={!isNew}
              autoCapitalize="none"
              spellCheck={false}
            />
          </Field>
        </div>
        <Field label={isNew ? "Password" : "New password"} hint={isNew ? "At least 8 characters. Share it with them; they can change it later." : "Leave empty to keep the current password."}>
          <input className="field" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
        </Field>

        <div>
          <span className="mb-1 block text-xs font-medium text-ink-2">Role</span>
          <Segmented
            value={role}
            onChange={setRole}
            options={[
              { v: "user", label: "Member", disabled: isSelf },
              { v: "admin", label: "Administrator", disabled: false },
            ]}
          />
          <span className="mt-1 block text-xs text-ink-3">{role === "admin" ? "Full access to every source, can manage users." : "Access only to the sources and folders below."}</span>
        </div>

        {role === "user" && (
          <div>
            <span className="mb-1.5 block text-xs font-medium text-ink-2">Access</span>
            <div className="divide-y divide-line rounded-[var(--radius-md)]" style={{ boxShadow: "0 0 0 1px var(--line)" }}>
              {sources.map((s) => {
                const g = grants[s.id] ?? { on: false, level: "write" as GrantLevel, path: "" };
                const set = (patch: Partial<typeof g>) => setGrants((all) => ({ ...all, [s.id]: { ...g, ...patch } }));
                return (
                  <div key={s.id} className="p-3">
                    <div className="flex items-center gap-3">
                      <input type="checkbox" className="accent-[var(--accent)]" checked={g.on} onChange={(e) => set({ on: e.target.checked })} id={`g-${s.id}`} />
                      <label htmlFor={`g-${s.id}`} className="flex flex-1 items-center gap-2 text-sm">
                        <HardDrive size={14} className="text-accent" strokeWidth={1.75} />
                        <span className="font-medium">{s.name}</span>
                        {s.readOnly && <span className="text-2xs text-ink-3 uppercase">read-only source</span>}
                      </label>
                      {g.on && (
                        <div className="w-[196px]">
                          <Segmented
                            value={s.readOnly ? "read" : g.level}
                            onChange={(v) => set({ level: v })}
                            options={[
                              { v: "read", label: "Read" },
                              { v: "write", label: "Read & write", disabled: s.readOnly },
                            ]}
                          />
                        </div>
                      )}
                    </div>
                    {g.on && (
                      <div className="mt-2 flex items-center gap-2 pl-7">
                        <span className="text-xs text-ink-3">Limit to folder</span>
                        <input className="field h-7 flex-1 font-mono text-xs" placeholder="(whole source)" value={g.path} onChange={(e) => set({ path: e.target.value })} spellCheck={false} />
                      </div>
                    )}
                  </div>
                );
              })}
              {sources.length === 0 && <div className="p-3 text-sm text-ink-3">No sources configured.</div>}
            </div>
          </div>
        )}

        {!isNew && !isSelf && (
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" className="accent-[var(--accent)]" checked={disabled} onChange={(e) => setDisabled(e.target.checked)} />
            Disable sign-in for this user
          </label>
        )}

        <div className="flex justify-end gap-2 pt-1">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="btn btn-primary" disabled={!ready}>
            {save.isPending ? <Spinner size={14} /> : isNew ? "Create user" : "Save changes"}
          </button>
        </div>
      </form>
    </Sheet>
  );
}

// ---------------------------------------------------------------------------
// Shared links
// ---------------------------------------------------------------------------
function Shares() {
  const me = useAuth((s) => s.user);
  const qc = useQueryClient();
  const [all, setAll] = useState(false);
  const q = useQuery({ queryKey: ["shares", all], queryFn: () => sharesApi.list(all) });
  const [copiedId, setCopiedId] = useState<number | null>(null);
  const refresh = () => void qc.invalidateQueries({ queryKey: ["shares"] });

  const toggle = useMutation({
    mutationFn: (s: Share) => sharesApi.update(s.id, { disabled: !s.disabled }),
    onSuccess: refresh,
    onError: (e: ApiError) => toast.error("Couldn't update link", e.message),
  });
  const del = useMutation({
    mutationFn: (id: number) => sharesApi.remove(id),
    onSuccess: () => {
      refresh();
      toast.success("Link deleted");
    },
    onError: (e: ApiError) => toast.error("Couldn't delete link", e.message),
  });

  const copy = (s: Share) => {
    void navigator.clipboard.writeText(shareUrl(s)).then(() => {
      setCopiedId(s.id);
      setTimeout(() => setCopiedId(null), 1500);
    });
  };

  return (
    <>
      <PageTitle
        title="Shared links"
        body="Links you've created. Anyone with a link can view and download, nothing else. Right-click a file or folder and choose Share to make one."
        action={
          isAdmin(me) ? (
            <label className="flex items-center gap-2 text-sm text-ink-2">
              <input type="checkbox" className="accent-[var(--accent)]" checked={all} onChange={(e) => setAll(e.target.checked)} /> Everyone's links
            </label>
          ) : undefined
        }
      />
      <Card>
        {q.isLoading ? (
          <div className="flex justify-center py-6 text-ink-3">
            <Spinner />
          </div>
        ) : !q.data?.length ? (
          <div className="py-6 text-center text-sm text-ink-2">No links yet.</div>
        ) : (
          <ul className="divide-y divide-line">
            {q.data.map((s) => {
              const expired = s.expiresAt && new Date(s.expiresAt) < new Date();
              const exhausted = s.maxDownloads !== null && s.downloads >= s.maxDownloads;
              const dead = s.disabled || expired || exhausted;
              return (
                <li key={s.id} className={clsx("flex items-center gap-4 py-3 first:pt-0 last:pb-0", dead && "opacity-60")}>
                  <FileIcon item={{ name: s.name, path: s.path, isDir: s.isDir, size: 0, modified: s.createdAt, mime: "" }} source={s.sourceId} size={28} thumbs={false} />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-sm font-medium">{s.name}</span>
                      {s.hasPassword && <Lock size={12} className="text-ink-3" />}
                      {s.disabled && <span className="text-2xs font-semibold text-danger uppercase">Disabled</span>}
                      {expired && <span className="text-2xs font-semibold text-danger uppercase">Expired</span>}
                      {exhausted && !expired && <span className="text-2xs font-semibold text-warning uppercase">Limit reached</span>}
                    </div>
                    <div className="mt-0.5 truncate text-xs text-ink-3 tnum">
                      /{s.path} · <Download size={11} className="inline -mt-0.5" /> {s.downloads}
                      {s.maxDownloads ? ` of ${s.maxDownloads}` : ""}
                      {s.expiresAt ? ` · expires ${formatDate(s.expiresAt)}` : " · never expires"}
                      {all && s.createdBy && s.createdBy.id !== me?.id ? ` · by ${s.createdBy.displayName || s.createdBy.username}` : ""}
                    </div>
                  </div>
                  <Tip label={copiedId === s.id ? "Copied" : "Copy link"}>
                    <button className={clsx("tb", copiedId === s.id && "text-success")} onClick={() => copy(s)} aria-label="Copy link">
                      {copiedId === s.id ? <Check size={15} /> : <Copy size={15} />}
                    </button>
                  </Tip>
                  <Tip label={s.disabled ? "Enable" : "Disable"}>
                    <button className={clsx("tb", s.disabled && "text-accent")} onClick={() => toggle.mutate(s)} aria-label={s.disabled ? "Enable" : "Disable"}>
                      <Ban size={15} />
                    </button>
                  </Tip>
                  <Tip label="Delete link">
                    <button className="tb text-ink-3 hover:text-danger" onClick={() => del.mutate(s.id)} aria-label="Delete link">
                      <Trash2 size={15} />
                    </button>
                  </Tip>
                </li>
              );
            })}
          </ul>
        )}
      </Card>
    </>
  );
}
