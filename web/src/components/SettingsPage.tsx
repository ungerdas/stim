import { useEffect, useState } from 'react';
import { api } from '../api';
import type { InstanceConfig, InstanceStatus, KindInfo, NBySettings, TLSettings } from '../types';
import { bytes, count } from '../format';
import { instanceProblemShort } from '../text';
import { DEFAULT_PREFS, type ColumnPrefs } from '../columns';
import { ColumnChoices, isDefaultLayout } from './ColumnMenu';

interface Props {
  instances: InstanceStatus[];
  kinds: KindInfo[];
  colorOf: (instanceId: string) => string;
  grouping: boolean;
  onGrouping: (on: boolean) => void;
  columns: ColumnPrefs;
  onColumns: (prefs: ColumnPrefs) => void;
  onAdd: () => void;
  onEdit: (id: string) => void;
  onCleanUp: (server: string) => void;
  onBack: () => void;
  /** Bumped when a client is saved, so the SSH details are read again. */
  revision: number;
  /** Called when the NBy settings change, so the upload button follows. */
  onNBy: (s: NBySettings) => void;
  /** Called when the TorrentLeech settings change. */
  onTL: (s: TLSettings) => void;
}

const buildStamp = new Intl.DateTimeFormat('nb-NO', {
  day: 'numeric',
  month: 'long',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
}).format(new Date(__BUILD_TIME__));

/** Setup that is not needed day to day: clients, servers, display, version. */
export function SettingsPage(props: Props) {
  const { instances, kinds, colorOf } = props;
  const [configs, setConfigs] = useState<InstanceConfig[] | null>(null);

  useEffect(() => {
    api
      .instances()
      .then(setConfigs)
      .catch(() => setConfigs([]));
  }, [props.revision, instances.length]);

  const kindOf = (kind: string) => kinds.find((k) => k.kind === kind);
  const configOf = (id: string) => configs?.find((c) => c.id === id);

  const sshText = (inst: InstanceStatus): { text: string; warn: boolean } => {
    const cfg = configOf(inst.id);
    const needed = kindOf(inst.kind)?.ssh === 'required';
    if (!cfg) return { text: '', warn: false };
    if (cfg.sshReady) return { text: 'SSH klar', warn: false };
    if (cfg.sshHost) return { text: 'SSH ikke testet', warn: true };
    return { text: needed ? 'Uten SSH, trengs for å flytte herfra' : 'Uten SSH', warn: needed };
  };

  const servers = [...new Set(instances.map((i) => i.server).filter(Boolean))].sort().map((name) => {
    const here = instances.filter((i) => i.server === name);
    // As shown: two clients on the same disk report a few bytes apart.
    const free = [...new Set(here.map((i) => i.freeSpace).filter((n) => n >= 0).sort((a, b) => a - b).map(bytes))];
    const sshReady = here.some((i) => configOf(i.id)?.sshReady);
    return { name, here, free, sshReady };
  });

  return (
    <div className="settings">
      <header className="settings-head">
        <button type="button" className="link settings-back" onClick={props.onBack}>
          Tilbake til torrentene
        </button>
        <h1 className="settings-title">Innstillinger</h1>
      </header>

      <section className="settings-section" aria-labelledby="settings-clients">
        <div className="settings-section-head">
          <h2 id="settings-clients" className="settings-heading">
            Klienter
          </h2>
          <button type="button" className="btn" onClick={props.onAdd}>
            Legg til klient
          </button>
        </div>
        {instances.length === 0 ? (
          <p className="hint">Ingen klienter ennå.</p>
        ) : (
          <ul className="settings-list">
            {instances.map((inst) => {
              const ssh = sshText(inst);
              const kind = kindOf(inst.kind)?.label ?? inst.kind;
              return (
                <li key={inst.id} className="settings-client">
                  <span className="inst-dot" style={{ background: colorOf(inst.id) }} aria-hidden="true" />
                  <span className="settings-client-main">
                    <span className="settings-client-name">{inst.name}</span>
                    <span className="settings-client-kind">
                      {kind}
                      {inst.version ? ` ${inst.version}` : ''}
                    </span>
                  </span>
                  {inst.online ? (
                    <span className="settings-client-facts">
                      <span>{count(inst.count)} torrenter</span>
                      {inst.freeSpace >= 0 && <span>{bytes(inst.freeSpace)} ledig</span>}
                    </span>
                  ) : (
                    <span className="settings-client-facts settings-bad">{instanceProblemShort(inst)}</span>
                  )}
                  <span className={`settings-client-ssh${ssh.warn ? ' settings-warn' : ''}`}>{ssh.text}</span>
                  <button type="button" className="btn btn-small settings-edit" onClick={() => props.onEdit(inst.id)}>
                    Endre
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      {servers.length > 0 && (
        <section className="settings-section" aria-labelledby="settings-servers">
          <h2 id="settings-servers" className="settings-heading">
            Servere
          </h2>
          <p className="hint">
            Klienter med samme SSH-vert, eller samme vert i adressen når SSH ikke er satt opp, regnes som samme
            server. Der deler de disk, og der ser Stim etter filer som ingen torrent bruker.
          </p>
          <ul className="settings-list">
            {servers.map((s) => (
              <li key={s.name} className="settings-server">
                <span className="settings-server-main">
                  <span className="settings-client-name">{s.name}</span>
                  <span className="settings-client-kind">{s.here.map((i) => i.name).join(', ')}</span>
                </span>
                <span className="settings-client-facts">
                  {s.free.length > 0 && (
                    <span>
                      {s.free.length === 1
                        ? `${s.free[0]} ledig`
                        : `${s.free[0]} til ${s.free[s.free.length - 1]} ledig`}
                    </span>
                  )}
                </span>
                <button
                  type="button"
                  className="btn btn-small"
                  onClick={() => props.onCleanUp(s.name)}
                  disabled={configs !== null && !s.sshReady}
                  title={configs !== null && !s.sshReady ? 'Krever SSH på en av klientene på serveren' : undefined}
                >
                  Finn filer uten torrent
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      <ProwlarrSection />

      <NBySection onChange={props.onNBy} />

      <TLSection onChange={props.onTL} />

      <section className="settings-section" aria-labelledby="settings-display">
        <h2 id="settings-display" className="settings-heading">
          Visning
        </h2>
        <label className="settings-toggle">
          <input type="checkbox" checked={props.grouping} onChange={(e) => props.onGrouping(e.target.checked)} />
          <span>
            <span className="settings-toggle-name">Samle kryss-seeds</span>
            <span className="hint">
              Samme utgivelse på flere trackere vises som én rad, med trackerne, summert opplastet og samlet ratio. Pilen
              foran navnet folder den ut.
            </span>
          </span>
        </label>
        <div className="settings-columns">
          <span className="settings-toggle-name">Kolonner i listen</span>
          <p className="hint">
            Dra i kanten av en kolonneoverskrift for å endre bredden. Dobbeltklikk på kanten av Navn for å få plass til
            det lengste navnet. Høyreklikk på overskriftene for å velge kolonner rett i listen. Er listen for smal, viker
            Lagt til, Gjenstår og Etikett først, og Tracker sist.
          </p>
          <ColumnChoices prefs={props.columns} onChange={props.onColumns} />
          <button
            type="button"
            className="btn btn-small"
            disabled={isDefaultLayout(props.columns)}
            onClick={() => props.onColumns(DEFAULT_PREFS)}
          >
            Tilbakestill kolonnene
          </button>
        </div>
        <p className="hint">Valgene huskes i denne nettleseren.</p>
      </section>

      <section className="settings-section" aria-labelledby="settings-about">
        <h2 id="settings-about" className="settings-heading">
          Om Stim
        </h2>
        <p className="settings-about">
          Bygget {buildStamp}.{' '}
          <a href="https://github.com/ungerdas/stim" target="_blank" rel="noreferrer">
            Kildekode og dokumentasjon på GitHub
          </a>
        </p>
      </section>
    </div>
  );
}

/** Where Stim searches trackers: a Prowlarr address and its API key. */
function TLSection({ onChange }: { onChange: (s: TLSettings) => void }) {
  const [key, setKey] = useState('');
  const [set, setSet] = useState<TLSettings | null>(null);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    api
      .tlSettings()
      .then(setSet)
      .catch(() => undefined);
  }, []);

  const save = async (change: { passkey?: string; clearKey?: boolean }, done: string) => {
    setBusy(true);
    try {
      const s = await api.saveTLSettings(change);
      setSet(s);
      onChange(s);
      setKey('');
      setStatus({ ok: true, text: done });
    } catch (err) {
      setStatus({ ok: false, text: (err as Error).message });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="settings-section" aria-labelledby="settings-tl">
      <h2 id="settings-tl" className="settings-heading">
        Opplasting til TorrentLeech
      </h2>
      <p className="hint">
        Stim laster opp til TorrentLeech med opplastings-API-et, som devine gjør. Det krever at du er fullverdig
        uploader; nøkkelen er «Torrent Passkey» på profilen din på TorrentLeech. Den blir værende på Stim-serveren.
        TorrentLeech har ingen måte å teste den på uten å laste opp, så første opplasting viser om den virker.
      </p>
      <form
        className="settings-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (key.trim()) void save({ passkey: key.trim() }, 'Passkeyen er lagret.');
        }}
      >
        <label className="field field-grow">
          <span className="field-label">Passkey</span>
          <input
            type="password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={set?.hasPasskey ? 'Uendret' : ''}
            autoComplete="new-password"
          />
        </label>
        <div className="dialog-actions">
          {set?.hasPasskey && (
            <button
              type="button"
              className="btn btn-quiet"
              onClick={() => void save({ clearKey: true }, 'Passkeyen er fjernet.')}
              disabled={busy}
            >
              Fjern passkeyen
            </button>
          )}
          <span className="dialog-spacer" />
          <button type="submit" className="btn btn-primary" disabled={busy || !key.trim()}>
            Lagre
          </button>
        </div>
        {status && <p className={status.ok ? 'status-ok' : 'status-bad'}>{status.text}</p>}
      </form>
    </section>
  );
}

function NBySection({ onChange }: { onChange: (s: NBySettings) => void }) {
  const [key, setKey] = useState('');
  const [set, setSet] = useState<NBySettings | null>(null);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    api
      .nbySettings()
      .then(setSet)
      .catch(() => undefined);
  }, []);

  const save = async (change: { apiKey?: string; clearKey?: boolean; anonymous?: boolean; norTitle?: boolean }, done?: string) => {
    setBusy(true);
    try {
      const s = await api.saveNBySettings(change);
      setSet(s);
      onChange(s);
      if (change.apiKey !== undefined || change.clearKey) setKey('');
      if (done) setStatus({ ok: true, text: done });
    } catch (err) {
      setStatus({ ok: false, text: (err as Error).message });
    } finally {
      setBusy(false);
    }
  };

  const test = async () => {
    setBusy(true);
    setStatus(null);
    try {
      const r = await api.testNBy(key.trim() || undefined);
      setStatus(
        r.ok
          ? { ok: true, text: `Nøkkelen virker på ${r.site || 'NBy'}.` }
          : { ok: false, text: r.code === 'auth' ? 'NBy godtok ikke nøkkelen.' : r.code === 'not-configured' ? 'Skriv inn en API-nøkkel først.' : (r.error ?? 'Ukjent feil.') },
      );
    } catch (e) {
      setStatus({ ok: false, text: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="settings-section" aria-labelledby="settings-nby">
      <h2 id="settings-nby" className="settings-heading">
        Opplasting til NBy
      </h2>
      <p className="hint">
        Merk torrenter i listen og trykk «Last opp …». Stim leser NFO-en, lager MediaInfo og laster opp til NordicBytes
        slik devine gjør, og seeder NBy-torrenten fra de samme filene. Lag en API-nøkkel på{' '}
        <a href="https://nordicbytes.org/account/apikey" target="_blank" rel="noreferrer">
          NBy under API-nøkler
        </a>{' '}
        med tilgangene torrents:read og torrents:upload. Nøkkelen blir værende på Stim-serveren.
      </p>
      <form
        className="settings-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (key.trim()) void save({ apiKey: key.trim() }, 'Nøkkelen er lagret.');
        }}
      >
        <label className="field field-grow">
          <span className="field-label">API-nøkkel</span>
          <input
            type="password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={set?.hasApiKey ? 'Uendret' : ''}
            autoComplete="new-password"
          />
        </label>
        <label className="check">
          <input
            type="checkbox"
            checked={set?.anonymous ?? true}
            disabled={!set || busy}
            onChange={(e) => void save({ anonymous: e.target.checked })}
          />
          <span>Last opp anonymt</span>
        </label>
        <label className="check">
          <input
            type="checkbox"
            checked={set?.norTitle ?? true}
            disabled={!set || busy}
            onChange={(e) => void save({ norTitle: e.target.checked })}
          />
          <span>Skriv Aa, Ae og Oe som Å, Æ og Ø i norske og danske titler, som devine gjør</span>
        </label>
        <div className="dialog-actions">
          {set?.hasApiKey && (
            <button type="button" className="btn btn-quiet" onClick={() => void save({ clearKey: true }, 'Nøkkelen er fjernet.')} disabled={busy}>
              Fjern nøkkelen
            </button>
          )}
          <span className="dialog-spacer" />
          <button type="button" className="btn" onClick={test} disabled={busy || (!key.trim() && !set?.hasApiKey)}>
            Test nøkkelen
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !key.trim()}>
            Lagre
          </button>
        </div>
        {status && <p className={status.ok ? 'status-ok' : 'status-bad'}>{status.text}</p>}
      </form>
    </section>
  );
}

function ProwlarrSection() {
  const [url, setUrl] = useState('');
  const [key, setKey] = useState('');
  const [hasKey, setHasKey] = useState(false);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    api
      .searchSettings()
      .then((s) => {
        setUrl(s.prowlarrUrl);
        setHasKey(s.hasApiKey);
      })
      .catch(() => undefined);
  }, []);

  // An empty key field keeps the stored key.
  const keyToSend = key.trim() !== '' || !hasKey ? key.trim() : undefined;

  const test = async () => {
    setBusy(true);
    setStatus(null);
    try {
      const r = await api.testSearch(url.trim(), keyToSend);
      setStatus(
        r.ok
          ? { ok: true, text: `Koblet til Prowlarr ${r.version}, med ${r.indexers?.length ?? 0} trackere: ${(r.indexers ?? []).map((i) => i.name).join(', ')}.` }
          : { ok: false, text: r.error ?? 'Ukjent feil.' },
      );
    } catch (e) {
      setStatus({ ok: false, text: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const s = await api.saveSearchSettings(url.trim(), keyToSend);
      setHasKey(s.hasApiKey);
      setKey('');
      setStatus({ ok: true, text: s.prowlarrUrl ? 'Lagret.' : 'Søket er slått av.' });
    } catch (err) {
      setStatus({ ok: false, text: (err as Error).message });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="settings-section" aria-labelledby="settings-search">
      <h2 id="settings-search" className="settings-heading">
        Søk på trackerne
      </h2>
      <p className="hint">
        Stim søker gjennom Prowlarr, som har innloggingene til trackerne dine. API-nøkkelen står under Settings → General i
        Prowlarr, og blir værende på Stim-serveren.
      </p>
      <form className="settings-form" onSubmit={save}>
        <div className="field-row">
          <label className="field field-grow">
            <span className="field-label">Adresse til Prowlarr</span>
            <input
              type="text"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="http://192.168.50.5:9696"
              autoComplete="off"
              spellCheck={false}
            />
          </label>
          <label className="field field-grow">
            <span className="field-label">API-nøkkel</span>
            <input
              type="password"
              value={key}
              onChange={(e) => setKey(e.target.value)}
              placeholder={hasKey ? 'Uendret' : ''}
              autoComplete="new-password"
            />
          </label>
        </div>
        <div className="dialog-actions">
          <button type="button" className="btn" onClick={test} disabled={busy || !url.trim()}>
            Test tilkobling
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy}>
            Lagre
          </button>
        </div>
        {status && <p className={status.ok ? 'status-ok' : 'status-bad'}>{status.text}</p>}
      </form>
    </section>
  );
}
