import { create } from "zustand";

export interface Toast {
  id: string;
  title: string;
  description?: string;
  kind: "info" | "success" | "error";
  action?: { label: string; onClick: () => void };
  duration: number;
}

interface ToastState {
  toasts: Toast[];
  push: (t: Omit<Toast, "id" | "duration"> & { duration?: number }) => string;
  dismiss: (id: string) => void;
}

let seq = 0;

export const useToasts = create<ToastState>()((set) => ({
  toasts: [],
  push: (t) => {
    const id = `t${++seq}`;
    const toast: Toast = { id, duration: t.kind === "error" ? 7000 : 4000, ...t };
    set((s) => ({ toasts: [...s.toasts.slice(-3), toast] }));
    if (toast.duration > 0) {
      window.setTimeout(() => set((s) => ({ toasts: s.toasts.filter((x) => x.id !== id) })), toast.duration);
    }
    return id;
  },
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((x) => x.id !== id) })),
}));

export const toast = {
  info: (title: string, description?: string) => useToasts.getState().push({ kind: "info", title, description }),
  success: (title: string, description?: string) => useToasts.getState().push({ kind: "success", title, description }),
  error: (title: string, description?: string) => useToasts.getState().push({ kind: "error", title, description }),
};
