import type { ErrorCode, InstanceStatus, State, TransferItem, TransferState } from './types';

// All user-facing copy lives here, so the UI can be translated in one place.

export const stateLabel: Record<State, string> = {
  downloading: 'Laster ned',
  seeding: 'Seeder',
  paused: 'Pauset',
  queued: 'I kø',
  checking: 'Sjekker',
  moving: 'Flytter',
  error: 'Feil',
  unknown: 'Ukjent',
};

/** A connection problem in plain words. Falls back to the client's own message. */
export function connectionProblem(code: ErrorCode | undefined, kindLabel: string, raw?: string): string {
  switch (code) {
    case 'auth':
      return 'Klienten godtok ikke brukernavnet eller passordet.';
    case 'wrong-type':
      return `Adressen svarte ikke som ${kindLabel}. Sjekk URL-en og klienttypen.`;
    case 'unreachable':
      return 'Får ikke kontakt med klienten. Sjekk adressen og at klienten kjører.';
    default:
      return raw || 'Ukjent feil.';
  }
}

export function instanceProblemShort(inst: InstanceStatus): string {
  switch (inst.errorCode) {
    case 'auth':
      return 'Innlogging avvist';
    case 'wrong-type':
      return 'Feil adresse eller type';
    case 'unreachable':
      return 'Får ikke kontakt';
    default:
      return 'Feil';
  }
}

export const transferStateLabel: Record<TransferState, string> = {
  queued: 'Venter',
  fetching: 'Henter torrentfil',
  copying: 'Kopierer filer',
  adding: 'Legger til',
  checking: 'Sjekker filer',
  removing: 'Fjerner fra kilden',
  moving: 'Flytter filer',
  following: 'Sjekker de andre',
  done: 'Ferdig',
  failed: 'Feilet',
  cancelled: 'Avbrutt',
};

const transferProblems: Record<string, string> = {
  'needs-file-access': 'Klienten ga ikke fra seg torrentfilen. Sett opp SSH-tilgang under Endre på kildeklienten.',
  incomplete: 'Ikke ferdig nedlastet.',
  busy: 'Kildeklienten er opptatt med denne torrenten. Prøv igjen litt senere.',
  gone: 'Finnes ikke lenger i kildeklienten.',
  duplicate: 'Målklienten har den allerede.',
  'torrent-file-missing': 'Fant ikke torrentfilen i torrent-mappen på serveren. Sjekk mappen under Endre.',
  'torrent-file-mismatch': 'Torrentfilen på serveren hører til en annen torrent.',
  'no-trackers': 'Torrenten har ingen trackere.',
  'data-not-found':
    'Målklienten fant ikke alle filene. Begge klientene må se filene på samme sti. Ingenting er endret.',
  'source-not-removed':
    'Målklienten har tatt over, men torrenten ble ikke fjernet fra kilden. Fjern den der selv, uten å slette data.',
  'move-failed': 'Målklienten har tatt over, men filene ble ikke flyttet til den nye mappen.',
  'follow-failed':
    'Filene er flyttet til den nye mappen, men en annen torrent i målklienten som bruker dem, ble ikke flyttet etter. Den står stoppet. Flytt den til den nye mappen i klienten, og sjekk filene.',
  'host-key-changed': 'Serverens SSH-nøkkel er endret siden sist. Sjekk den under Endre på kildeklienten.',
  'ssh-failed': 'SSH-tilkoblingen til serveren feilet.',
  'ssh-not-ready': 'SSH-tilgang mangler eller er ikke testet og lagret. Sett den opp under Endre på klienten.',
  'source-file-missing': 'En fil mangler eller har feil størrelse på den gamle serveren. Ingenting er endret.',
  'no-space': 'Det er ikke nok ledig plass på den nye serveren. Ingenting er endret.',
  'copy-failed': 'Kopieringen feilet. Det som ble kopiert er slettet, og kilden er urørt.',
  'target-file-exists':
    'Det ligger allerede en annen fil med samme navn i mappen på den nye serveren. Stim skriver ikke over den. Velg en annen mappe.',
  'copy-interrupted':
    'Kopieringen stoppet underveis. Ferdige filer er beholdt på den nye serveren, så neste forsøk fortsetter der. Kilden er urørt.',
};

const copyProblems: Record<string, string> = {
  'data-not-found': 'Målklienten fant ikke alle de kopierte filene. Kopien er slettet, og kilden er urørt.',
  'host-key-changed': 'En servers SSH-nøkkel er endret siden sist. Sjekk den under Endre på klienten.',
};

/** The folder something is in. */
const parent = (p?: string) => (p ? p.slice(0, p.lastIndexOf('/')) || '/' : 'den gamle mappen');

/** Why Stim did not remove old files a client left behind. */
function oldKept(item: TransferItem): string {
  switch (item.oldWhy) {
    case 'differ':
      return 'De er ikke fjernet fordi de ikke er like store som de nye.';
    case 'shared':
      return `De er ikke fjernet fordi ${item.shared === 1 ? 'en annen torrent' : `${item.shared} andre torrenter`} bruker dem.`;
    case 'linked':
      return 'De er ikke fjernet fordi en symlink på serveren peker på dem.';
    default:
      return 'Stim fikk ikke sjekket om noe annet bruker dem, så de er ikke fjernet. «Finn filer uten torrent» kan ta dem senere.';
  }
}

/** Why a finished move left the files where they were, if it did. */
export function transferNote(item: TransferItem): string | null {
  switch (item.note) {
    case 'source-files-shared':
      return `Filene på den gamle serveren er beholdt fordi ${item.shared === 1 ? 'en annen torrent' : `${item.shared} andre torrenter`} der bruker dem.`;
    case 'source-files-unchecked':
      return 'Filene på den gamle serveren er beholdt: Stim fikk ikke sjekket om andre torrenter der bruker dem.';
    case 'source-files-same':
      return 'Filene på den gamle serveren er beholdt fordi målklienten bruker de samme filene.';
    case 'not-moved-shared':
      return `Filene er ikke flyttet til den nye mappen fordi ${item.shared === 1 ? 'en annen torrent' : `${item.shared} andre torrenter`} bruker dem. Målklienten seeder fra der de lå.`;
    case 'group-pending':
      return 'Venter på de andre torrentene med de samme filene.';
    case 'not-moved-group':
      return 'Filene er ikke flyttet til den nye mappen fordi ikke alle torrentene som bruker dem, ble flyttet. Målklienten seeder fra der de lå.';
    case 'kept-group':
      return 'Filene på den gamle serveren er beholdt fordi ikke alle torrentene som bruker dem, ble flyttet.';
    case 'not-moved-unchecked':
      return 'Filene er ikke flyttet til den nye mappen: Stim fikk ikke sjekket om andre torrenter bruker dem. Målklienten seeder fra der de lå.';
    case 'old-files-removed':
      return `Den nye mappen hadde allerede filene, så klienten lot de gamle ligge i ${parent(item.oldPath)}. Stim har fjernet dem${item.oldWhy === 'folder-stays' ? ', men mappen står igjen fordi den har filer som ikke hører til torrenten' : ''}.`;
    case 'old-files-kept':
      return `Den nye mappen hadde allerede filene, så klienten lot de gamle ligge i ${parent(item.oldPath)}. ${oldKept(item)}`;
    default:
      return null;
  }
}

/** What else happened to a finished item: a copy the target had already was
 * used, or torrents there on the same files were moved along. */
export function transferExtras(item: TransferItem, target: string): string[] {
  const out: string[] = [];
  if (item.adopted) out.push(`Brukte den stoppede kopien som lå i ${target} fra før.`);
  const n = item.followed ?? 0;
  if (n > 0) {
    out.push(
      `${n === 1 ? 'Én torrent' : `${n} torrenter`} til i ${target} som bruker de samme filene, ble flyttet med.`,
    );
  }
  return out;
}

/** A failed transfer item in plain words, with the technical detail apart. */
export function transferProblem(item: TransferItem, copyFiles = false): { text: string; detail?: string } {
  const text = item.code ? (copyFiles && copyProblems[item.code]) || transferProblems[item.code] : undefined;
  if (text) return { text, detail: item.error };
  return { text: item.error || 'Ukjent feil.' };
}

/** The sites Stim uploads to, as named in the interface. */
export const siteName: Record<import('./types').UploadSite, string> = {
  nby: 'NBy',
  tl: 'TorrentLeech',
};

/** Labels for the steps of an upload. */
export const uploadStateLabel: Record<import('./types').UploadState, string> = {
  queued: 'Venter på tur',
  reading: 'Leser NFO',
  mediainfo: 'Lager MediaInfo',
  uploading: 'Laster opp',
  fetching: 'Henter torrenten',
  checking: 'Legger til i klienten',
  done: 'Seeder',
  failed: 'Feilet',
  cancelled: 'Avbrutt',
};

/** How keeping at TorrentLeech goes, after its torrent is added. */
export function followNote(follow: import('./types').UploadItem['follow'], detail = ''): string {
  switch (follow) {
    case 'waiting':
      return 'Venter på at TorrentLeech registrerer den …';
    case 'registered':
      return 'Registrert hos TorrentLeech.';
    case 'gave-up':
      return `TorrentLeech har ikke registrert den etter 20 minutter${detail ? ` (trackeren svarer «${detail}»)` : ''}. Stopp og start torrenten i klienten om litt.`;
    default:
      return '';
  }
}

/** Why a torrent can't go to a site, or what went wrong on the way. */
export function uploadProblem(
  code: import('./types').UploadProblem | undefined,
  detail = '',
  client = '',
  site: import('./types').UploadSite = 'nby',
): string {
  const why = detail
    .replace(/^(NBy|TorrentLeech) refused the upload: /, '')
    .replace(/^uploaded( to \w+)?, but /, '');
  const name = siteName[site];
  switch (code) {
    case 'not-configured':
      return site === 'tl'
        ? 'Ingen passkey for TorrentLeech er lagret. Legg den inn under Innstillinger → Opplasting til TorrentLeech.'
        : 'Ingen API-nøkkel for NBy er lagret. Legg den inn under Innstillinger → Opplasting til NBy.';
    case 'auth':
      return site === 'tl'
        ? 'TorrentLeech godtok ikke passkeyen («Invalid announce key»). Opplastings-API-et er bare for fullverdige uploadere, og nøkkelen er «Torrent Passkey» på profilen din.'
        : 'NBy godtok ikke API-nøkkelen. Den må ha tilgangene torrents:read og torrents:upload.';
    case 'blocked':
      return 'Cloudflare foran TorrentLeech stoppet forespørselen. Prøv igjen om litt.';
    case 'cannot-add':
      return 'Denne klienten kan ikke ta imot torrenter fra Stim.';
    case 'not-complete':
      return 'Ikke ferdig nedlastet.';
    case 'from-nby':
      return 'Er allerede en NBy-torrent.';
    case 'from-tl':
      return 'Er allerede en TorrentLeech-torrent.';
    case 'no-ssh':
      return `SSH til serveren til ${client || 'klienten'} er ikke satt opp og testet. Stim trenger det for å lese NFO-en og lage MediaInfo.`;
    case 'no-video':
      return 'Fant ingen videofil å lage MediaInfo av.';
    case 'not-found': {
      const dir = /^none of the video files are at (.+) over SSH/.exec(detail)?.[1];
      if (dir) return `Ingen av videofilene ligger i ${dir} over SSH. Er episodene valgt bort i klienten?`;
      const at = /not at (.+) over SSH/.exec(detail)?.[1];
      return `Fant ikke filene over SSH. ${client || 'Klienten'} sier de ligger i ${at ?? 'en mappe'}, men der er de ikke, og Stim fant dem ikke andre steder i hjemmemappen heller.`;
    }
    case 'missing-files': {
      const more = /\(and (\d+) more\)/.exec(detail)?.[1];
      const also = more ? ` og ${more} til` : '';
      const missing = /^(.+?) is missing/.exec(detail)?.[1];
      if (missing) return `${missing}${also} mangler over SSH. Er noe valgt bort i klienten? Stim laster bare opp utgivelser som er hele.`;
      const short = /^(.+?) is \d+ bytes/.exec(detail)?.[1];
      return `${short ?? 'En fil'}${also} har ikke full størrelse over SSH. Stim laster bare opp utgivelser som er hele.`;
    }
    case 'elsewhere':
      return 'Filene ligger ikke i en mappe med torrentens navn (omdøpt i klienten, eller lagt til uten egen mappe), så torrenten til siden ville ikke funnet dem.';
    case 'no-tmdb':
      return /no NFO/.test(detail)
        ? 'Ingen NFO, så den lastes opp uten. NBy krever TMDB-ID for film og TV.'
        : 'NFO-en har ingen TMDB-lenke. NBy krever TMDB-ID for film og TV.';
    case 'mediainfo':
      return /took too long/.test(why)
        ? 'MediaInfo tok for lang tid: Stim fikk ikke lest nok av videofilen over SSH. Prøv igjen.'
        : `MediaInfo feilet: ${why}`;
    case 'too-big':
      return 'Torrentfilen blir større enn 1 MiB, som er grensen på NBy.';
    case 'refused':
      return `${name} avviste opplastingen: ${why}`;
    case 'uploaded-not-seeding':
      return /incomplete/.test(why)
        ? `Lastet opp til ${name}, men ${client || 'klienten'} fant ikke alle filene, så torrenten står stoppet der. Sjekk at filene ligger der de skal.`
        : `Lastet opp til ${name}, men Stim fikk ikke lagt torrenten til i ${client || 'klienten'}. Last den ned fra ${name} og legg den til selv.`;
    default:
      return detail || 'Ukjent feil.';
  }
}
