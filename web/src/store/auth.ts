import { create } from "zustand";
import { auth as authApi, setOnUnauthorized } from "@/lib/api";
import type { AuthStatus, User } from "@/lib/types";
import { queryClient } from "@/lib/queryClient";
import { forgetRecents } from "./recents";

type State = "loading" | "setup" | "anonymous" | "authenticated" | "offline";

interface AuthState {
  state: State;
  mode: AuthStatus["mode"];
  user: User | null;
  trash: { enabled: boolean; retentionDays: number } | null;
  version: string;
  refresh: () => Promise<void>;
  setUser: (u: User) => void;
  logout: () => Promise<void>;
}

export const useAuth = create<AuthState>()((set) => ({
  state: "loading",
  mode: "local",
  user: null,
  trash: null,
  version: "",
  refresh: async () => {
    try {
      const s = await authApi.status();
      set({
        mode: s.mode,
        user: s.user ?? null,
        trash: s.trash ?? null,
        version: s.version ?? "",
        state: s.setupRequired ? "setup" : s.authenticated ? "authenticated" : "anonymous",
      });
    } catch {
      set({ state: "offline" });
    }
  },
  setUser: (user) => {
    // A different person may have used this tab: never show them cached listings.
    queryClient.clear();
    set({ user, state: "authenticated" });
  },
  logout: async () => {
    const id = useAuth.getState().user?.id;
    try {
      await authApi.logout();
    } finally {
      queryClient.clear();
      if (id !== undefined) forgetRecents(String(id));
      set({ user: null, state: "anonymous" });
    }
  },
}));

// Any 401 from the API drops us back to the login screen.
setOnUnauthorized(() => {
  const { state } = useAuth.getState();
  if (state === "authenticated") {
    queryClient.clear();
    useAuth.setState({ user: null, state: "anonymous" });
  }
});

export const isAdmin = (u: User | null | undefined) => u?.role === "admin";

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}
