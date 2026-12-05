import { create } from "zustand";

/** Transient UI state that should not persist (mobile drawer). */
export const useUI = create<{ navOpen: boolean; setNavOpen: (o: boolean) => void }>()((set) => ({
  navOpen: false,
  setNavOpen: (navOpen) => set({ navOpen }),
}));
