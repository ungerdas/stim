import { useState } from 'react';
import type { UploadItem, UploadJob } from '../types';
import { count, percent } from '../format';
import { followNote, siteName, uploadProblem, uploadStateLabel } from '../text';

interface Props {
  jobs: UploadJob[];
  onCancel: (id: string) => void;
  onDismiss: (id: string) => void;
}

/** How far an item has come, 0..1: the check of the files is the long part. */
function itemProgress(it: UploadItem): number {
  switch (it.state) {
    case 'done':
    case 'failed':
    case 'cancelled':
      return 1;
    case 'reading':
      return 0.05;
    case 'mediainfo':
      return 0.15;
    case 'uploading':
      return 0.3;
    case 'fetching':
      return 0.4;
    case 'checking':
      return 0.4 + 0.6 * it.progress;
    default:
      return 0;
  }
}

/** "Til NBy og TorrentLeech" */
function jobSites(job: UploadJob): string {
  const used = new Set(job.items.map((i) => i.site ?? 'nby'));
  const sites = (['nby', 'tl'] as const).filter((s) => used.has(s));
  return `Til ${sites.map((s) => siteName[s]).join(' og ')}`;
}

/** Uploads, shown above the list like moves. */
export function UploadPanel({ jobs, onCancel, onDismiss }: Props) {
  if (jobs.length === 0) return null;
  return (
    <section className="transfers" aria-label="Opplasting til NBy">
      {jobs.map((job) => (
        <UploadRow key={job.id} job={job} onCancel={onCancel} onDismiss={onDismiss} />
      ))}
    </section>
  );
}

function UploadRow({ job, onCancel, onDismiss }: { job: UploadJob } & Omit<Props, 'jobs'>) {
  const running = !job.finishedAt;
  const [open, setOpen] = useState(running);
  const total = job.items.length;
  const done = job.items.filter((i) => i.state === 'done').length;
  const failed = job.items.filter((i) => i.state === 'failed').length;
  const cancelled = job.items.filter((i) => i.state === 'cancelled').length;
  const current = job.items.find((i) => !['queued', 'done', 'failed', 'cancelled'].includes(i.state));
  const progress = job.items.reduce((n, i) => n + itemProgress(i), 0) / total;

  const summary = running
    ? job.cancelling
      ? 'Avbryter etter opplastingen som er i gang …'
      : `Laster opp ${count(Math.min(total, done + failed + 1))} av ${count(total)}`
    : `Lastet opp ${count(done)} av ${count(total)}`;
  const extras = [failed > 0 && `${count(failed)} feilet`, cancelled > 0 && `${count(cancelled)} avbrutt`].filter(Boolean);

  return (
    <div className={`transfer${failed > 0 ? ' has-failures' : ''}`}>
      <div className="transfer-head">
        <span className="upload-mark" aria-hidden="true">
          ↑
        </span>
        <p className="transfer-summary">
          <strong>{jobSites(job)}:</strong> {summary}
          {extras.length > 0 && <span className="transfer-bad">, {extras.join(', ')}</span>}
          {running && current && !job.cancelling && (
            <span className="transfer-current">
              {' '}
              ({current.state === 'checking' && current.progress > 0 && current.progress < 1
                ? `sjekker filene ${percent(current.progress)}`
                : (uploadStateLabel[current.state] ?? current.state).toLowerCase()}
              )
            </span>
          )}
        </p>
        <span className="bar transfer-bar" aria-hidden="true">
          <span className="bar-fill" style={{ width: `${Math.round(progress * 100)}%` }} />
        </span>
        <button type="button" className="btn btn-small" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
          {open ? 'Skjul' : 'Detaljer'}
        </button>
        {running ? (
          <button type="button" className="btn btn-small" onClick={() => onCancel(job.id)} disabled={job.cancelling}>
            Avbryt
          </button>
        ) : (
          <button type="button" className="btn btn-small" onClick={() => onDismiss(job.id)}>
            Lukk
          </button>
        )}
      </div>
      {open && (
        <ul className="transfer-items">
          {job.items.map((it) => (
            <li key={`${it.instanceId}:${it.hash}:${it.site}`} className={`transfer-item state-${it.state}`}>
              <span className="transfer-item-name" title={it.name || it.source}>
                {it.name || it.source}
              </span>
              <span className="transfer-item-from">
                {siteName[it.site ?? 'nby']}, fra {it.client}
              </span>
              <span className="transfer-item-state">
                {it.state === 'checking' && it.progress > 0 && it.progress < 1
                  ? `Sjekker filene ${percent(it.progress)}`
                  : it.page && it.state !== 'failed'
                    ? (
                        <a href={it.page} target="_blank" rel="noreferrer">
                          {uploadStateLabel[it.state] ?? it.state}
                        </a>
                      )
                    : (uploadStateLabel[it.state] ?? it.state)}
              </span>
              {it.state === 'failed' && (
                <span className="transfer-item-problem" title={it.error}>
                  {uploadProblem(it.code, it.error, it.client, it.site)}
                </span>
              )}
              {it.follow && (
                <span
                  className={`transfer-item-note${it.follow === 'gave-up' ? ' is-bad' : ''}`}
                  title={
                    it.follow === 'waiting'
                      ? 'TorrentLeech kjenner ikke en ny torrent de første minuttene. Stim ber klienten spørre trackeren på nytt hvert minutt i opptil 20 minutter, slik devine gjør.'
                      : undefined
                  }
                >
                  {followNote(it.follow, it.followDetail)}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
