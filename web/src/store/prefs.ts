import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { SortDir, SortKey, ViewMode } from "@/lib/types";

import { useAuth } from "./auth";

export type Theme = "system" | "light" | "dark";
export interface Place {
  source: string;
  path: string;
  name: string;
}
interface UserData {
  favorites: Place[];
  recents: (Place & { at: number })[];
}
const userKey = () => String(useAuth.getState().user?.id ?? "anon");
const empty: UserData = { favorites: [], recents: [] };
export type IconSize = "s" | "m" | "l";

interface Prefs {
  viewMode: ViewMode;
  sortKey: SortKey;
  sortDir: SortDir;
  showHidden: boolean;
  foldersFirst: boolean;
  theme: Theme;
  sidebarOpen: boolean;
  inspectorOpen: boolean;
  iconSize: IconSize;
  /** Favorites and recents, kept per signed-in user. */
  byUser: Record<string, UserData>;

  setViewMode: (v: ViewMode) => void;
  setSort: (key: SortKey, dir?: SortDir) => void;
  toggleHidden: () => void;
  setTheme: (t: Theme) => void;
  toggleSidebar: () => void;
  toggleInspector: () => void;
  setIconSize: (s: IconSize) => void;
  toggleFavorite: (f: Place) => void;
  isFavorite: (source: string, path: string) => boolean;
  pushRecent: (r: Place) => void;
}

export const usePrefs = create<Prefs>()(
  persist(
    (set, get) => ({
      viewMode: "icons",
      sortKey: "name",
      sortDir: "asc",
      showHidden: false,
      foldersFirst: true,
      theme: "dark",
      sidebarOpen: true,
      inspectorOpen: false,
      iconSize: "m",
      byUser: {},

      setViewMode: (viewMode) => set({ viewMode }),
      setSort: (key, dir) =>
        set((s) => ({
          sortKey: key,
          sortDir: dir ?? (s.sortKey === key ? (s.sortDir === "asc" ? "desc" : "asc") : key === "modified" || key === "size" ? "desc" : "asc"),
        })),
      toggleHidden: () => set((s) => ({ showHidden: !s.showHidden })),
      setTheme: (theme) => set({ theme }),
      toggleSidebar: () => set((s) => ({ sidebarOpen: !s.sidebarOpen })),
      toggleInspector: () => set((s) => ({ inspectorOpen: !s.inspectorOpen })),
      setIconSize: (iconSize) => set({ iconSize }),
      toggleFavorite: (f) =>
        set((s) => {
          const k = userKey();
          const d = s.byUser[k] ?? empty;
          const exists = d.favorites.some((x) => x.source === f.source && x.path === f.path);
          const favorites = exists ? d.favorites.filter((x) => !(x.source === f.source && x.path === f.path)) : [...d.favorites, f];
          return { byUser: { ...s.byUser, [k]: { ...d, favorites } } };
        }),
      isFavorite: (source, path) => (get().byUser[userKey()] ?? empty).favorites.some((x) => x.source === source && x.path === path),
      pushRecent: (r) =>
        set((s) => {
          const k = userKey();
          const d = s.byUser[k] ?? empty;
          const rest = d.recents.filter((x) => !(x.source === r.source && x.path === r.path));
          return { byUser: { ...s.byUser, [k]: { ...d, recents: [{ ...r, at: Date.now() }, ...rest].slice(0, 12) } } };
        }),
    }),
    {
      name: "foldstow.prefs",
      version: 3,
      migrate: (persisted, from) => {
        const p = persisted as Record<string, unknown>;
        if (from < 2) {
          delete p.favorites;
          delete p.recents;
          p.byUser = {};
        }
        // v3: Foldstow is dark by default.
        if (from < 3 && p.theme === "system") p.theme = "dark";
        return p as unknown as Prefs;
      },
    },
  ),
);

/** Apply the theme class to <html>, following the system when asked. */
export function bindTheme(): () => void {
  const media = window.matchMedia("(prefers-color-scheme: dark)");
  const apply = () => {
    const t = usePrefs.getState().theme;
    const dark = t === "dark" || (t === "system" && media.matches);
    document.documentElement.classList.toggle("dark", dark);
  };
  apply();
  const unsub = usePrefs.subscribe(apply);
  media.addEventListener("change", apply);
  return () => {
    unsub();
    media.removeEventListener("change", apply);
  };
}

/** Favorites and recents of the signed-in user. */
export function useUserData(): UserData {
  const id = useAuth((s) => s.user?.id ?? "anon");
  return usePrefs((s) => s.byUser[String(id)]) ?? empty;
}
