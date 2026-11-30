// Data for pages (DESIGN.md 24). Everything sits under ["pages"]. A `page` event refreshes the
// lists and a page's own record; a version's content never changes, so it is kept for good.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./api";
import type { Page, PageContent, PageDetail } from "./pages";

export const pagesKeys = {
  lists: ["pages", "list"] as const,
  list: (filter: PageFilter) => ["pages", "list", filter.job ?? "", filter.project ?? 0] as const,
  details: ["pages", "detail"] as const,
  detail: (id: string) => ["pages", "detail", id] as const,
  content: (id: string, version: number) => ["pages", "content", id, version] as const,
};

export interface PageFilter {
  job?: string;
  project?: number;
}

const pagePath = (id: string) => `/pages/${encodeURIComponent(id)}`;

export const pagesApi = {
  list: (filter: PageFilter) => {
    const search = new URLSearchParams();
    if (filter.job) search.set("job", filter.job);
    if (filter.project) search.set("project", String(filter.project));
    return api<Page[]>("/pages" + (search.size > 0 ? `?${search}` : ""));
  },
  detail: (id: string) => api<PageDetail>(pagePath(id)),
  content: (id: string, version: number) => api<PageContent>(`${pagePath(id)}/versions/${version}`),
  /** The one-page address an HTML page's sandboxed frame loads. */
  open: (id: string, version: number) => api<{ url: string }>(`${pagePath(id)}/versions/${version}/open`, { method: "POST" }),
  viewed: (id: string, version: number) => api<Page>(`${pagePath(id)}/viewed`, { method: "PUT", body: { version } }),
  remove: (id: string) => api<void>(pagePath(id), { method: "DELETE" }),
};

export function usePages(filter: PageFilter = {}, enabled = true) {
  return useQuery({ queryKey: pagesKeys.list(filter), queryFn: () => pagesApi.list(filter), enabled });
}

export function usePage(id: string) {
  return useQuery({ queryKey: pagesKeys.detail(id), queryFn: () => pagesApi.detail(id) });
}

export function usePageContent(id: string, version: number) {
  return useQuery({ queryKey: pagesKeys.content(id, version), queryFn: () => pagesApi.content(id, version), enabled: version > 0, staleTime: Infinity });
}

/** Marks a version viewed (0 clears the mark). */
export function useMarkViewed(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (version: number) => pagesApi.viewed(id, version),
    onSuccess: (page) => {
      // The answer is the page now: the tick does not wait for the refetch.
      queryClient.setQueryData<PageDetail>(pagesKeys.detail(id), (old) => (old ? { ...old, ...page } : old));
      void queryClient.invalidateQueries({ queryKey: pagesKeys.details });
      void queryClient.invalidateQueries({ queryKey: pagesKeys.lists });
    },
  });
}

export function useDeletePage(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => pagesApi.remove(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: pagesKeys.lists }),
  });
}
