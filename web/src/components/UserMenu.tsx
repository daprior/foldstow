import { useNavigate } from "react-router";
import { DropdownMenu } from "radix-ui";
import { ChevronsUpDown, Keyboard, LogOut, Settings, Users } from "lucide-react";
import { initials, isAdmin, useAuth } from "@/store/auth";
import { toast } from "@/store/toasts";

export function UserMenu({ onShortcuts }: { onShortcuts: () => void }) {
  const { user, mode, logout } = useAuth();
  const navigate = useNavigate();
  if (!user || mode === "none") return null;
  const name = user.displayName || user.username;

  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <button
          className="group flex h-10 w-full items-center gap-2.5 rounded-[var(--radius-md)] px-2 text-left transition-colors duration-100 hover:bg-ink/[0.05] data-[state=open]:bg-ink/[0.06] dark:hover:bg-white/[0.06] dark:data-[state=open]:bg-white/[0.08]"
          aria-label="Account menu"
        >
          <Avatar name={name} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-sm font-medium text-ink">{name}</span>
            <span className="block truncate text-2xs text-ink-3">{user.role === "admin" ? "Administrator" : `@${user.username}`}</span>
          </span>
          <ChevronsUpDown size={14} className="shrink-0 text-ink-3" />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content className="menu z-50 w-[216px]" side="top" align="start" sideOffset={6}>
          <div className="px-2 pt-1.5 pb-2">
            <div className="truncate text-sm font-medium text-ink">{name}</div>
            <div className="truncate text-xs text-ink-3">@{user.username}</div>
          </div>
          <DropdownMenu.Separator className="menu-sep" />
          <DropdownMenu.Item className="menu-item" onSelect={() => navigate("/settings/account")}>
            <Settings size={14} /> Settings
          </DropdownMenu.Item>
          {isAdmin(user) && (
            <DropdownMenu.Item className="menu-item" onSelect={() => navigate("/settings/users")}>
              <Users size={14} /> Users
            </DropdownMenu.Item>
          )}
          <DropdownMenu.Item className="menu-item" onSelect={onShortcuts}>
            <Keyboard size={14} /> Keyboard shortcuts
            <span className="menu-hint">?</span>
          </DropdownMenu.Item>
          <DropdownMenu.Separator className="menu-sep" />
          <DropdownMenu.Item
            className="menu-item"
            onSelect={() =>
              void logout().then(() => {
                toast.info("Signed out");
                navigate("/login", { replace: true });
              })
            }
          >
            <LogOut size={14} /> Sign out
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}

export function Avatar({ name, size = 26 }: { name: string; size?: number }) {
  // A stable hue per name keeps avatars distinguishable without a palette of random colors.
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.charCodeAt(0)) % 360;
  return (
    <span
      className="flex shrink-0 items-center justify-center rounded-full font-semibold text-white"
      style={{ width: size, height: size, fontSize: Math.round(size * 0.42), background: `oklch(58% 0.14 ${h})`, boxShadow: "inset 0 0 0 1px oklch(100% 0 0 / 0.15)" }}
      aria-hidden="true"
    >
      {initials(name)}
    </span>
  );
}
