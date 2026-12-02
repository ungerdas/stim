import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, onNewBuild } from './api';
import type {
  InstanceConfig,
  InstanceStatus,
  KindInfo,
  NBySettings,
  Snapshot,
  TLSettings,
  Torrent,
  TransferJob,
  UploadJob,
} from './types';
import { count, rate } from './format';
import { connectionProblem } from './text';
import { InstanceDialog } from './components/InstanceDialog';
import { MoveDialog } from './components/MoveDialog';
import { StatsDialog } from './components/StatsDialog';
import { DeleteDialog } from './components/DeleteDialog';
import { TransferPanel } from './components/TransferPanel';
import { UploadDialog } from './components/UploadDialog';
import { UploadPanel } from './components/UploadPanel';
import { DetailsPanel } from './components/DetailsPanel';
import { OrphansDialog } from './components/OrphansDialog';
import { SettingsPage } from './components/SettingsPage';
import { SearchPage } from './components/SearchPage';
import { Sidebar, type StateFilter, type TrackerCount } from './components/Sidebar';
import { TorrentTable, type Sort, type SortKey } from './components/TorrentTable';
import { loadColumnPrefs, saveColumnPrefs, type ColumnPrefs } from './columns';
import { findDuplicates, torrentKey } from './duplicates';
import { buildRows, rowKeys } from './releases';

const POLL_MS = 3000;
const TRANSFER_POLL_MS = 1200;
const DISMISSED_KEY = 'stim.dismissedTransfers';
const HIDDEN_TRACKERS_KEY = 'stim.hiddenTrackers';
const DISMISSED_DUPLICATES_KEY = 'stim.dismissedDuplicates';
const GROUP_RELEASES_KEY = 'stim.groupReleases';
// Pages beside the list, by address, so the browser's back button works.
type View = 'list' | 'settings' | 'search';
const VIEW_HASH: Record<Exclude<View, 'list'>, string> = { settings: '#innstillinger', search: '#sok' };
const viewOf = (hash: string): View =>
  hash === VIEW_HASH.settings ? 'settings' : hash === VIEW_HASH.search ? 'search' : 'list';

// Small per-browser settings. Storage can be unavailable or hold junk, so
// both directions fail quietly.
function loadSet(key: string): Set<string> {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(key) ?? '[]');
    return new Set(Array.isArray(value) ? value.filter((v): v is string => typeof v === 'string') : []);
  } catch {
    return new Set();
  }
}

function saveSet(key: string, set: Set<string>, keep = Infinity) {
  try {
    localStorage.setItem(key, JSON.stringify([...set].slice(-keep)));
  } catch {
    // Not saved; the choice still applies until the page is reloaded.
  }
}
function loadFlag(key: string, fallback: boolean): boolean {
  try {
    const v = localStorage.getItem(key);
    return v === null ? fallback : v === '1';
  } catch {
    return fallback;
  }
}

function saveFlag(key: string, value: boolean) {
  try {
    localStorage.setItem(key, value ? '1' : '0');
  } catch {
    // Not saved; see saveSet.
  }
}
const INSTANCE_COLORS = 6; // --inst-0 … --inst-5 in styles.css

type DialogState = { existing: InstanceConfig | null } | null;

const TEXT_KEYS: SortKey[] = ['name', 'instance', 'state', 'label', 'tracker'];

export default function App() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  // Stim was updated after this page was loaded.
  const [updated, setUpdated] = useState(false);
  useEffect(() => onNewBuild(() => setUpdated(true)), []);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [kinds, setKinds] = useState<KindInfo[]>([]);
  const [instanceFilter, setInstanceFilter] = useState('all');
  const [stateFilter, setStateFilter] = useState<StateFilter>('all');
  const [query, setQuery] = useState('');
  const [sort, setSort] = useState<Sort>({ key: 'addedAt', dir: 'desc' });
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [dialog, setDialog] = useState<DialogState>(null);
  const [notice, setNotice] = useState<{ text: string; bad?: boolean } | null>(null);
  const [acting, setActing] = useState(false);
  const [moveOpen, setMoveOpen] = useState(false);
  const [statsOpen, setStatsOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [nby, setNBy] = useState<NBySettings | null>(null);
  const [tl, setTL] = useState<TLSettings | null>(null);
  const [uploads, setUploads] = useState<UploadJob[]>([]);
  const [jobs, setJobs] = useState<TransferJob[]>([]);
  const [dismissed, setDismissed] = useState<Set<string>>(() => loadSet(DISMISSED_KEY));
  // Trackers the user has unticked. Storing the hidden ones (rather than the
  // shown ones) means a tracker that appears later is shown, not silently
  // filtered out.
  const [hiddenTrackers, setHiddenTrackers] = useState<Set<string>>(() => loadSet(HIDDEN_TRACKERS_KEY));
  // Duplicate groups the user has seen and dismissed; the notice comes back
  // only for new ones.
  const [dismissedDups, setDismissedDups] = useState<Set<string>>(() => loadSet(DISMISSED_DUPLICATES_KEY));
  const lastClicked = useRef<string | null>(null);
  // One row per release seeded on several trackers, unless turned off.
  const [grouping, setGrouping] = useState(() => loadFlag(GROUP_RELEASES_KEY, true));
  const [columns, setColumns] = useState<ColumnPrefs>(loadColumnPrefs);
  // The torrent shown in the detail panel, and the server being cleaned up.
  const [detailKey, setDetailKey] = useState<string | null>(null);
  const [cleanUpServer, setCleanUpServer] = useState<string | null>(null);
  const [view, setView] = useState<View>(() => viewOf(window.location.hash));
  const [configRevision, setConfigRevision] = useState(0);
  useEffect(() => {
    const onHash = () => setView(viewOf(window.location.hash));
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);
  const openView = (v: Exclude<View, 'list'>) => {
    window.location.hash = VIEW_HASH[v];
  };
  const openSettings = () => openView('settings');
  const backToList = () => {
    if (window.location.hash) {
      // Back to the plain address, as a new step in the history.
      window.history.pushState(null, '', window.location.pathname + window.location.search);
    }
    setView('list');
  };
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  useEffect(() => saveColumnPrefs(columns), [columns]);

  const toggleGrouping = (on: boolean) => {
    setGrouping(on);
    saveFlag(GROUP_RELEASES_KEY, on);
  };
  const toggleExpanded = useCallback(
    (key: string) =>
      setExpanded((prev) => {
        const next = new Set(prev);
        if (next.has(key)) next.delete(key);
        else next.add(key);
        return next;
      }),
    [],
  );

  // --- data -----------------------------------------------------------

  const refresh = useCallback(async () => {
    try {
      setSnapshot(await api.torrents());
      setLoadError(null);
    } catch (e) {
      setLoadError((e as Error).message);
    }
  }, []);

  useEffect(() => {
    api.kinds().then(setKinds).catch(() => undefined);
  }, []);

  useEffect(() => {
    let timer: number | undefined;
    let stopped = false;
    const tick = async () => {
      if (!document.hidden) await refresh();
      if (!stopped) timer = window.setTimeout(tick, POLL_MS);
    };
    tick();
    const onVisible = () => {
      if (!document.hidden) refresh();
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [refresh]);

  // Moves: poll quickly while one is running, otherwise along with the list.
  const loadJobs = useCallback(async () => {
    try {
      setJobs(await api.transfers());
    } catch {
      // The banner for the main list already reports an unreachable server.
    }
  }, []);
  const anyRunning = jobs.some((j) => j.finishedAt === 0);
  useEffect(() => {
    loadJobs();
    const timer = window.setInterval(loadJobs, anyRunning ? TRANSFER_POLL_MS : POLL_MS * 4);
    return () => window.clearInterval(timer);
  }, [loadJobs, anyRunning]);
  // Show the result of a finished move in the list right away.
  const wasRunning = useRef(false);
  useEffect(() => {
    if (wasRunning.current && !anyRunning) refresh();
    wasRunning.current = anyRunning;
  }, [anyRunning, refresh]);

  // Uploads, polled the same way. Nothing to ask for until a site is set up.
  const loadUploads = useCallback(async () => {
    try {
      setUploads(await api.uploads());
    } catch {
      // As for moves.
    }
  }, []);
  useEffect(() => {
    api
      .nbySettings()
      .then(setNBy)
      .catch(() => undefined);
    api
      .tlSettings()
      .then(setTL)
      .catch(() => undefined);
  }, []);
  const anyUploading = uploads.some((j) => !j.finishedAt);
  const watchUploads = nby?.hasApiKey === true || tl?.hasPasskey === true || uploads.length > 0;
  useEffect(() => {
    if (!watchUploads) return;
    loadUploads();
    const timer = window.setInterval(loadUploads, anyUploading ? TRANSFER_POLL_MS : POLL_MS * 4);
    return () => window.clearInterval(timer);
  }, [loadUploads, anyUploading, watchUploads]);
  // The sites' torrents show up in the list when an upload finishes.
  const wasUploading = useRef(false);
  useEffect(() => {
    if (wasUploading.current && !anyUploading) refresh();
    wasUploading.current = anyUploading;
  }, [anyUploading, refresh]);
  const cancelUpload = (id: string) => {
    api
      .cancelUpload(id)
      .then(loadUploads)
      .catch((e) => setNotice({ text: (e as Error).message, bad: true }));
  };
  const dismissUpload = (id: string) => {
    setUploads((prev) => prev.filter((j) => j.id !== id));
    api.dismissUpload(id).catch(() => undefined);
  };
  const openUpload = () => {
    setUploadOpen(true);
    // The key may have been saved in another tab.
    api
      .nbySettings()
      .then(setNBy)
      .catch(() => undefined);
    api
      .tlSettings()
      .then(setTL)
      .catch(() => undefined);
  };
  const closeUpload = useCallback(() => setUploadOpen(false), []);

  const dismissJob = (id: string) =>
    setDismissed((prev) => {
      const next = new Set(prev).add(id);
      saveSet(DISMISSED_KEY, next, 50);
      return next;
    });

  const updateHiddenTrackers = (update: (prev: Set<string>) => Set<string>) =>
    setHiddenTrackers((prev) => {
      const next = update(prev);
      saveSet(HIDDEN_TRACKERS_KEY, next);
      return next;
    });
  const showDuplicates = () => {
    setStateFilter('duplicates');
    setInstanceFilter('all');
    setQuery('');
    setSort({ key: 'name', dir: 'asc' }); // keeps the copies of each torrent together
  };
  const dismissDuplicates = () =>
    setDismissedDups(() => {
      const next = new Set(dups.groups.keys());
      saveSet(DISMISSED_DUPLICATES_KEY, next);
      return next;
    });
  // Selects every copy outside the chosen client, for torrents that also
  // have a copy in it, so they can be removed in one go.
  const keepCopiesIn = (instanceId: string) => {
    const shownKeys = new Set(visible.map(torrentKey));
    const pick = new Set<string>();
    for (const list of dups.groups.values()) {
      if (!list.some((t) => t.instanceId === instanceId)) continue;
      for (const t of list) {
        const key = torrentKey(t);
        if (t.instanceId !== instanceId && shownKeys.has(key)) pick.add(key);
      }
    }
    setSelected(pick);
    const name = instanceById.get(instanceId)?.status.name ?? '';
    setNotice({
      text:
        pick.size === 0
          ? `Ingen kopier å velge utenfor ${name}.`
          : `Valgte ${count(pick.size)} ${pick.size === 1 ? 'kopi' : 'kopier'} utenfor ${name}. Trykk «Slett …» og velg «Fjern bare torrentene».`,
    });
  };
  const toggleTracker = (name: string) =>
    updateHiddenTrackers((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  const onlyTracker = (name: string) =>
    updateHiddenTrackers(() => new Set(torrents.map((t) => t.tracker).filter((t) => t !== name)));
  const showAllTrackers = () => updateHiddenTrackers(() => new Set());
  const visibleJobs = jobs.filter((j) => j.finishedAt === 0 || !dismissed.has(j.id));

  const cancelJob = async (id: string) => {
    try {
      await api.cancelTransfer(id);
      await loadJobs();
    } catch (e) {
      setNotice({ text: (e as Error).message, bad: true });
    }
  };

  useEffect(() => {
    if (!notice) return;
    const t = window.setTimeout(() => setNotice(null), notice.bad ? 9000 : 4000);
    return () => window.clearTimeout(t);
  }, [notice]);

  const instances = useMemo(() => snapshot?.instances ?? [], [snapshot]);
  const torrents = useMemo(() => snapshot?.torrents ?? [], [snapshot]);

  const instanceById = useMemo(() => {
    const map = new Map<string, { status: InstanceStatus; color: string }>();
    instances.forEach((status, i) => map.set(status.id, { status, color: `var(--inst-${i % INSTANCE_COLORS})` }));
    return map;
  }, [instances]);
  const colorOf = useCallback((id: string) => instanceById.get(id)?.color ?? 'var(--ink-soft)', [instanceById]);
  const instanceOf = useCallback((id: string) => instanceById.get(id)?.status, [instanceById]);

  const dups = useMemo(() => findDuplicates(torrents), [torrents]);
  const duplicateOf = useCallback(
    (t: Torrent) => {
      const info = dups.byKey.get(torrentKey(t));
      if (!info) return undefined;
      const names = info.otherInstanceIds.map((id) => instanceById.get(id)?.status.name ?? id);
      return { clients: info.clients, others: names.join(', ') };
    },
    [dups, instanceById],
  );
  const newDupGroups = [...dups.groups.keys()].filter((g) => !dismissedDups.has(g)).length;
  // Clients that hold a copy of some duplicated torrent.
  const dupClientIds = useMemo(() => {
    const ids = new Set<string>();
    for (const list of dups.groups.values()) for (const t of list) ids.add(t.instanceId);
    return instances.filter((i) => ids.has(i.id));
  }, [instances, dups]);

  // A filter pointing at a removed client would show an empty list forever.
  useEffect(() => {
    if (instanceFilter !== 'all' && snapshot && !instanceById.has(instanceFilter)) setInstanceFilter('all');
  }, [instanceFilter, instanceById, snapshot]);

  // --- filtering and sorting -------------------------------------------

  const inInstance = useMemo(
    () => (instanceFilter === 'all' ? torrents : torrents.filter((t) => t.instanceId === instanceFilter)),
    [torrents, instanceFilter],
  );

  // Tracker counts follow the client filter but not the tracker filter
  // itself, so an unticked tracker still shows how many torrents it has.
  const trackerCounts = useMemo((): TrackerCount[] => {
    const counts = new Map<string, number>();
    for (const t of inInstance) counts.set(t.tracker, (counts.get(t.tracker) ?? 0) + 1);
    // Keep an unticked tracker in the list, so it can be ticked again, as long
    // as some client still has it.
    const known = new Set(torrents.map((t) => t.tracker));
    for (const h of hiddenTrackers) if (known.has(h) && !counts.has(h)) counts.set(h, 0);
    return [...counts]
      .map(([name, n]) => ({ name, count: n }))
      .sort(
        (a, b) =>
          Number(a.name === '') - Number(b.name === '') || b.count - a.count || a.name.localeCompare(b.name),
      );
  }, [inInstance, torrents, hiddenTrackers]);

  const inTracker = useMemo(
    () => (hiddenTrackers.size === 0 ? inInstance : inInstance.filter((t) => !hiddenTrackers.has(t.tracker))),
    [inInstance, hiddenTrackers],
  );

  const stateCounts = useMemo(() => {
    const counts = {
      all: inTracker.length,
      active: 0,
      downloading: 0,
      seeding: 0,
      paused: 0,
      queued: 0,
      checking: 0,
      moving: 0,
      error: 0,
      unknown: 0,
      duplicates: 0,
      unregistered: 0,
      trackerError: 0,
    } satisfies Record<StateFilter, number>;
    for (const t of inTracker) {
      counts[t.state]++;
      if (t.trackerStatus === 'unregistered') counts.unregistered++;
      else if (t.trackerStatus === 'error') counts.trackerError++;
      if (t.downloadRate > 0 || t.uploadRate > 0) counts.active++;
      if (dups.byKey.has(torrentKey(t))) counts.duplicates++;
    }
    return counts;
  }, [inTracker, dups]);

  const compare = useMemo(() => {
    const dir = sort.dir === 'asc' ? 1 : -1;
    const collator = new Intl.Collator('nb', { numeric: true, sensitivity: 'base' });
    const value = (t: Torrent): string | number => {
      switch (sort.key) {
        case 'instance':
          // A release in several clients has no single client; it sorts last.
          return t.instanceId ? (instanceById.get(t.instanceId)?.status.name ?? '') : '\uffff';
        case 'eta':
          // Unknown and finished sort last when ascending.
          return t.eta < 0 ? Number.MAX_SAFE_INTEGER : t.eta;
        default:
          return t[sort.key];
      }
    };
    return (a: Torrent, b: Torrent) => {
      const va = value(a);
      const vb = value(b);
      const cmp =
        typeof va === 'string' || typeof vb === 'string'
          ? collator.compare(String(va), String(vb))
          : va - vb;
      return cmp !== 0 ? cmp * dir : collator.compare(a.name, b.name) || a.hash.localeCompare(b.hash);
    };
  }, [sort, instanceById]);

  const visible = useMemo(() => {
    const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
    const list = inTracker.filter((t) => {
      if (stateFilter === 'active') {
        if (t.downloadRate <= 0 && t.uploadRate <= 0) return false;
      } else if (stateFilter === 'duplicates') {
        if (!dups.byKey.has(torrentKey(t))) return false;
      } else if (stateFilter === 'unregistered') {
        if (t.trackerStatus !== 'unregistered') return false;
      } else if (stateFilter === 'trackerError') {
        if (t.trackerStatus !== 'error') return false;
      } else if (stateFilter !== 'all' && t.state !== stateFilter) {
        return false;
      }
      if (terms.length === 0) return true;
      const haystack = `${t.name} ${t.label} ${t.tags.join(' ')} ${t.tracker}`.toLowerCase();
      return terms.every((term) => haystack.includes(term));
    });
    return [...list].sort(compare);
  }, [inTracker, stateFilter, query, compare, dups]);

  const rows = useMemo(() => buildRows(visible, grouping, expanded, compare), [visible, grouping, expanded, compare]);
  // Torrents in the order the table shows them, for shift-click ranges. An
  // open release lists its members once, under the release.
  const displayKeys = useMemo(
    () => rows.flatMap((r) => (r.type === 'torrent' && r.child ? [] : rowKeys(r))),
    [rows],
  );

  const summary = useMemo(() => {
    let uploaded = 0;
    let downloaded = 0;
    for (const t of visible) {
      uploaded += t.uploaded;
      downloaded += t.downloaded;
    }
    return { uploaded, downloaded, filtered: visible.length !== torrents.length };
  }, [visible, torrents.length]);

  const onSort = (key: SortKey) =>
    setSort((s) =>
      s.key === key
        ? { key, dir: s.dir === 'asc' ? 'desc' : 'asc' }
        : { key, dir: TEXT_KEYS.includes(key) ? 'asc' : 'desc' },
    );

  // --- selection --------------------------------------------------------

  // A row stands for one torrent, or for every torrent of a release.
  const onToggle = useCallback(
    (rowKeyList: string[], range: boolean) => {
      const key = rowKeyList[0];
      setSelected((prev) => {
        const next = new Set(prev);
        const from = lastClicked.current ? displayKeys.indexOf(lastClicked.current) : -1;
        const to = displayKeys.indexOf(key);
        if (range && from >= 0 && to >= 0) {
          const [lo, hi] = from < to ? [from, to] : [to, from];
          for (let i = lo; i <= hi; i++) next.add(displayKeys[i]);
          for (const k of rowKeyList) next.add(k);
        } else if (rowKeyList.every((k) => next.has(k))) {
          for (const k of rowKeyList) next.delete(k);
        } else {
          for (const k of rowKeyList) next.add(k);
        }
        return next;
      });
      lastClicked.current = key;
    },
    [displayKeys],
  );

  const onToggleAll = () =>
    setSelected((prev) => {
      const keys = visible.map(torrentKey);
      const allSelected = keys.length > 0 && keys.every((k) => prev.has(k));
      const next = new Set(prev);
      for (const k of keys) {
        if (allSelected) next.delete(k);
        else next.add(k);
      }
      return next;
    });

  // Only torrents that still exist count as selected.
  const selectedTorrents = useMemo(() => torrents.filter((t) => selected.has(torrentKey(t))), [torrents, selected]);

  const act = async (action: 'pause' | 'resume') => {
    if (selectedTorrents.length === 0) return;
    setActing(true);
    try {
      const { failed } = await api.act(
        action,
        selectedTorrents.map((t) => ({ instanceId: t.instanceId, hash: t.hash })),
      );
      const failedNames = Object.keys(failed).map((id) => instanceById.get(id)?.status.name ?? id);
      if (failedNames.length > 0) {
        setNotice({ text: `Fikk ikke gjort det på ${failedNames.join(', ')}: ${Object.values(failed)[0]}`, bad: true });
      } else {
        const n = selectedTorrents.length;
        const noun = n === 1 ? 'torrent' : 'torrenter';
        setNotice({ text: action === 'pause' ? `Pauset ${n} ${noun}` : `Gjenopptok ${n} ${noun}` });
        setSelected(new Set());
      }
      await refresh();
    } catch (e) {
      setNotice({ text: (e as Error).message, bad: true });
    } finally {
      setActing(false);
    }
  };

  // --- clients ----------------------------------------------------------

  const closeDialog = useCallback(() => setDialog(null), []);
  const closeMove = useCallback(() => setMoveOpen(false), []);
  const closeStats = useCallback(() => setStatsOpen(false), []);
  const closeDelete = useCallback(() => setDeleteOpen(false), []);
  const closeDetails = useCallback(() => setDetailKey(null), []);
  const closeCleanUp = useCallback(() => setCleanUpServer(null), []);
  const openDetails = useCallback((t: Torrent) => setDetailKey(torrentKey(t)), []);
  // The panel follows the torrent through refreshes, and closes if it goes.
  const detailTorrent = detailKey ? torrents.find((t) => torrentKey(t) === detailKey) : undefined;

  const openEdit = async (id: string) => {
    try {
      const all = await api.instances();
      const existing = all.find((i) => i.id === id);
      if (existing) setDialog({ existing });
    } catch (e) {
      setNotice({ text: (e as Error).message, bad: true });
    }
  };

  const totalDown = instances.reduce((n, i) => n + i.downloadRate, 0);
  const totalUp = instances.reduce((n, i) => n + i.uploadRate, 0);
  const offline = instances.filter((i) => !i.online);
  const kindLabel = (kind: string) => kinds.find((k) => k.kind === kind)?.label ?? kind;
  const filtered = visible.length !== torrents.length;

  return (
    <div className="app">
      {view === 'search' ? (
        <SearchPage
          instances={instances}
          torrents={torrents}
          colorOf={colorOf}
          onBack={backToList}
          onOpenSettings={openSettings}
          onAdded={(text) => {
            setNotice({ text });
            refresh();
          }}
        />
      ) : view === 'settings' ? (
        <SettingsPage
          instances={instances}
          kinds={kinds}
          colorOf={colorOf}
          grouping={grouping}
          onGrouping={toggleGrouping}
          columns={columns}
          onColumns={setColumns}
          onAdd={() => setDialog({ existing: null })}
          onEdit={openEdit}
          onCleanUp={setCleanUpServer}
          onBack={backToList}
          revision={configRevision}
          onNBy={setNBy}
          onTL={setTL}
        />
      ) : (
      <>
      <Sidebar
        instances={instances}
        colorOf={colorOf}
        total={torrents.length}
        instanceFilter={instanceFilter}
        onInstanceFilter={setInstanceFilter}
        stateFilter={stateFilter}
        stateCounts={stateCounts}
        onStateFilter={setStateFilter}
        onOpenSettings={openSettings}
        onOpenSearch={() => openView('search')}
        trackers={trackerCounts}
        hiddenTrackers={hiddenTrackers}
        onToggleTracker={toggleTracker}
        onOnlyTracker={onlyTracker}
        onShowAllTrackers={showAllTrackers}
        summary={summary}
        onOpenStats={() => setStatsOpen(true)}
      />

      <main className="main">
        {updated && (
          <div className="banner banner-warn" role="status">
            <p>
              <strong>Stim er oppdatert.</strong> Last siden på nytt for å få den nye versjonen. Det som kjører, fortsetter
              på serveren.
            </p>
            <div className="banner-actions">
              <button type="button" className="btn btn-small" onClick={() => window.location.reload()}>
                Last siden på nytt
              </button>
            </div>
          </div>
        )}
        {loadError && (
          <p className="banner banner-bad" role="alert">
            Får ikke kontakt med Stim-serveren ({loadError}). Prøver igjen om noen sekunder.
          </p>
        )}
        {offline.map((inst) => (
          <p key={inst.id} className="banner banner-bad" role="alert">
            <strong>{inst.name}:</strong> {connectionProblem(inst.errorCode, kindLabel(inst.kind), inst.error)}
            {inst.errorCode === 'auth' && ' Stim venter med å prøve på nytt, så klienten ikke sperrer adressen.'}
            {inst.count > 0 && ' Listen viser det klienten sist rapporterte.'}{' '}
            <button type="button" className="link" onClick={() => openEdit(inst.id)}>
              Endre klienten
            </button>
            {inst.errorCode === 'auth' && (
              <>
                {' eller '}
                <button
                  type="button"
                  className="link"
                  onClick={() => api.retryInstance(inst.id).then(refresh).catch(() => undefined)}
                >
                  prøv igjen
                </button>
              </>
            )}
          </p>
        ))}

        {newDupGroups > 0 && stateFilter !== 'duplicates' && (
          <div className="banner banner-warn" role="status">
            <p>
              <strong>
                {dups.groups.size === 1
                  ? 'En torrent seedes fra flere klienter samtidig.'
                  : `${count(dups.groups.size)} torrenter seedes fra flere klienter samtidig.`}
              </strong>{' '}
              Samme torrent i to klienter melder seg på trackeren to ganger.
            </p>
            <div className="banner-actions">
              <button type="button" className="btn btn-small" onClick={showDuplicates}>
                Vis dem
              </button>
              <button type="button" className="btn btn-small btn-quiet" onClick={dismissDuplicates}>
                Skjul
              </button>
            </div>
          </div>
        )}

        <TransferPanel
          jobs={visibleJobs}
          instances={instances}
          colorOf={colorOf}
          onCancel={cancelJob}
          onDismiss={dismissJob}
        />

        <UploadPanel jobs={uploads} onCancel={cancelUpload} onDismiss={dismissUpload} />

        <div className="toolbar">
          <input
            type="search"
            className="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Søk i navn, etikett eller tracker"
            aria-label="Søk i torrenter"
          />
          <div className="toolbar-actions">
            <button
              type="button"
              className="btn"
              onClick={() => act('pause')}
              disabled={selectedTorrents.length === 0 || acting}
            >
              Pause
            </button>
            <button
              type="button"
              className="btn"
              onClick={() => act('resume')}
              disabled={selectedTorrents.length === 0 || acting}
            >
              Gjenoppta
            </button>
            <button
              type="button"
              className="btn"
              onClick={() => setMoveOpen(true)}
              disabled={selectedTorrents.length === 0 || instances.length < 2}
              title={instances.length < 2 ? 'Legg til en klient til for å kunne flytte' : undefined}
            >
              Flytt til …
            </button>
            <button
              type="button"
              className="btn"
              onClick={openUpload}
              disabled={selectedTorrents.length === 0}
              title="Last opp til NBy eller TorrentLeech"
            >
              Last opp …
            </button>
            <button
              type="button"
              className="btn"
              onClick={() => setDeleteOpen(true)}
              disabled={selectedTorrents.length === 0}
            >
              Slett …
            </button>
          </div>
          <p className="toolbar-count" aria-live="polite">
            {selectedTorrents.length > 0
              ? `${count(selectedTorrents.length)} valgt`
              : filtered
                ? `${count(visible.length)} av ${count(torrents.length)} torrenter`
                : `${count(torrents.length)} torrenter`}
          </p>
          <dl className="totals">
            <div className="total">
              <dt>
                <span aria-hidden="true">↓</span> Ned
              </dt>
              <dd>{rate(totalDown) || '0 B/s'}</dd>
            </div>
            <div className="total">
              <dt>
                <span aria-hidden="true">↑</span> Opp
              </dt>
              <dd>{rate(totalUp) || '0 B/s'}</dd>
            </div>
          </dl>
        </div>

        {stateFilter === 'duplicates' && dupClientIds.length > 0 && (
          <div className="dup-helper">
            <span>Behold kopien i:</span>
            {dupClientIds.map((inst) => (
              <button key={inst.id} type="button" className="btn btn-small" onClick={() => keepCopiesIn(inst.id)}>
                <span className="inst-dot" style={{ background: colorOf(inst.id) }} aria-hidden="true" />
                {inst.name}
              </button>
            ))}
            <span className="dup-helper-hint">
              Velger kopiene i de andre klientene, så du kan fjerne dem med «Slett …». Ligger kopiene i samme mappe, deler
              de filer: velg da «Fjern bare torrentene».
            </span>
          </div>
        )}

        {snapshot === null && !loadError ? (
          <p className="empty">Henter torrenter …</p>
        ) : instances.length === 0 ? (
          <div className="empty">
            <h1 className="empty-title">Ingen klienter ennå</h1>
            <p>Legg til en qBittorrent-, Deluge-, Transmission- eller rTorrent-instans, så samler Stim torrentene dine i
              én liste.</p>
            <button type="button" className="btn btn-primary" onClick={() => setDialog({ existing: null })}>
              Legg til klient
            </button>
          </div>
        ) : visible.length === 0 ? (
          <div className="empty">
            {torrents.length === 0 ? (
              <p>Klientene har ingen torrenter ennå.</p>
            ) : (
              <>
                <p>
                  {stateFilter === 'duplicates' && !query
                    ? 'Ingen torrenter seedes fra flere klienter.'
                    : 'Ingen torrenter passer med søket og filtrene.'}
                </p>
                <button
                  type="button"
                  className="btn"
                  onClick={() => {
                    setQuery('');
                    showAllTrackers();
                    setStateFilter('all');
                    setInstanceFilter('all');
                  }}
                >
                  Vis alle torrenter
                </button>
              </>
            )}
          </div>
        ) : (
          <TorrentTable
            torrents={visible}
            rows={rows}
            onExpand={toggleExpanded}
            onOpen={openDetails}
            instanceOf={instanceOf}
            colorOf={colorOf}
            selected={selected}
            onToggle={onToggle}
            onToggleAll={onToggleAll}
            sort={sort}
            onSort={onSort}
            duplicateOf={duplicateOf}
            columns={columns}
            onColumns={setColumns}
          />
        )}
      </main>
      </>
      )}

      {dialog && (
        <InstanceDialog
          kinds={kinds}
          existing={dialog.existing}
          onClose={closeDialog}
          onChanged={(text) => {
            setDialog(null);
            setNotice({ text });
            setConfigRevision((n) => n + 1);
            refresh();
          }}
        />
      )}

      {moveOpen && (
        <MoveDialog
          kinds={kinds}
          instances={instances}
          colorOf={colorOf}
          torrents={selectedTorrents}
          allTorrents={torrents}
          onClose={closeMove}
          onStarted={(job) => {
            setMoveOpen(false);
            setSelected(new Set());
            setJobs((prev) => [job, ...prev.filter((j) => j.id !== job.id)]);
          }}
          onEditInstance={(id) => {
            setMoveOpen(false);
            openEdit(id);
          }}
        />
      )}

      {uploadOpen && (
        <UploadDialog
          torrents={selectedTorrents}
          nby={nby}
          tl={tl}
          onClose={closeUpload}
          onOpenSettings={() => {
            setUploadOpen(false);
            openSettings();
          }}
          onStarted={(job) => {
            setUploadOpen(false);
            setSelected(new Set());
            setUploads((prev) => [job, ...prev.filter((j) => j.id !== job.id)]);
          }}
        />
      )}

      {detailTorrent && (
        <DetailsPanel
          torrent={detailTorrent}
          instance={instanceOf(detailTorrent.instanceId)}
          color={colorOf(detailTorrent.instanceId)}
          onClose={closeDetails}
        />
      )}

      {cleanUpServer && (
        <OrphansDialog
          server={cleanUpServer}
          onClose={closeCleanUp}
          onEditClients={() => {
            const inst = instances.find((i) => i.server === cleanUpServer);
            setCleanUpServer(null);
            if (inst) openEdit(inst.id);
          }}
        />
      )}

      {deleteOpen && (
        <DeleteDialog
          torrents={selectedTorrents}
          allTorrents={torrents}
          instances={instances}
          colorOf={colorOf}
          onClose={closeDelete}
          onDone={({ removed, deleteData, failed }) => {
            setDeleteOpen(false);
            const failedNames = Object.keys(failed).map((id) => instanceById.get(id)?.status.name ?? id);
            if (failedNames.length > 0) {
              setNotice({
                text: `Fikk ikke slettet på ${failedNames.join(', ')}: ${Object.values(failed)[0]}`,
                bad: true,
              });
            } else {
              const noun = removed === 1 ? 'torrent' : 'torrenter';
              setNotice({
                text: deleteData
                  ? `Slettet ${count(removed)} ${noun} og filene`
                  : `Fjernet ${count(removed)} ${noun}. Filene ligger igjen.`,
              });
            }
            setSelected(new Set());
            refresh();
          }}
        />
      )}

      {statsOpen && (
        <StatsDialog
          instances={instances}
          torrents={torrents}
          kinds={kinds}
          colorOf={colorOf}
          onClose={closeStats}
        />
      )}

      {notice && (
        <div className={`toast${notice.bad ? ' toast-bad' : ''}`} role="status">
          <span>{notice.text}</span>
          <button type="button" className="toast-close" onClick={() => setNotice(null)} aria-label="Lukk melding">
            ×
          </button>
        </div>
      )}
    </div>
  );
}
