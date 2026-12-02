import type {
  Details,
  InstanceConfig,
  OrphanScan,
  SearchHit,
  SearchIndexer,
  SearchSettings,
  InstanceInput,
  KindInfo,
  Snapshot,
  TestResult,
  TransferJob,
  TransferRequest,
  NBySettings,
  NByTest,
  TLSettings,
  UploadJob,
  UploadPreview,
  UploadRequestItem,
} from './types';

/** This page's own build: the entry script's name, which carries a content
 * hash. Null in development, where there is no such script. */
const ownBuild = (() => {
  try {
    return /\/assets\/(index-[\w-]+\.js)$/.exec(new URL(import.meta.url).pathname)?.[1] ?? null;
  } catch {
    return null;
  }
})();

let newerBuild = false;
const onNewer = new Set<() => void>();

/** Calls fn once the server turns out to have another build of the web UI
 * than this page: Stim was updated after the page was loaded. */
export function onNewBuild(fn: () => void): () => void {
  if (newerBuild) fn();
  onNewer.add(fn);
  return () => {
    onNewer.delete(fn);
  };
}

function noteBuild(res: Response) {
  const theirs = res.headers.get('X-Stim-UI');
  if (newerBuild || !ownBuild || !theirs || theirs === ownBuild) return;
  newerBuild = true;
  onNewer.forEach((fn) => fn());
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: init?.body ? { 'Content-Type': 'application/json' } : undefined,
  });
  noteBuild(res);
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new Error(data?.error ?? `HTTP ${res.status}`);
  }
  return data as T;
}

const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) });

export const api = {
  kinds: () => request<KindInfo[]>('/api/kinds'),
  torrents: (signal?: AbortSignal) => request<Snapshot>('/api/torrents', { signal }),
  instances: () => request<InstanceConfig[]>('/api/instances'),
  createInstance: (input: InstanceInput) => request<InstanceConfig>('/api/instances', json('POST', input)),
  updateInstance: (id: string, input: InstanceInput) =>
    request<InstanceConfig>(`/api/instances/${id}`, json('PUT', input)),
  deleteInstance: (id: string) => request<void>(`/api/instances/${id}`, { method: 'DELETE' }),
  savePath: (id: string) => request<{ path: string }>(`/api/instances/${id}/savepath`),
  retryInstance: (id: string) => request<void>(`/api/instances/${id}/retry`, json('POST', {})),
  testInstance: (input: InstanceInput) => request<TestResult>('/api/instances/test', json('POST', input)),
  act: (action: 'pause' | 'resume', items: { instanceId: string; hash: string }[]) =>
    request<{ failed: Record<string, string> }>('/api/torrents/action', json('POST', { action, items })),
  remove: (items: { instanceId: string; hash: string }[], deleteData: boolean) =>
    request<{ failed: Record<string, string> }>('/api/torrents/remove', json('POST', { items, deleteData })),
  details: (instanceId: string, hash: string) =>
    request<Details>(`/api/details?instance=${encodeURIComponent(instanceId)}&hash=${encodeURIComponent(hash)}`),
  scanOrphans: (server: string) => request<OrphanScan>('/api/orphans/scan', json('POST', { server })),
  deleteOrphans: (server: string, paths: string[]) =>
    request<{ removed: string[]; failed: Record<string, string> }>('/api/orphans/delete', json('POST', { server, paths })),
  nbySettings: () => request<NBySettings>('/api/nby/settings'),
  saveNBySettings: (input: { apiKey?: string; clearKey?: boolean; anonymous?: boolean; norTitle?: boolean }) =>
    request<NBySettings>('/api/nby/settings', json('PUT', input)),
  testNBy: (apiKey?: string) => request<NByTest>('/api/nby/test', json('POST', { apiKey })),
  previewUpload: (items: { instanceId: string; hash: string }[]) =>
    request<UploadPreview[]>('/api/uploads/preview', json('POST', { items })),
  startUpload: (items: UploadRequestItem[]) => request<UploadJob>('/api/uploads', json('POST', { items })),
  uploads: () => request<UploadJob[]>('/api/uploads'),
  cancelUpload: (id: string) => request<void>(`/api/uploads/${encodeURIComponent(id)}/cancel`, json('POST', {})),
  dismissUpload: (id: string) => request<void>(`/api/uploads/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  tlSettings: () => request<TLSettings>('/api/tl/settings'),
  saveTLSettings: (input: { passkey?: string; clearKey?: boolean }) =>
    request<TLSettings>('/api/tl/settings', json('PUT', input)),
  searchSettings: () => request<SearchSettings>('/api/search/settings'),
  saveSearchSettings: (prowlarrUrl: string, apiKey?: string) =>
    request<SearchSettings>('/api/search/settings', json('PUT', { prowlarrUrl, apiKey })),
  testSearch: (prowlarrUrl: string, apiKey?: string) =>
    request<{ ok: boolean; version?: string; error?: string; indexers?: SearchIndexer[] }>(
      '/api/search/test',
      json('POST', { prowlarrUrl, apiKey }),
    ),
  searchIndexers: () => request<SearchIndexer[]>('/api/search/indexers'),
  search: (query: string, indexerIds: number[], categories: number[]) =>
    request<{ hits: SearchHit[]; tookMs: number }>('/api/search', json('POST', { query, indexerIds, categories })),
  grab: (g: { id: string; instanceId: string; savePath: string; label: string; paused: boolean }) =>
    request<{ client: string }>('/api/search/grab', json('POST', g)),
  transfers: () => request<TransferJob[]>('/api/transfers'),
  startTransfer: (req: TransferRequest) => request<TransferJob>('/api/transfers', json('POST', req)),
  cancelTransfer: (id: string) => request<void>(`/api/transfers/${id}/cancel`, json('POST', {})),
};
