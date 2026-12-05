import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "@/lib/api";
import type { Item, Listing } from "@/lib/types";
import { parentPath } from "@/lib/format";
import { toast } from "@/store/toasts";

export const keys = {
  sources: ["sources"] as const,
  usage: (source: string) => ["usage", source] as const,
  listing: (source: string, path: string) => ["listing", source, path] as const,
};

export function useSources() {
  return useQuery({ queryKey: keys.sources, queryFn: api.sources, staleTime: 60_000 });
}

export function useUsage(source: string | undefined) {
  return useQuery({
    queryKey: keys.usage(source ?? ""),
    queryFn: () => api.usage(source!),
    enabled: !!source,
    staleTime: 60_000,
  });
}

export function useListing(source: string | undefined, path: string) {
  return useQuery<Listing, ApiError>({
    queryKey: keys.listing(source ?? "", path),
    queryFn: () => api.list(source!, path),
    enabled: !!source,
    staleTime: 10_000,
    placeholderData: (prev) => prev,
    retry: (count, err) => err.status >= 500 && count < 2,
  });
}

/** Mutations that keep listings in sync and report errors as toasts. */
export function useFsActions(source: string) {
  const qc = useQueryClient();
  const refresh = (...paths: string[]) => {
    const seen = new Set(paths);
    for (const p of seen) void qc.invalidateQueries({ queryKey: keys.listing(source, p) });
  };

  const mkdir = useMutation({
    mutationFn: ({ path }: { path: string }) => api.mkdir(source, path),
    onSuccess: (_d, v) => refresh(parentPath(v.path)),
    onError: (e: ApiError) => toast.error("Couldn't create folder", e.message),
  });

  const rename = useMutation({
    mutationFn: ({ path, destination }: { path: string; destination: string }) => api.move(source, path, destination),
    onSuccess: (_d, v) => refresh(parentPath(v.path), parentPath(v.destination)),
    onError: (e: ApiError, v) =>
      toast.error(
        e.code === "conflict" ? "Name already taken" : "Couldn't rename",
        e.code === "conflict" ? `“${v.destination.split("/").pop()}” already exists here.` : e.message,
      ),
  });

  const move = useMutation({
    mutationFn: async ({ paths, toDir }: { paths: string[]; toDir: string }) => {
      const results = await Promise.allSettled(
        paths.map((p) => api.move(source, p, [toDir, p.split("/").pop()!].filter(Boolean).join("/"))),
      );
      const failed = results.filter((r) => r.status === "rejected") as PromiseRejectedResult[];
      return { moved: results.length - failed.length, failed };
    },
    onSuccess: (r, v) => {
      refresh(v.toDir, ...v.paths.map(parentPath));
      if (r.failed.length) {
        const first = r.failed[0].reason as ApiError;
        toast.error(`${r.failed.length} item${r.failed.length === 1 ? "" : "s"} couldn't be moved`, first.message);
      }
    },
    onError: (e: ApiError) => toast.error("Couldn't move", e.message),
  });

  const copy = useMutation({
    mutationFn: async ({ paths, toDir }: { paths: string[]; toDir: string }) => {
      const results = await Promise.allSettled(
        paths.map((p) => api.copy(source, p, [toDir, p.split("/").pop()!].filter(Boolean).join("/"))),
      );
      const failed = results.filter((r) => r.status === "rejected") as PromiseRejectedResult[];
      return { copied: results.length - failed.length, failed };
    },
    onSuccess: (r, v) => {
      refresh(v.toDir);
      if (r.failed.length) {
        const first = r.failed[0].reason as ApiError;
        toast.error(`${r.failed.length} item${r.failed.length === 1 ? "" : "s"} couldn't be copied`, first.message);
      }
    },
    onError: (e: ApiError) => toast.error("Couldn't copy", e.message),
  });

  const remove = useMutation({
    mutationFn: async ({ paths, permanent }: { paths: string[]; permanent?: boolean }) => {
      const results = await Promise.allSettled(paths.map((p) => (permanent ? api.removePermanently(source, p) : api.remove(source, p))));
      const failed = results.filter((r) => r.status === "rejected") as PromiseRejectedResult[];
      const trashIds = results.flatMap((r) => (r.status === "fulfilled" && r.value && typeof r.value === "object" && "trashId" in r.value && r.value.trashId ? [r.value.trashId] : []));
      return { removed: results.length - failed.length, failed, trashIds };
    },
    onSuccess: (r, v) => {
      refresh(...v.paths.map(parentPath));
      void qc.invalidateQueries({ queryKey: ["trash", source] });
      if (r.failed.length) {
        const first = r.failed[0].reason as ApiError;
        toast.error(`${r.failed.length} item${r.failed.length === 1 ? "" : "s"} couldn't be deleted`, first.message);
      }
    },
    onError: (e: ApiError) => toast.error("Couldn't delete", e.message),
  });

  return { mkdir, rename, move, copy, remove, refresh };
}

export function itemsOf(listing: Listing | undefined): Item[] {
  return listing?.items ?? [];
}
