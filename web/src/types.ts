export type State =
  | 'downloading'
  | 'seeding'
  | 'paused'
  | 'queued'
  | 'checking'
  | 'moving'
  | 'error'
  | 'unknown';

export interface Capabilities {
  labels: boolean;
  tags: boolean;
}

export interface Torrent {
  instanceId: string;
  hash: string;
  /** The torrent's other ID form, for hybrid torrents (see the backend). */
  altHash?: string;
  name: string;
  state: State;
  rawState: string;
  progress: number; // 0..1
  size: number;
  downloaded: number;
  uploaded: number;
  downloadRate: number;
  uploadRate: number;
  ratio: number; // -1 when undefined
  eta: number; // seconds, -1 when unknown
  seeds: number;
  peers: number;
  label: string;
  tags: string[];
  tracker: string;
  savePath: string;
  addedAt: number;
  completedAt: number;
  message?: string;
  /** A tracker problem: "unregistered" will not pass, "error" may. */
  trackerStatus?: 'error' | 'unregistered';
  trackerMessage?: string;
  contentPath?: string;
}

export type ErrorCode = 'auth' | 'wrong-type' | 'unreachable' | 'other';

export interface InstanceStatus {
  id: string;
  name: string;
  kind: string;
  capabilities: Capabilities;
  online: boolean;
  error?: string;
  errorCode?: ErrorCode;
  version?: string;
  updatedAt: number;
  count: number;
  downloadRate: number;
  uploadRate: number;
  /** Room left where the client saves new torrents, in bytes; -1 when unknown. */
  freeSpace: number;
  /** The machine the client runs on. */
  server: string;
  /** Client-wide totals in bytes; -1 where the client does not report one. */
  totals?: {
    allTimeUpload: number;
    allTimeDownload: number;
    sessionUpload: number;
    sessionDownload: number;
  };
}

export interface Snapshot {
  instances: InstanceStatus[];
  torrents: Torrent[];
}

export interface KindInfo {
  kind: string;
  label: string;
  needsUsername: boolean;
  urlHint: string;
  capabilities: Capabilities;
  /** False when moving torrents away from this client needs SSH access. */
  exportsTorrentFiles: boolean;
  /** What SSH access is for: '' nothing, 'required' to move torrents away, 'optional' as a fallback. */
  ssh: '' | 'required' | 'optional';
  /** Usual folder of the .torrent files; empty when the client says where each one is. */
  torrentDirHint?: string;
  /** Whether the client can move a torrent's files itself. */
  canMoveFiles: boolean;
}

/** An instance's saved settings. Passwords never leave the server. */
export interface InstanceConfig {
  id: string;
  name: string;
  kind: string;
  url: string;
  username: string;
  hasPassword: boolean;
  basicUser: string;
  hasBasicPass: boolean;
  tlsSkipVerify: boolean;
  sshHost: string;
  sshPort: number;
  sshUser: string;
  hasSshPassword: boolean;
  hasSshKey: boolean;
  sshHostFingerprint: string;
  torrentDir: string;
  /** The machine the client runs on: the SSH host, or the host in its address. */
  server: string;
  /** SSH is set up and the server's key is stored, so files can be copied there. */
  sshReady: boolean;
}

/** What the form sends. Omitted passwords keep the stored value. */
export interface InstanceInput {
  id?: string;
  name: string;
  kind: string;
  url: string;
  username: string;
  password?: string;
  basicUser: string;
  basicPass?: string;
  tlsSkipVerify: boolean;
  sshHost: string;
  sshPort: number;
  sshUser: string;
  sshPassword?: string;
  sshKey?: string;
  torrentDir: string;
  /** The host key seen in a test, to be pinned when saving. */
  sshHostKey?: string;
  forgetHostKey?: boolean;
}

export interface SSHTestResult {
  ok: boolean;
  error?: string;
  errorCode?: 'ssh-incomplete' | 'torrent-dir-missing' | 'torrent-dir-unreadable' | 'torrent-dir-wrong';
  /** .torrent files in the folder given. */
  torrents?: number;
  /** How many torrents the client has, and how many of them have their file in the folder. */
  clientTorrents?: number;
  matched?: number;
  /** A folder that looks like this client's, when the one given is missing or wrong. */
  suggestion?: string;
  suggestionMatched?: number;
  hostKey?: string;
  fingerprint?: string;
  newHostKey?: boolean;
  hostKeyChanged?: boolean;
}

export interface TestResult {
  ok: boolean;
  version?: string;
  error?: string;
  errorCode?: ErrorCode;
  ssh?: SSHTestResult;
}

export type TransferState =
  | 'queued'
  | 'fetching'
  | 'copying'
  | 'adding'
  | 'checking'
  | 'removing'
  | 'moving'
  | 'following'
  | 'done'
  | 'failed'
  | 'cancelled';

export interface TransferItem {
  sourceId: string;
  hash: string;
  name: string;
  state: TransferState;
  progress: number;
  code?: string;
  error?: string;
  inTarget: boolean;
  /** Copy progress between servers, in bytes; rate in bytes per second. */
  copyTotal?: number;
  copyDone?: number;
  copyRate?: number;
  /** Why the old files were kept or not moved, when that was asked for. */
  note?:
    | 'source-files-shared'
    | 'source-files-unchecked'
    | 'source-files-same'
    | 'not-moved-shared'
    | 'not-moved-unchecked'
    | 'group-pending'
    | 'not-moved-group'
    | 'kept-group'
    | 'old-files-removed'
    | 'old-files-kept';
  noteDetail?: string;
  shared?: number;
  /** With the old-files notes: where the old files are, and why they stay. */
  oldPath?: string;
  oldWhy?: 'differ' | 'shared' | 'linked' | 'unchecked' | 'folder-stays';
  /** The target had a stopped copy on the same files, and Stim used it. */
  adopted?: boolean;
  /** Torrents the target already had on the same files, moved along. */
  followed?: number;
}

export interface TransferJob {
  id: string;
  targetId: string;
  removeFromSource: boolean;
  newPath?: string;
  copyFiles?: boolean;
  targetPath?: string;
  deleteSourceFiles?: boolean;
  items: TransferItem[];
  createdAt: number;
  finishedAt: number;
  cancelling: boolean;
}

export interface TransferRequest {
  targetId: string;
  removeFromSource: boolean;
  newPath: string;
  copyFiles: boolean;
  targetPath: string;
  deleteSourceFiles: boolean;
  items: { instanceId: string; hash: string; name: string }[];
}

export interface TorrentFile {
  path: string;
  size: number;
  progress: number;
  wanted: boolean;
}

export interface TrackerInfo {
  /** Passkeys are masked by the server. */
  url: string;
  tier: number;
  status: 'working' | 'updating' | 'error' | 'waiting' | 'disabled';
  message?: string;
  /** -1 when unknown. */
  seeds: number;
  leeches: number;
  downloaded: number;
}

export interface Peer {
  address: string;
  client: string;
  progress: number;
  downRate: number;
  upRate: number;
  flags?: string;
  country?: string;
  encrypted: boolean;
}

export interface Details {
  files: TorrentFile[];
  trackers: TrackerInfo[];
  peers: Peer[];
  comment?: string;
  createdBy?: string;
  createdAt?: number;
  pieceSize?: number;
  pieces?: number;
  private?: boolean;
}

export interface OrphanItem {
  path: string;
  size: number;
  isDir: boolean;
  modTime: number;
  sizeIncomplete?: boolean;
  /** For an old copy: the torrents of that name, and where they are now. */
  copyOf?: { client: string; path: string }[];
}

export interface OrphanScan {
  server: string;
  clients: string[];
  /** Clients elsewhere that did not answer, so their torrents were not counted. */
  unanswered: string[];
  dirs: string[];
  skipped: string[];
  items: OrphanItem[];
  total: number;
  recent: number;
  /** Left out because a symbolic link points into them. */
  linked: number;
  /** False when links could not be listed (no shell): then old copies are not looked for. */
  linksChecked: boolean;
  scannedAt: number;
}

export interface SearchIndexer {
  id: number;
  name: string;
  enabled: boolean;
  private: boolean;
}

export interface SearchHit {
  /** Opaque, valid for a couple of hours: the download link stays on the server. */
  id: string;
  title: string;
  indexer: string;
  indexerId: number;
  size: number;
  seeders?: number;
  leechers?: number;
  grabs?: number;
  publishDate?: string;
  infoUrl?: string;
  infoHash?: string;
  freeleech: boolean;
  flags: string[];
  categories: string[];
}

export interface SearchSettings {
  prowlarrUrl: string;
  hasApiKey: boolean;
}

/** Uploading to NordicBytes (NBy). The API key stays on the server. */
export interface NBySettings {
  hasApiKey: boolean;
  /** Hide the uploader on NBy's listing (devine uploads so). */
  anonymous: boolean;
  /** Write Aa/Ae/Oe in Norwegian and Danish titles as Å/Æ/Ø. */
  norTitle: boolean;
}

export interface NByTest {
  ok: boolean;
  site?: string;
  code?: string;
  error?: string;
}

/** What Stim works out about a release for NBy. */
export interface NByDescription {
  name: string;
  categoryId: number;
  typeId: number;
  resolutionId: number;
  resolution: string;
  season?: number;
  episode?: number;
  imdb: number;
  tmdb: number;
}

/** Uploading to TorrentLeech. The passkey stays on the server. */
export interface TLSettings {
  hasPasskey: boolean;
}

/** The sites Stim uploads to. */
export type UploadSite = 'nby' | 'tl';

export type UploadProblem =
  | 'not-configured'
  | 'auth'
  | 'blocked'
  | 'cannot-add'
  | 'not-complete'
  | 'from-nby'
  | 'from-tl'
  | 'no-ssh'
  | 'no-video'
  | 'not-found'
  | 'missing-files'
  | 'elsewhere'
  | 'no-tmdb'
  | 'mediainfo'
  | 'too-big'
  | 'refused'
  | 'uploaded-not-seeding'
  | 'failed';

/** What a torrent would be uploaded as, per site that is set up. */
export interface UploadPreview {
  instanceId: string;
  hash: string;
  source: string;
  client: string;
  nfo?: string;
  video?: string;
  /** The torrent can go nowhere. */
  problem?: UploadProblem;
  detail?: string;
  nby?: {
    description: NByDescription;
    existing?: { same: boolean; similar?: string[] };
    problem?: UploadProblem;
    detail?: string;
  };
  tl?: {
    category: number;
    imdb?: string;
    problem?: UploadProblem;
    detail?: string;
  };
}

export interface UploadChanges {
  name?: string;
  tmdb?: number;
}

export interface UploadRequestItem {
  instanceId: string;
  hash: string;
  sites: UploadSite[];
  changes: UploadChanges;
  tlCategory?: number;
}

export type UploadState =
  | 'queued'
  | 'reading'
  | 'mediainfo'
  | 'uploading'
  | 'fetching'
  | 'checking'
  | 'done'
  | 'failed'
  | 'cancelled';

export interface UploadItem {
  instanceId: string;
  hash: string;
  site: UploadSite;
  source: string;
  name: string;
  client: string;
  state: UploadState;
  progress: number;
  code?: UploadProblem;
  error?: string;
  newHash?: string;
  /** The torrent on the site. */
  page?: string;
  /** How keeping at TorrentLeech goes until it has taken the torrent. */
  follow?: 'waiting' | 'registered' | 'gave-up';
  followDetail?: string;
}

export interface UploadJob {
  id: string;
  createdAt: number;
  finishedAt?: number;
  cancelling?: boolean;
  items: UploadItem[];
}
