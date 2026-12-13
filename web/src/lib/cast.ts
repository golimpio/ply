// The Google Cast sender (docs/M11-CLIENTS.md, "Chromecast"). The Default Media Receiver plays
// ply's HLS only when the sender marks its segments fMP4, so this wraps the Cast SDK and casts a
// `chromecast` profile play through it. The SDK is loaded once, on the sender's own page: it never
// talks to the server, only to the receiver over the sender's network.

export interface CastState {
  /** The SDK loaded and a receiver is on the network. */
  available: boolean;
  /** A cast session is open (media is on the receiver). */
  connected: boolean;
}

type Listener = (state: CastState) => void;

// The Cast SDK's globals, typed only as far as this module touches them.
interface RemotePlayer {
  isPaused: boolean;
  currentTime: number;
  isMediaLoaded: boolean;
}
interface CastMediaMetadata {
  title: string;
  subtitle: string;
  images: { url: string }[];
}
interface CastSession {
  loadMedia(req: { currentTime: number; autoplay: boolean }): Promise<void>;
  endSession(stop: boolean): void;
}
interface CastContext {
  setOptions(opts: { receiverApplicationId: string; autoJoinPolicy?: string }): void;
  requestSession(): Promise<CastSession>;
  getCurrentSession(): CastSession | null;
  getCastState(): number;
  addEventListener(type: string, fn: () => void): void;
}
interface CastSDK {
  framework: {
    CastContext: { getInstance(): CastContext };
    CastContextEventType: { CAST_STATE_CHANGED: string; SESSION_STATE_CHANGED: string };
    CastState: { NO_DEVICES_AVAILABLE: number };
    RemotePlayer: new () => RemotePlayer;
    RemotePlayerController: new (p: RemotePlayer) => { playOrPause(): void; seek(): void };
  };
  media: {
    HlsSegmentFormat: { FMP4: string };
    MediaInfo: new (url: string, contentType: string) => { hlsSegmentFormat: string; metadata: CastMediaMetadata };
    LoadRequest: new (info: unknown) => { currentTime: number; autoplay: boolean };
    GenericMediaMetadata: new () => CastMediaMetadata;
  };
}

declare global {
  interface Window {
    __onGCastApiAvailable?: (available: boolean) => void;
    cast?: CastSDK;
  }
}

const SCRIPT = 'https://www.gstatic.com/cv/js/sender/v1/cast_sender.js?loadCastFramework=1';
// The Default Media Receiver's app id (the receiver page Google serves).
const DEFAULT_MEDIA_RECEIVER_APP_ID = 'CC1AD845';

let loaded = false;
let available = false;
let connected = false;
let player: RemotePlayer | undefined;
let controller: { playOrPause(): void; seek(): void } | undefined;
const listeners = new Set<Listener>();

function state(): CastState {
  return { available, connected };
}

function sync() {
  available = window.cast
    ? window.cast.framework.CastContext.getInstance().getCastState() !== window.cast.framework.CastState.NO_DEVICES_AVAILABLE
    : false;
  const s = state();
  for (const fn of listeners) fn(s);
}

function onSessionChanged() {
  connected = !!ctx()?.getCurrentSession();
  if (!connected) {
    player = undefined;
    controller = undefined;
  }
  sync();
}

function ctx(): CastContext | undefined {
  return window.cast ? window.cast.framework.CastContext.getInstance() : undefined;
}

/** Load the Cast SDK once and open the Default Media Receiver to the devices on the network. */
export function initCast(): void {
  if (loaded || typeof window === 'undefined') return;
  // The sender works only in Chromium-based browsers (Chrome, Edge): others never fetch the SDK.
  if (!/Chrom(e|ium)|\bEdg\//.test(navigator.userAgent)) return;
  loaded = true;
  window.__onGCastApiAvailable = (ok) => {
    if (!ok || !window.cast) return;
    const c = window.cast.framework.CastContext.getInstance();
    c.setOptions({ receiverApplicationId: DEFAULT_MEDIA_RECEIVER_APP_ID });
    c.addEventListener(window.cast.framework.CastContextEventType.CAST_STATE_CHANGED, sync);
    c.addEventListener(window.cast.framework.CastContextEventType.SESSION_STATE_CHANGED, onSessionChanged);
    sync();
  };
  const s = document.createElement('script');
  s.src = SCRIPT;
  document.head.appendChild(s);
}

/** Subscribe to the sender's state; the listener runs at once with the current state. */
export function observeCast(fn: Listener): () => void {
  listeners.add(fn);
  fn(state());
  return () => {
    listeners.delete(fn);
  };
}

/** Whether a receiver is available to cast to (the button shows only then). */
export function castAvailable(): boolean {
  return available;
}

/** Cast a `chromecast` profile play and start at `positionSec` seconds. */
export async function castMedia(opts: {
  url: string;
  title: string;
  subtitle?: string;
  poster?: string;
  positionSec?: number;
}): Promise<void> {
  const c = ctx();
  if (!c || !window.cast) throw new Error('Cast is not ready.');
  const session = await c.requestSession();
  const info = new window.cast.media.MediaInfo(opts.url, 'application/x-mpegURL');
  info.hlsSegmentFormat = window.cast.media.HlsSegmentFormat.FMP4;
  info.metadata = new window.cast.media.GenericMediaMetadata();
  info.metadata.title = opts.title;
  info.metadata.subtitle = opts.subtitle ?? '';
  info.metadata.images = opts.poster ? [{ url: opts.poster }] : [];
  const req = new window.cast.media.LoadRequest(info);
  req.currentTime = opts.positionSec ?? 0;
  req.autoplay = true;
  await session.loadMedia(req);
  player = new window.cast.framework.RemotePlayer();
  controller = new window.cast.framework.RemotePlayerController(player);
  connected = true;
  sync();
}

/** Play or pause on the receiver. */
export function castToggle(): void {
  if (!controller || !player) return;
  controller.playOrPause();
}

/** Seek on the receiver to `sec` seconds into the file. */
export function castSeek(sec: number): void {
  if (!controller || !player) return;
  player.currentTime = Math.max(0, sec);
  controller.seek();
}

/** Stop the cast and close the session. */
export function castStop(): void {
  ctx()?.getCurrentSession()?.endSession(true);
  player = undefined;
  controller = undefined;
  connected = false;
  sync();
}

/** The receiver's position, in file seconds (as the media status last said). */
export function castPosition(): number {
  return player?.currentTime ?? 0;
}

/** Whether the receiver is paused. */
export function castPaused(): boolean {
  return player ? player.isPaused : true;
}
