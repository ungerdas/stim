import { useEffect, useRef, useState } from 'react';
import { api } from '../api';
import type {
  NBySettings,
  TLSettings,
  Torrent,
  UploadJob,
  UploadPreview,
  UploadRequestItem,
  UploadSite,
} from '../types';
import { count } from '../format';
import { releaseGroups } from '../releases';
import { siteName, uploadProblem } from '../text';

interface Props {
  torrents: Torrent[];
  nby: NBySettings | null;
  tl: TLSettings | null;
  onClose: () => void;
  onOpenSettings: () => void;
  onStarted: (job: UploadJob) => void;
}

const TYPES: Record<number, string> = { 1: 'Full Disc', 2: 'Remux', 3: 'Encode', 4: 'WEB-DL', 5: 'WEBRip', 6: 'HDTV', 15: 'Annet' };
const RESOLUTIONS: Record<number, string> = {
  1: '4320p', 2: '2160p', 3: '1080p', 4: '1080i', 5: '720p', 6: '576p', 7: '576i', 8: '480p', 9: '480i', 10: 'Annen',
};
/** TorrentLeech's categories, as on the site (internal/tl). */
const TL_CATEGORIES: [number, string][] = [
  [47, 'Movies: 4K'],
  [13, 'Movies: Bluray'],
  [14, 'Movies: BlurayRip'],
  [37, 'Movies: WEBRip'],
  [43, 'Movies: HDRip'],
  [12, 'Movies: DVD-R'],
  [11, 'Movies: DVDRip/DVDScreener'],
  [29, 'Movies: Documentary'],
  [36, 'Movies: Foreign'],
  [8, 'Movies: Cam'],
  [9, 'Movies: TS/TC'],
  [32, 'TV: Episodes HD'],
  [26, 'TV: Episodes'],
  [27, 'TV: Boxsets'],
  [44, 'TV: Foreign'],
  [34, 'Anime'],
];
const SITES: UploadSite[] = ['nby', 'tl'];
const SITES_KEY = 'stim.upload.sites';
const pad = (n: number) => String(n).padStart(2, '0');

/** "TV · S01E03 · WEB-DL · 1080p · TMDB 123" */
function nbySummary(d: NonNullable<UploadPreview['nby']>['description']): string {
  const parts = [d.categoryId === 2 ? 'TV' : 'Film'];
  if (d.categoryId === 2 && d.season !== undefined) {
    if (d.season === 0) parts.push('alle sesonger');
    else if (!d.episode) parts.push(`S${pad(d.season)}, hele sesongen`);
    else parts.push(`S${pad(d.season)}E${pad(d.episode)}`);
  }
  parts.push(TYPES[d.typeId] ?? `type ${d.typeId}`, RESOLUTIONS[d.resolutionId] ?? '');
  if (d.tmdb > 0) parts.push(`TMDB ${d.tmdb}`);
  return parts.filter(Boolean).join(' · ');
}

const keyOf = (p: { instanceId: string; hash: string }) => `${p.instanceId}:${p.hash}`;

const fromNBy = (tracker: string) => /nordicbytes/i.test(tracker);
const fromTL = (tracker: string) => /torrentleech|tleechreload/i.test(tracker);

/**
 * One release, seeded as one or more torrents (cross-seeds on several
 * trackers, copies in several clients). It is uploaded once, from base: a
 * torrent from neither site when there is one.
 */
interface Group {
  base: Torrent;
  members: Torrent[];
  trackers: string[];
  /** Seeded from NBy or TorrentLeech already: it is on that site. */
  on: Record<UploadSite, boolean>;
}

function groupsOf(torrents: Torrent[]): Group[] {
  return releaseGroups(torrents).map((members) => ({
    base: members.find((t) => !fromNBy(t.tracker) && !fromTL(t.tracker)) ?? members[0],
    members,
    trackers: [...new Set(members.map((t) => t.tracker).filter(Boolean))],
    on: { nby: members.some((t) => fromNBy(t.tracker)), tl: members.some((t) => fromTL(t.tracker)) },
  }));
}
const lineOf = (key: string, site: UploadSite) => `${key}|${site}`;

/** The sites picked last time, of those set up; all of them the first time. */
function initialSites(on: Record<UploadSite, boolean>): Set<UploadSite> {
  let saved: UploadSite[] = [];
  try {
    saved = JSON.parse(localStorage.getItem(SITES_KEY) ?? '[]');
  } catch {
    // Not available here.
  }
  const picked = SITES.filter((s) => on[s] && saved.includes(s));
  return new Set(picked.length > 0 ? picked : SITES.filter((s) => on[s]));
}

export function UploadDialog({ torrents, nby, tl, onClose, onOpenSettings, onStarted }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  // The list is refreshed every few seconds; look at the torrents that were
  // selected when the dialog opened, once.
  // Several torrents of one release are one upload.
  const [groups] = useState(() => groupsOf(torrents));
  const [refs] = useState(() => groups.map((g) => ({ instanceId: g.base.instanceId, hash: g.base.hash })));
  const groupOf = new Map(groups.map((g) => [keyOf(g.base), g]));
  const [subtitle] = useState(() => {
    const what = groups.length === 1 ? groups[0].base.name : `${count(groups.length)} utgivelser`;
    return torrents.length > groups.length ? `${what} (${count(torrents.length)} torrenter)` : what;
  });
  const on: Record<UploadSite, boolean> = { nby: nby?.hasApiKey === true, tl: tl?.hasPasskey === true };
  const configured = on.nby || on.tl;
  const [sites, setSites] = useState<Set<UploadSite>>(() => initialSites(on));
  const [previews, setPreviews] = useState<UploadPreview[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [names, setNames] = useState<Record<string, string>>({});
  const [tmdbs, setTmdbs] = useState<Record<string, string>>({});
  const [tlCats, setTlCats] = useState<Record<string, number>>({});
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as Node | null;
      const aimedHere = target === document.body || (target !== null && ref.current?.contains(target));
      if (e.key === 'Escape' && e.isTrusted && !e.defaultPrevented && aimedHere) onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose]);

  useEffect(() => {
    if (!configured) return;
    let stale = false;
    api
      .previewUpload(refs)
      .then((list) => {
        if (stale) return;
        setPreviews(list);
        const lines = new Set<string>();
        // Ticked: what can go as it is, and isn't on the site already.
        for (const p of list) {
          const on = groupOf.get(keyOf(p))?.on;
          if (p.problem) continue;
          if (p.nby && !p.nby.problem && !p.nby.existing?.same && !on?.nby) lines.add(lineOf(keyOf(p), 'nby'));
          if (p.tl && !p.tl.problem && !on?.tl) lines.add(lineOf(keyOf(p), 'tl'));
        }
        setPicked(lines);
        setNames(Object.fromEntries(list.filter((p) => p.nby).map((p) => [keyOf(p), p.nby!.description.name])));
        setTlCats(Object.fromEntries(list.filter((p) => p.tl).map((p) => [keyOf(p), p.tl!.category])));
      })
      .catch((e) => !stale && setError((e as Error).message));
    return () => {
      stale = true;
    };
  }, [refs, configured]);

  const tmdbOf = (p: UploadPreview) => {
    const typed = (tmdbs[keyOf(p)] ?? '').trim().replace(/^.*\/(tv|movie)\//, '').replace(/\D.*$/, '');
    return typed ? Number(typed) : (p.nby?.description.tmdb ?? 0);
  };
  /** Whether a torrent can go to a site as things stand. */
  const ready = (p: UploadPreview, site: UploadSite): boolean => {
    if (p.problem || !sites.has(site) || groupOf.get(keyOf(p))?.on[site]) return false;
    if (site === 'tl') return !!p.tl && !p.tl.problem;
    if (!p.nby || (p.nby.problem && p.nby.problem !== 'no-tmdb')) return false;
    return tmdbOf(p) > 0 && (names[keyOf(p)] ?? '').trim() !== '';
  };
  const going = (p: UploadPreview, site: UploadSite) => picked.has(lineOf(keyOf(p), site)) && ready(p, site);

  const list = previews ?? [];
  const perSite = SITES.map((s) => [s, list.filter((p) => going(p, s)).length] as const).filter(([, n]) => n > 0);
  const total = perSite.reduce((n, [, k]) => n + k, 0);

  const toggleLine = (line: string, value: boolean) =>
    setPicked((prev) => {
      const next = new Set(prev);
      if (value) next.add(line);
      else next.delete(line);
      return next;
    });
  const toggleSite = (site: UploadSite, value: boolean) =>
    setSites((prev) => {
      const next = new Set(prev);
      if (value) next.add(site);
      else next.delete(site);
      try {
        localStorage.setItem(SITES_KEY, JSON.stringify([...next]));
      } catch {
        // Remembering is a nicety.
      }
      return next;
    });

  const start = async () => {
    setBusy(true);
    setError(null);
    try {
      const items: UploadRequestItem[] = [];
      for (const p of list) {
        const want = SITES.filter((s) => going(p, s));
        if (want.length === 0) continue;
        const key = keyOf(p);
        const item: UploadRequestItem = { instanceId: p.instanceId, hash: p.hash, sites: want, changes: {} };
        if (want.includes('nby') && p.nby) {
          const name = (names[key] ?? '').trim();
          if (name && name !== p.nby.description.name) item.changes.name = name;
          if (tmdbOf(p) !== p.nby.description.tmdb) item.changes.tmdb = tmdbOf(p);
        }
        if (want.includes('tl') && p.tl && tlCats[key] !== p.tl.category) item.tlCategory = tlCats[key];
        items.push(item);
      }
      onStarted(await api.startUpload(items));
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  };

  return (
    <div className="modal-layer">
      <div ref={ref} className="dialog dialog-wide" role="dialog" aria-modal="true" aria-labelledby="upload-title">
        <div className="dialog-body">
          <div>
            <h2 className="dialog-title" id="upload-title">
              Last opp
            </h2>
            <p className="hint">{subtitle}</p>
          </div>

          {!configured && (
            <p>
              Stim trenger en API-nøkkel fra NBy eller passkeyen fra TorrentLeech for å laste opp. Legg dem inn under
              Innstillinger.
            </p>
          )}

          {configured && (
            <fieldset className="upload-sites">
              <legend className="field-label">Til</legend>
              {SITES.map((s) => (
                <label
                  key={s}
                  className="check"
                  title={on[s] ? undefined : 'Ikke satt opp ennå: legg inn nøkkelen under Innstillinger'}
                >
                  <input
                    type="checkbox"
                    checked={on[s] && sites.has(s)}
                    disabled={!on[s] || busy}
                    onChange={(e) => toggleSite(s, e.target.checked)}
                  />
                  <span>
                    {siteName[s]}
                    {!on[s] && <span className="hint"> (ikke satt opp)</span>}
                  </span>
                </label>
              ))}
            </fieldset>
          )}

          {configured && !previews && !error && <p className="hint">Leser NFO-ene og lager MediaInfo …</p>}

          {previews && (
            <ul className="upload-list">
              {previews.map((p) => {
                const key = keyOf(p);
                const g = groupOf.get(key);
                const already = (site: UploadSite) => (
                  <p className="upload-meta upload-line">Ligger allerede på {siteName[site]}: du seeder den derfra.</p>
                );
                return (
                  <li key={key} className={`upload-row${p.problem ? ' is-blocked' : ''}`}>
                    <p className="upload-source" title={p.source}>
                      {p.source || p.hash}
                    </p>
                    <p className="upload-meta">
                      {p.client && `fra ${p.client}`}
                      {g && g.members.length > 1 && ` · ${count(g.members.length)} torrenter (${g.trackers.join(', ')})`}
                      {!p.problem && (p.nfo ? ` · ${p.nfo}` : ' · uten NFO')}
                    </p>
                    {p.problem && <p className="upload-problem">{uploadProblem(p.problem, p.detail, p.client)}</p>}

                    {!p.problem && sites.has('nby') && p.nby && (
                      <div className="upload-site">
                        <input
                          type="checkbox"
                          className="upload-check"
                          checked={going(p, 'nby')}
                          disabled={!ready(p, 'nby')}
                          onChange={(e) => toggleLine(lineOf(key, 'nby'), e.target.checked)}
                          aria-label={`Last opp ${p.source} til NBy`}
                        />
                        <span className="upload-site-name">NBy</span>
                        <div className="upload-main">
                          {g?.on.nby ? (
                            already('nby')
                          ) : p.nby.problem && p.nby.problem !== 'no-tmdb' ? (
                            <p className="upload-problem">
                              {uploadProblem(p.nby.problem, p.nby.detail, p.client, 'nby')}
                            </p>
                          ) : (
                            <>
                              <input
                                type="text"
                                className="upload-name-input"
                                value={names[key] ?? ''}
                                onChange={(e) => setNames((prev) => ({ ...prev, [key]: e.target.value }))}
                                aria-label="Navn på NBy"
                                spellCheck={false}
                              />
                              <p className="upload-meta">{nbySummary(p.nby.description)}</p>
                            </>
                          )}
                          {p.nby.problem === 'no-tmdb' && !g?.on.nby && (
                            <label className="upload-tmdb">
                              <span>{uploadProblem(p.nby.problem, p.nby.detail)} TMDB-ID:</span>
                              <input
                                type="text"
                                inputMode="numeric"
                                value={tmdbs[key] ?? ''}
                                onChange={(e) => {
                                  setTmdbs((prev) => ({ ...prev, [key]: e.target.value }));
                                  toggleLine(lineOf(key, 'nby'), true);
                                }}
                                placeholder="f.eks. 331766 eller lenken"
                              />
                            </label>
                          )}
                          {p.nby.existing?.same && !g?.on.nby && (
                            <p className="upload-problem">Ligger allerede på NBy med samme navn.</p>
                          )}
                          {!g?.on.nby && p.nby.existing?.similar && p.nby.existing.similar.length > 0 && (
                            <p className="upload-similar" title={p.nby.existing.similar.join('\n')}>
                              NBy har også: {p.nby.existing.similar.slice(0, 3).join(', ')}
                              {p.nby.existing.similar.length > 3 && ` og ${count(p.nby.existing.similar.length - 3)} til`}
                            </p>
                          )}
                        </div>
                      </div>
                    )}

                    {!p.problem && sites.has('tl') && p.tl && (
                      <div className="upload-site">
                        <input
                          type="checkbox"
                          className="upload-check"
                          checked={going(p, 'tl')}
                          disabled={!ready(p, 'tl')}
                          onChange={(e) => toggleLine(lineOf(key, 'tl'), e.target.checked)}
                          aria-label={`Last opp ${p.source} til TorrentLeech`}
                        />
                        <span className="upload-site-name">TL</span>
                        <div className="upload-main">
                          {g?.on.tl ? (
                            already('tl')
                          ) : p.tl.problem ? (
                            <p className="upload-problem">{uploadProblem(p.tl.problem, p.tl.detail, p.client, 'tl')}</p>
                          ) : (
                            <div className="upload-tl">
                              <select
                                value={tlCats[key] ?? p.tl.category}
                                onChange={(e) => setTlCats((prev) => ({ ...prev, [key]: Number(e.target.value) }))}
                                aria-label="Kategori på TorrentLeech"
                              >
                                {TL_CATEGORIES.map(([id, label]) => (
                                  <option key={id} value={id}>
                                    {label}
                                  </option>
                                ))}
                              </select>
                              {p.tl.imdb && <span className="upload-meta">IMDb {p.tl.imdb}</span>}
                            </div>
                          )}
                        </div>
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          )}

          {configured && (
            <p className="hint">
              Stim leser NFO-en og lager MediaInfo av videofilen (første episode i en sesongpakke) én gang for begge
              sidene, slik devine gjør. NBy får NFO og MediaInfo{nby?.anonymous ? ', anonymt' : ''}. TorrentLeech får
              NFO-en, eller MediaInfo når utgivelsen ikke har noen. Etterpå legges torrenten fra hver side til i samme
              klient, på de samme filene, og seeder med en gang.
            </p>
          )}
          {error && <p className="status-bad">{error}</p>}
          <div className="dialog-actions">
            {perSite.length > 0 && (
              <span className="upload-count">
                {perSite.map(([s, n]) => `${count(n)} til ${siteName[s]}`).join(' og ')}
              </span>
            )}
            <span className="dialog-spacer" />
            <button type="button" className="btn" onClick={onClose}>
              Avbryt
            </button>
            {configured ? (
              <button type="button" className="btn btn-primary" onClick={start} disabled={busy || total === 0}>
                Last opp
              </button>
            ) : (
              <button type="button" className="btn btn-primary" onClick={onOpenSettings}>
                Åpne innstillinger
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
