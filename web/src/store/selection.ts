import { create } from "zustand";

interface SelectionState {
  /** Selected item paths within the current folder. */
  selected: Set<string>;
  /** Anchor for shift-range selection. */
  anchor: string | null;
  /** Keyboard focus (cursor) path. */
  cursor: string | null;
  /** Path currently being renamed inline, if any. */
  renaming: string | null;

  set: (paths: Iterable<string>, anchor?: string | null) => void;
  select: (path: string) => void;
  toggle: (path: string) => void;
  range: (ordered: string[], to: string) => void;
  clear: () => void;
  setCursor: (path: string | null) => void;
  setRenaming: (path: string | null) => void;
}

export const useSelection = create<SelectionState>()((set, get) => ({
  selected: new Set(),
  anchor: null,
  cursor: null,
  renaming: null,

  set: (paths, anchor) => {
    const selected = new Set(paths);
    const first = selected.values().next().value ?? null;
    set({ selected, anchor: anchor === undefined ? first : anchor, cursor: anchor ?? first });
  },
  select: (path) => set({ selected: new Set([path]), anchor: path, cursor: path }),
  toggle: (path) => {
    const selected = new Set(get().selected);
    if (selected.has(path)) selected.delete(path);
    else selected.add(path);
    set({ selected, anchor: path, cursor: path });
  },
  range: (ordered, to) => {
    const anchor = get().anchor ?? to;
    const a = ordered.indexOf(anchor);
    const b = ordered.indexOf(to);
    if (a < 0 || b < 0) return set({ selected: new Set([to]), anchor: to, cursor: to });
    const [lo, hi] = a < b ? [a, b] : [b, a];
    set({ selected: new Set(ordered.slice(lo, hi + 1)), cursor: to });
  },
  clear: () => set({ selected: new Set(), anchor: null, cursor: null }),
  setCursor: (cursor) => set({ cursor }),
  setRenaming: (renaming) => set({ renaming }),
}));
