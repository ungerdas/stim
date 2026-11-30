import { useEffect, useRef, useState } from 'react';
import { api } from '../api';
import type { NBySettings, Torrent, UploadChanges, UploadJob, UploadPreview } from '../types';
import { count } from '../format';
import { uploadProblem } from '../text';

interface Props {
  torrents: Torrent[];
  settings: NBySettings | null;
  onClose: () => void;
  onOpenSettings: () => void;
  onStarted: (job: UploadJob) => void;
}

const TYPES: Record<number, string> = { 1: 'Full Disc', 2: 'Remux', 3: 'Encode', 4: 'WEB-DL', 5: 'WEBRip', 6: 'HDTV', 15: 'Annet' };
const RESOLUTIONS: Record<number, string> = {
  1: '4320p', 2: '2160p', 3: '1080p', 4: '1080i', 5: '720p', 6: '576p', 7: '576i', 8: '480p', 9: '480i', 10: 'Annen',
};
const pad = (n: number) => String(n).padStart(2, '0');

/** "TV · S01E03 · WEB-DL · 1080p" */
function summary(p: UploadPreview): string {
  const d = p.description;
  const parts = [d.categoryId === 2 ? 'TV' : 'Film'];
  if (d.categoryId === 2 && d.season !== undefined) {
    if (d.season === 0) parts.push('alle sesonger');
    else if (!d.episode) parts.push(`S${pad(d.season)}, hele sesongen`);
    else parts.push(`S${pad(d.season)}E${pad(d.episode)}`);
  }
  parts.push(TYPES[d.typeId] ?? `type ${d.typeId}`, RESOLUTIONS[d.resolutionId] ?? '');
  return parts.filter(Boolean).join(' · ');
}

/** Problems that keep a torrent from being uploaded at all. A missing TMDB ID can be typed in. */
const blocking = (p: UploadPreview) => p.problem !== undefined && p.problem !== 'no-tmdb';

export function UploadDialog({ torrents, settings, onClose, onOpenSettings, onStarted }: Props) {
  // The list is refreshed every few seconds; look at the torrents that were
  // selected when the dialog opened, once.
  const [refs] = useState(() => torrents.map((t) => ({ instanceId: t.instanceId, hash: t.hash })));
  const [subtitle] = useState(() => (torrents.length === 1 ? torrents[0].name : `${count(torrents.length)} torrenter`));
  const configured = settings?.hasApiKey === true;
  const ref = useRef<HTMLDivElement>(null);
  const [previews, setPreviews] = useState<UploadPreview[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [names, setNames] = useState<Record<string, string>>({});
  const [tmdbs, setTmdbs] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  const keyOf = (p: { instanceId: string; hash: string }) => `${p.instanceId}:${p.hash}`;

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
      .previewNBy(refs)
      .then((list) => {
        if (stale) return;
        setPreviews(list);
        // Ticked: what can go, and isn't on NBy under the same name already.
        setPicked(new Set(list.filter((p) => !blocking(p) && p.problem !== 'no-tmdb' && !p.existing?.same).map(keyOf)));
        setNames(Object.fromEntries(list.map((p) => [keyOf(p), p.description.name])));
      })
      .catch((e) => !stale && setError((e as Error).message));
    return () => {
      stale = true;
    };
  }, [refs, configured]);

  const tmdbOf = (p: UploadPreview) => {
    const typed = (tmdbs[keyOf(p)] ?? '').trim().replace(/^.*\/(tv|movie)\//, '').replace(/\D.*$/, '');
    return typed ? Number(typed) : p.description.tmdb;
  };
  const ready = (p: UploadPreview) => !blocking(p) && tmdbOf(p) > 0 && (names[keyOf(p)] ?? '').trim() !== '';

  const chosen = (previews ?? []).filter((p) => picked.has(keyOf(p)) && ready(p));

  const toggle = (key: string, on: boolean) =>
    setPicked((prev) => {
      const next = new Set(prev);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });

  const start = async () => {
    setBusy(true);
    setError(null);
    try {
      const job = await api.startUpload(
        chosen.map((p) => {
          const changes: UploadChanges = {};
          const name = (names[keyOf(p)] ?? '').trim();
          if (name && name !== p.description.name) changes.name = name;
          if (tmdbOf(p) !== p.description.tmdb) changes.tmdb = tmdbOf(p);
          return { instanceId: p.instanceId, hash: p.hash, changes };
        }),
      );
      onStarted(job);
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
              Last opp til NBy
            </h2>
            <p className="hint">
              {subtitle}
            </p>
          </div>

          {!configured && (
            <p>
              Stim trenger en API-nøkkel fra NBy for å laste opp. Legg den inn under Innstillinger, i delen Opplasting
              til NBy.
            </p>
          )}

          {configured && !previews && !error && <p className="hint">Leser NFO-ene og ser etter dem på NBy …</p>}

          {previews && (
            <ul className="upload-list">
              {previews.map((p) => {
                const key = keyOf(p);
                const block = blocking(p);
                return (
                  <li key={key} className={`upload-row${block ? ' is-blocked' : ''}`}>
                    <input
                      type="checkbox"
                      className="upload-check"
                      checked={picked.has(key) && ready(p)}
                      disabled={!ready(p)}
                      onChange={(e) => toggle(key, e.target.checked)}
                      aria-label={`Last opp ${p.source}`}
                    />
                    <div className="upload-main">
                      {block ? (
                        <p className="upload-name">{p.source || p.hash}</p>
                      ) : (
                        <input
                          type="text"
                          className="upload-name-input"
                          value={names[key] ?? ''}
                          onChange={(e) => setNames((prev) => ({ ...prev, [key]: e.target.value }))}
                          aria-label="Navn på NBy"
                          spellCheck={false}
                        />
                      )}
                      {!block && (
                        <p className="upload-meta">
                          {summary(p)}
                          {p.description.tmdb > 0 && ` · TMDB ${p.description.tmdb}`}
                          {p.nfo ? ` · ${p.nfo}` : ' · uten NFO'}
                          {p.client && ` · fra ${p.client}`}
                        </p>
                      )}
                      {p.problem === 'no-tmdb' && (
                        <label className="upload-tmdb">
                          <span>{uploadProblem(p.problem, p.detail)} TMDB-ID:</span>
                          <input
                            type="text"
                            inputMode="numeric"
                            value={tmdbs[key] ?? ''}
                            onChange={(e) => {
                              setTmdbs((prev) => ({ ...prev, [key]: e.target.value }));
                              toggle(key, true);
                            }}
                            placeholder="f.eks. 331766 eller lenken"
                          />
                        </label>
                      )}
                      {block && <p className="upload-problem">{uploadProblem(p.problem, p.detail, p.client)}</p>}
                      {p.existing?.same && <p className="upload-problem">Ligger allerede på NBy med samme navn.</p>}
                      {p.existing?.similar && p.existing.similar.length > 0 && (
                        <p className="upload-similar" title={p.existing.similar.join('\n')}>
                          NBy har også: {p.existing.similar.slice(0, 3).join(', ')}
                          {p.existing.similar.length > 3 && ` og ${count(p.existing.similar.length - 3)} til`}
                        </p>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}

          {configured && (
            <p className="hint">
              Stim lager MediaInfo av videofilen (første episode i en sesongpakke) og sender med NFO-en når det finnes
              en, slik devine gjør.
              Opplastingen er {settings?.anonymous ? 'anonym' : 'med brukernavnet ditt'}. Etterpå legges NBy-torrenten
              til i samme klient, på de samme filene, og seeder med en gang uten å sjekke dem på nytt.
            </p>
          )}
          {error && <p className="status-bad">{error}</p>}
          <div className="dialog-actions">
            <button type="button" className="btn" onClick={onClose}>
              Avbryt
            </button>
            {configured ? (
              <button type="button" className="btn btn-primary" onClick={start} disabled={busy || chosen.length === 0}>
                {chosen.length <= 1 ? 'Last opp' : `Last opp ${count(chosen.length)}`}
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
