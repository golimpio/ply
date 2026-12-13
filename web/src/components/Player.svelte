<script lang="ts">
  import { onMount } from 'svelte';
  import type HlsType from 'hls.js';
  import { api, ApiError, mediaUrl, type ItemDetail, type Playback, type Receiver, type Stream, type Subtitle } from '../lib/api';
  import { messageOf } from '../lib/errors';
  import { EXTRA_LABELS } from '../lib/extras';
  import { episodeLabel, formatAudioTrack, formatClock, languageLabel, methodLabel } from '../lib/format';
  import { needsReceiverChoice, observeAirPlay, reachesTarget, showAirPlay, supportsAirPlay } from '../lib/airplay';
  import { castMedia, castPaused, castPosition, castSeek, castStop, castToggle, initCast, observeCast } from '../lib/cast';
  import { Heartbeat } from '../lib/heartbeat';
  import { applyProgress } from '../lib/library.svelte';
  import { backdropImg } from '../lib/meta';
  import { AUTO_RETRIES, limitOf, probeMedia, type PlayLimit as Limit } from '../lib/playlimit';
  import { browserProfile } from '../lib/profile';
  import { Progress } from '../lib/progress';
  import { goBack, href } from '../lib/router.svelte';
  import { MAX_SESSION_RESTARTS, sessionGone, sessionStopped } from '../lib/session';
  import { artSrc } from '../lib/ui-types';
  import AirPlayScreen from './AirPlayScreen.svelte';
  import Icon from './Icon.svelte';
  import Menu, { type MenuItem } from './Menu.svelte';
  import PlayerControls, { type Track } from './PlayerControls.svelte';
  import PlayLimit from './PlayLimit.svelte';

  let { item, startSec = 0, active = true, wireless = $bindable(false), onStop }: {
    item: ItemDetail;
    startSec?: number;
    active?: boolean;
    wireless?: boolean;
    onStop?: () => void;
  } = $props();

  let airplayAvailable = $state(false);
  let airplayError = $state('');
  /** A status line for what the picker will do next (ready for a target on another network). */
  let airplayNotice = $state('');
  /** The target the viewer picked from ply's list: the stage can then say which TV it went to. */
  let airplayTargetName = $state('');
  /** The AirPlay targets the server found on the LAN (GET /api/receivers); none when the browse is off. */
  let receivers = $state<Receiver[]>([]);
  /** The target the viewer chose: the play's URLs are on the address that it can reach. */
  let receiverId = $state('');
  let nativeAirPlay = false;
  let chromecast = $state(false); // the picture is on a Chromecast
  let castAvailable = $state(false);
  let castError = $state('');

  let video = $state<HTMLVideoElement>();
  /** 'stopped': someone stopped this play on purpose (410), from another device or the Activity page. */
  let phase = $state<'starting' | 'ready' | 'error' | 'limit' | 'stopped'>('starting');
  let error = $state('');
  /** The server is at its limit of plays or conversions: what it said. Kept while a retry is asked. */
  let limit = $state<Limit>();
  /** The cap panel counts down and tries again on its own (not for ever: see AUTO_RETRIES). */
  let limitAuto = $state(true);
  let limitRetries = 0;
  let playback = $state<Playback>();
  /**
   * What the AirPlay button offers: Safari's picker alone (the usual case, the play is already on the
   * TVs' network), or the TVs by name first when only that choice can route the play to one.
   */
  const airplayChoice = $derived(airplayAvailable && needsReceiverChoice(receivers, playback?.url ?? '', location.host));
  /** The audio stream the viewer picked; undefined until they pick one (the server chooses). */
  let audioIndex = $state<number>();
  /** Key of the selected subtitle track (see Subtitle.key), null for none. */
  let subKey = $state<string | null>(null);

  // Non-reactive handles used for teardown and async-race checks.
  let el: HTMLVideoElement | undefined;
  let hls: HlsType | undefined;
  let sessionId: string | undefined;
  let castSessionId: string | undefined;
  let destroyed = false;
  let attempt = 0;
  /** Whether the current attempt plays once loaded; a retry at the limit keeps it (a paused player stays paused). */
  let wantPlay = true;
  /** Whether the stream torn down by pagehide was playing: a restore from the back/forward cache keeps that. */
  let leftPlaying = true;
  let resumed = false;
  /**
   * Resume state of the <video> across streams (lib/progress.ts): where each stream must start, what
   * position counts, where to start the next one from. Unloading the element makes its clock 0, so
   * nothing here may be read from the element except through this.
   */
  const progress = new Progress(
    () => el,
    (pos, dur, keepalive) => {
      api.putProgress(item.id, pos, dur, keepalive).then(
        (p) => applyProgress(item.id, p),
        () => {
          // best effort: the next report carries the position anyway
        },
      );
    },
    () => item.durationSec,
  );
  /**
   * Keeps the play alive, paused or not (lib/heartbeat.ts): an HLS session or a direct play, both have
   * a session id (docs/M11-CLIENTS.md, "Devices"). A 404
   * means the server lost it (sessionLost); a 410 that someone stopped it (stoppedElsewhere).
   */
  const heartbeat = new Heartbeat({
    send: (sid, pos, paused) => api.heartbeat(sid, pos, paused, nativeAirPlay ? wireless : chromecast || undefined),
    position: () => (chromecast ? castPosition() : progress.position()),
    paused: () => (chromecast ? castPaused() : (el?.paused ?? true)),
    onGone: (sid, pos) => {
      if (destroyed || sid !== sessionId) return;
      if (!sessionLost(attempt, pos, wantsToPlay())) fail('The server ended this stream.');
    },
    onStopped: (sid) => {
      if (!destroyed && sid === sessionId) stoppedElsewhere();
    },
  });
  /** The hls.js chunk would not load: the browser remembers that for the life of the page. */
  let chunkFailed = false;
  /** Times in a row the server dropped our session and we started another (reset once playback runs). */
  let sessionRestarts = 0;
  /** Playback position where audio-only (0x0 video) playback was first seen, or null. */
  let noVideoSince: number | null = null;

  const isHlsUrl = (url: string) => new URL(url).pathname.endsWith('.m3u8');

  // ---- tracks ------------------------------------------------------------------

  // A text track is shown by the browser (<track>); a bitmap track is burned into the video by the
  // server, which means a new session. Tracks of other kinds (no url, not bitmap) cannot be shown.
  const usableSubs = $derived(item.subtitles.filter((s) => s.image || s.url));
  const selectedSub = $derived(usableSubs.find((s) => s.key === subKey));
  const textSub = $derived(selectedSub && !selectedSub.image ? selectedSub : undefined);
  const burnIndex = $derived(selectedSub?.image ? Number(selectedSub.key) : undefined);

  const audioTracks = $derived<Track[]>(
    item.streams
      .filter((s) => s.type === 'audio')
      .map((s) => ({
        id: s.index,
        label: formatAudioTrack(s),
      })),
  );
  const subtitleTracks = $derived<Track[]>(
    usableSubs.map((s) => ({
      id: s.key,
      label: [
        languageLabel(s.language) || 'Unknown',
        s.title,
        s.forced && 'forced',
        s.key.startsWith('ext') && 'external',
        s.image && 'burned in',
      ]
        .filter(Boolean)
        .join(' · '),
    })),
  );

  function defaultAudio(streams: Stream[]): number | undefined {
    if (!item?.id) return undefined;
    const stored = sessionStorage.getItem(`ply_audio_${item.id}`);
    if (stored === null) return undefined;
    const index = Number(stored);
    return streams.some((s) => s.type === 'audio' && s.index === index) ? index : undefined;
  }

  /**
   * The file's own choice: a track marked default, else a forced one. Only text tracks qualify: a
   * bitmap track would turn the whole playback into a transcode before the viewer asked for it.
   */
  function defaultSubtitle(subs: Subtitle[]): string | null {
    if (item?.id) {
      const stored = sessionStorage.getItem(`ply_sub_${item.id}`);
      if (stored !== null) {
        if (!stored) return null;
        const found = subs.find((s) => s.key === stored && !s.image && s.url);
        if (found) return found.key;
      }
    }
    const text = subs.filter((s) => !s.image && s.url);
    return (text.find((s) => s.default) ?? text.find((s) => s.forced))?.key ?? null;
  }

  // Show the selected text track. The track element lives and dies with the selection; its cue times
  // are file times, which is what the video's clock is for direct play and HLS alike.
  $effect(() => {
    const v = video;
    const sub = textSub;
    if (nativeAirPlay) {
      showNativeSubtitle(); // the selected rendition travels in HLS, not a DOM <track>
      return;
    }
    if (!v || !sub?.url) return;
    const t = document.createElement('track');
    t.kind = 'subtitles';
    t.label = subtitleTracks.find((x) => x.id === sub.key)?.label ?? sub.key;
    if (sub.language) t.srclang = sub.language.slice(0, 2);
    t.src = mediaUrl(sub.url);

    const positionCue = (cue: TextTrackCue) => {
      const v = cue as VTTCue;
      if (v && 'snapToLines' in v) {
        v.snapToLines = false;
        v.line = 88;
        try {
          v.lineAlign = 'end';
        } catch {
          // ignore
        }
      }
    };

    // Sanitize cues: deduplicate overlapping identical cues and cap runaway durations.
    // Broken subtitle authoring (e.g. calculated end = start * 2 lasting 20-70 mins) otherwise stays on screen forever.
    const sanitizeCues = () => {
      const cues = t.track?.cues;
      if (!cues || cues.length === 0) return;
      const toRemove: TextTrackCue[] = [];
      for (let i = 0; i < cues.length; i++) {
        const cue = cues[i] as VTTCue;
        if (!cue || typeof cue.startTime !== 'number' || typeof cue.endTime !== 'number') continue;
        positionCue(cue);
        if (i + 1 < cues.length) {
          const next = cues[i + 1] as VTTCue;
          if (
            next &&
            typeof next.startTime === 'number' &&
            cue.text &&
            next.text &&
            cue.text.trim().toLowerCase() === next.text.trim().toLowerCase() &&
            Math.abs(cue.startTime - next.startTime) < 2
          ) {
            if (cue.endTime > next.endTime) {
              toRemove.push(cue);
              continue;
            }
          }
        }
        // Dialogue cues in film/TV never legitimately run for more than 12 seconds
        if (cue.endTime - cue.startTime > 12) {
          cue.endTime = cue.startTime + 12;
        }
      }
      for (const r of toRemove) {
        try {
          t.track?.removeCue(r);
        } catch {
          // ignore
        }
      }
    };

    const onCueChange = () => {
      const active = t.track?.activeCues;
      if (!active) return;
      for (let i = 0; i < active.length; i++) {
        positionCue(active[i]);
      }
    };

    t.addEventListener('load', sanitizeCues);
    t.track?.addEventListener('cuechange', onCueChange);
    v.appendChild(t);
    t.track.mode = 'showing';
    return () => {
      t.removeEventListener('load', sanitizeCues);
      t.track?.removeEventListener('cuechange', onCueChange);
      t.remove();
    };
  });

  function showNativeSubtitle() {
    if (!nativeAirPlay || !el) return;
    const tracks = Array.from(el.textTracks);
    const selected = textSub ? tracks.find((track) => track.kind === 'subtitles') : undefined;
    for (const track of tracks) {
      if (track.kind === 'subtitles' || track.kind === 'captions') track.mode = track === selected ? 'showing' : 'disabled';
    }
  }

  function selectSubtitle(id: Track['id'] | null) {
    const next = id === null ? null : String(id);
    if (next === subKey) return;
    const wasBurning = burnIndex !== undefined;
    subKey = next;
    if (item?.id) {
      if (next === null) sessionStorage.removeItem(`ply_sub_${item.id}`);
      else sessionStorage.setItem(`ply_sub_${item.id}`, next);
    }
    if (nativeAirPlay || wasBurning || burnIndex !== undefined) restart(); // a burned-in track is part of the stream
  }

  function selectAudio(id: Track['id']) {
    if (id === (audioIndex ?? playback?.audioIndex)) return;
    audioIndex = Number(id);
    if (item?.id) sessionStorage.setItem(`ply_audio_${item.id}`, String(audioIndex));
    restart();
  }

  /**
   * Whether the viewer wants this to play. Once a stream is ready that is the element's own state;
   * before (preparing, or at the limit) the element sits paused by release(), so it is what the last
   * start() was asked for.
   */
  function wantsToPlay(): boolean {
    return phase === 'ready' ? !(el?.paused ?? true) : wantPlay;
  }

  /** Start a new playback at the current position (a new audio track or burned-in subtitle), paused if it was. */
  function restart() {
    void start(progress.position(), wantsToPlay());
  }

  // ---- progress ------------------------------------------------------------------

  let ticker: ReturnType<typeof setInterval> | undefined;

  function startTicker() {
    clearInterval(ticker);
    ticker = setInterval(() => progress.report(), 10_000);
  }

  function stopTicker() {
    clearInterval(ticker);
    ticker = undefined;
  }

  function onPlay() {
    startTicker();
    heartbeat.beat();
    remotePaused = false;
  }

  function onPause() {
    stopTicker();
    progress.report();
    heartbeat.beat();
    remotePaused = true;
  }

  function onEnded() {
    stopTicker();
    progress.report();
    if (wireless) {
      release();
      wireless = false;
      onStop?.();
    }
  }

  // ---- playback ------------------------------------------------------------------

  /** Stop media, drop hls.js and end the server session (best effort, survives page unload). */
  function release() {
    // Unloading resets the clock to 0 and fires `timeupdate` and `pause` for it: keep the position
    // first, and nothing reports until the next stream is at its start.
    noVideoSince = null;
    progress.end();
    stopTicker();
    hls?.destroy();
    hls = undefined;
    if (el) {
      el.pause();
      el.removeAttribute('src');
      el.load();
    }
    heartbeat.stop();
    if (sessionId) {
      void api.deleteSession(sessionId);
      sessionId = undefined;
    }
  }

  function fail(message: string) {
    phase = 'error';
    error = message;
    limit = undefined;
    progress.report(); // where it got to, while the element still knows
    release();
    wireless = false;
  }

  /**
   * The server lost the session of attempt `run` (404: it restarted, or reaped it): carry on where it
   * was in a new one, playing or paused as it was. However many ways the loss is reported (a beat, a
   * segment, the element), it counts once: the first starts a new attempt, the others are stale.
   * False when it has been tried too often in a row (the caller decides how to fail).
   */
  function sessionLost(run: number, at: number, play: boolean): boolean {
    if (run !== attempt) return true;
    if (sessionRestarts >= MAX_SESSION_RESTARTS) return false;
    sessionRestarts++;
    void start(at, play);
    return true;
  }

  /** Someone stopped this play on purpose (410): say so, and start nothing until the viewer asks. */
  function stoppedElsewhere() {
    attempt++; // whatever is still on its way (a start, a probe) is for a play that is over
    progress.report();
    sessionId = undefined; // already ended by the server: nothing to delete
    release();
    limit = undefined;
    phase = 'stopped';
    wireless = false;
  }

  let frame = $state<HTMLDivElement>();

  /**
   * A retry got in: the cap panel goes. If it had the focus (or the page has it), the focus goes to
   * the player's play button rather than falling to the page.
   */
  function closeLimit() {
    if (!limit) return;
    const a = document.activeElement;
    const inPanel = a === document.body || !!frame?.querySelector('.overlay.limit')?.contains(a);
    limit = undefined;
    if (inPanel) frame?.querySelector<HTMLElement>('.controls .ctl.big')?.focus();
  }

  /** The server is at a limit: show what is playing instead of a broken video. */
  function refused(l: Limit) {
    progress.report();
    release();
    limit = l;
    limitAuto = limitRetries < AUTO_RETRIES;
    phase = 'limit';
  }

  /** From the cap panel: its countdown ran out (auto), or the viewer asked (or stopped a play). */
  function retryLimit(auto: boolean) {
    limitRetries = auto ? limitRetries + 1 : 0;
    void start(progress.position(), wantPlay);
  }

  /** Mark the stream ready once a decodable video frame exists (or AirPlay owns the picture). */
  function markReady() {
    const v = el;
    if (!v || (!wireless && v.videoWidth === 0 && v.videoHeight === 0)) return;
    noVideoSince = null;
    sessionRestarts = 0;
    limitRetries = 0;
    if (phase === 'starting') phase = 'ready';
  }

  /** Start a stream at `at` seconds into the file, replacing the current one; `play` it once loaded. */
  async function start(at: number, play = true) {
    const run = ++attempt;
    wantPlay = play;
    progress.report(); // the position of the stream we are about to replace (a no-op unless it counts)
    release();
    progress.begin(at);
    phase = 'starting';
    noVideoSince = null;
    error = '';
    airplayNotice = '';
    playback = undefined;
    resumed = false;

    let pb: Playback;
    try {
      pb = await api.playback(item.id, {
        ...(nativeAirPlay ? { profile: 'airplay' } : { custom: browserProfile() }),
        startSec: at > 0 ? at : undefined,
        audioIndex,
        subtitleIndex: burnIndex,
        subtitleKey: nativeAirPlay ? textSub?.key : undefined,
        receiver: receiverId || undefined,
      });
    } catch (e) {
      if (destroyed || run !== attempt) return;
      const l = limitOf(e);
      if (l) refused(l);
      // A newer ask of this device (another window) has the play: this one was given up.
      else if (e instanceof ApiError && e.status === 410) stoppedElsewhere();
      else fail(messageOf(e));
      return;
    }
    if (destroyed || run !== attempt) {
      if (pb.sessionId) void api.deleteSession(pb.sessionId);
      return;
    }
    sessionId = pb.sessionId;
    playback = pb;
    closeLimit();
    if (pb.sessionId) heartbeat.start(pb.sessionId);

    if (!pb.url) {
      // Without a url the server could not stream it (streaming disabled); the last reason says why.
      const why = pb.reasons[pb.reasons.length - 1];
      fail(
        pb.method === 'direct'
          ? 'The server returned no stream URL for this item.'
          : `This file needs ${pb.method} to play in this browser, but the server could not start a stream${why ? ` (${why})` : ''}.`,
      );
      return;
    }

    const url = mediaUrl(pb.url);
    const v = el!;
    if (!isHlsUrl(url) || nativeAirPlay) {
      v.src = url; // direct file, or AirPlay-capable Safari native HLS (AirPlay requires a server URL)
    } else {
      let Hls: typeof HlsType;
      try {
        ({ default: Hls } = await import('hls.js'));
      } catch {
        // A lazy chunk that will not load (flaky network, or a server upgraded under an open tab).
        if (!destroyed && run === attempt) {
          chunkFailed = true;
          fail('Could not load the video player. Check the connection and retry.');
        }
        return;
      }
      if (destroyed || run !== attempt) return;
      if (!Hls.isSupported()) {
        // Fall back to native HLS only when MSE / hls.js is unavailable (e.g. older iOS WebKit):
        // desktop Chromium reports canPlayType('application/vnd.apple.mpegurl') for BuiltInHlsPlayer,
        // which stalls video on fMP4 HLS and ignores #EXT-X-START.
        if (v.canPlayType('application/vnd.apple.mpegurl')) {
          v.src = url;
        } else {
          fail('This browser cannot play HLS streams.');
          return;
        }
      } else {
        // The playlist is the whole file, so a resume is just a start position: the server cuts in
        // at that segment, and later seeks anywhere are plain segment requests it answers by itself.
        const h = new Hls({
          startPosition: at > 0 ? at : -1,
          backBufferLength: 60,
          maxBufferLength: 40,
        });
        let networkRetries = 0;
        let mediaRetries = 0;
        h.on(Hls.Events.ERROR, (_evt, data) => {
          if (h !== hls) return;
          if (sessionStopped(data)) {
            stoppedElsewhere(); // stopped on purpose: not to be started again on its own
          } else if (sessionGone(data)) {
            // The server ends a session that is not asked for anything for a while: the same URL will
            // never work again (hls.js would retry it for half a minute). Start a new session at the
            // current position instead; if that keeps failing the same way, stop (startLoad cannot
            // revive a playlist that 404s).
            if (!sessionLost(run, progress.position(), wantsToPlay()) && data.fatal) fail(`Stream error: ${data.details}`);
          } else if (!data.fatal) {
            return;
          } else if (data.type === Hls.ErrorTypes.NETWORK_ERROR && networkRetries++ < 3) h.startLoad();
          else if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRetries++ < 2) h.recoverMediaError();
          else fail(`Stream error: ${data.details}`);
        });
        hls = h;
        h.loadSource(url);
        h.attachMedia(v);
      }
    }
    if (play)
      v.play().catch(() => {
        // autoplay blocked: the user can press play
      });
  }

  // Resume: stream time 0 is file time 0, so a resume is a plain seek once metadata is known. The
  // target is what we asked for, not what the server echoed (it did not, for direct play).
  function onLoadedMetadata() {
    showNativeSubtitle();
    const at = progress.target;
    if (!resumed && el && at > 0 && Math.abs(el.currentTime - at) > 1) el.currentTime = at;
    resumed = true;
  }

  function onVideoError() {
    if (!el?.currentSrc) return; // fired by our own teardown
    const code = el.error?.code;
    const src = el.currentSrc;
    const playing = wantsToPlay();
    const why =
      code === MediaError.MEDIA_ERR_NETWORK
        ? 'a network error interrupted the stream'
        : code === MediaError.MEDIA_ERR_DECODE
          ? 'the media could not be decoded'
          : code === MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED
            ? 'this format is not supported'
            : 'playback failed';
    const message = `The browser could not play this item: ${why}.`;
    // A file that will not decode was served: there is no refusal to look for, and asking for the
    // file again would keep a direct play counted by the server for nothing.
    if (code === MediaError.MEDIA_ERR_DECODE) {
      fail(message);
      return;
    }
    // The element only says that it failed. Ask the URL (a direct play's file, or Safari's native HLS
    // playlist) why: stopped on purpose (410), at a limit (503), or for a playlist a lost session.
    const run = attempt;
    void probeMedia(src).then((r) => {
      if (destroyed || run !== attempt) return;
      if (r?.kind === 'stopped') stoppedElsewhere();
      else if (r?.kind === 'limit') refused(r.limit);
      else if (code === MediaError.MEDIA_ERR_NETWORK && isHlsUrl(src) && sessionLost(run, progress.position(), playing)) return;
      else fail(message);
    });
  }

  /** Leaving the page: report first (the media element is about to be torn down), then release. */
  function leave() {
    leftPlaying = wantsToPlay();
    progress.report(true);
    if (wireless && !destroyed) {
      heartbeat.beat(); // let Safari keep the native route; never pause/unload it on pagehide
      return;
    }
    release();
  }

  /**
   * Back from the back/forward cache: pagehide tore the stream down (leave), so start a new one where
   * it was. A first load also fires pageshow, but not with `persisted`.
   */
  function restore(e: PageTransitionEvent) {
    if (!e.persisted || destroyed) return;
    if (wireless) heartbeat.beat();
    else void start(progress.position(), leftPlaying);
  }

  function retry() {
    if (chunkFailed) {
      // A failed dynamic import stays failed until the page is reloaded; carry the position over.
      history.replaceState(null, '', href.play(item.id, progress.position()));
      location.reload();
      return;
    }
    void start(progress.position());
  }

  onMount(() => {
    const v = video!;
    el = v;
    nativeAirPlay = supportsAirPlay(v);
    v.setAttribute('x-webkit-airplay', 'allow');
    const unwatch = observeAirPlay(v, (state) => {
      const changed = wireless !== state.wireless;
      airplayAvailable = state.available;
      wireless = state.wireless;
      if (state.wireless) {
        airplayNotice = '';
        markReady();
      }
      if (!state.wireless) airplayTargetName = '';
      if (changed) {
        airplayError = '';
        heartbeat.beat();
      }
    });
    // A plain listener: it fires several times a second, and Svelte's handlers each set a timer.
    const onTimeUpdate = () => {
      progress.update();
      remotePos = progress.position();
      if (!el || el.paused || el.seeking || el.readyState < 2) return;
      if (progress.target > 0 && el.currentTime < progress.target - 3) return;
      if (el.videoWidth > 0 || wireless) {
        markReady();
        return;
      }
      // Playback is advancing with no decoded video dimensions (e.g. an unsupported video codec):
      // give the first frame a moment before failing rather than playing audio behind the loading art.
      if (noVideoSince === null || el.currentTime < noVideoSince) noVideoSince = el.currentTime;
      if (el.currentTime - noVideoSince >= 1.5) {
        fail('The browser could not play the video for this item: this format may not be supported.');
      }
    };
    v.addEventListener('timeupdate', onTimeUpdate);
    v.textTracks.addEventListener('addtrack', showNativeSubtitle);
    audioIndex = defaultAudio(item.streams);
    subKey = defaultSubtitle(item.subtitles);
    void start(startSec);
    void loadReceivers();
    initCast();
    observeCast((s) => {
      castAvailable = s.available;
      chromecast = s.connected;
    });
    const targets = setInterval(() => void loadReceivers(), 30_000);
    return () => {
      destroyed = true;
      leave();
      clearInterval(targets);
      unwatch();
      v.removeEventListener('timeupdate', onTimeUpdate);
      v.textTracks.removeEventListener('addtrack', showNativeSubtitle);
    };
  });

  /** The AirPlay targets the server found on the LAN: a TV, a Mac, a receiver (GET /api/receivers). */
  async function loadReceivers() {
    try {
      const list = await api.receivers();
      if (destroyed) return;
      receivers = list;
      if (receiverId && !list.some((r) => r.id === receiverId)) receiverId = '';
    } catch {
      // The browse is optional: Safari's own picker still works, and the page's address is used.
    }
  }

  /**
   * Offer to connect to one target of the LAN (docs/AIRPLAY.md). The picker is Safari's and works on the
   * play's own URL, so a play already routed to the target's network opens it at once, from this click.
   * A play on another address is started again for that target, and the next AirPlay opening sends it.
   */
  function connectReceiver(id: string) {
    const target = receivers.find((r) => r.id === id);
    if (!target) return;
    // Remembered before the play is routed: Safari does not say which target it opened, so this is
    // the only case in which the stage can name the TV.
    airplayTargetName = target.name;
    if (reachesTarget(playback?.url ?? '', target.base, location.host)) {
      pickAirPlay();
      return;
    }
    receiverId = target.id;
    void start(progress.position()).then(() => {
      // start() clears the notice: it is set once the play exists on the target's network.
      if (!destroyed && playback) airplayNotice = `Ready for ${target.name}: open AirPlay to connect.`;
    });
  }

  function pickAirPlay() {
    airplayError = el && showAirPlay(el) ? '' : 'AirPlay could not open. Try choosing a device again.';
  }

  // ---- the fixed remote (browsing while AirPlay owns the picture) ----
  let remotePos = $state(0);
  let remotePaused = $state(false);

  function remoteToggle() {
    if (chromecast) castToggle();
    else if (el) {
      if (el.paused) void el.play().catch(() => {});
      else el.pause();
    }
  }

  function remoteSkip(by: number) {
    if (chromecast) castSeek(remotePos + by);
    else if (el) {
      el.currentTime = Math.max(0, el.currentTime + by);
      progress.report(true);
    }
  }

  function remoteStop() {
    if (chromecast) {
      castStop();
      heartbeat.stop();
      if (castSessionId) {
        void api.deleteSession(castSessionId);
        castSessionId = undefined;
      }
    }
    onStop?.();
  }

  async function startCast() {
    castError = '';
    try {
      const at = progress.position();
      const pb = await api.playback(item.id, { profile: 'chromecast', startSec: at > 0 ? at : undefined });
      await castMedia({
        url: pb.url,
        title,
        subtitle,
        poster: artSrc(item, 'backdrop') || undefined,
        positionSec: pb.startSec ?? at,
      });
      // The picture is on the receiver: let go of the local play (its session ends with it), and take
      // over the cast's session so its heartbeat keeps the lease and its position is saved.
      release();
      castSessionId = pb.sessionId;
      if (castSessionId) heartbeat.start(castSessionId);
      chromecast = true;
      remotePos = pb.startSec ?? at;
      remotePaused = false;
    } catch (e) {
      castError = messageOf(e);
    }
  }

  // The receiver's position and pause, polled for the remote's hairline and button.
  $effect(() => {
    if (!chromecast) return;
    const t = setInterval(() => {
      remotePos = castPosition();
      remotePaused = castPaused();
    }, 1000);
    return () => clearInterval(t);
  });

  const remoteMenu = $derived<MenuItem[]>(
    [
      ...(audioTracks.length > 1
        ? audioTracks.map((a) => ({
            label: a.label,
            run: () => selectAudio(a.id),
            checked: (audioIndex ?? playback?.audioIndex) === a.id,
          }))
        : []),
      ...(subtitleTracks.length
        ? [
            { label: 'No subtitles', run: () => selectSubtitle(null), checked: subKey === null },
            ...subtitleTracks.map((s) => ({ label: s.label, run: () => selectSubtitle(s.id), checked: subKey === s.id })),
          ]
        : []),
    ],
  );

  const title = $derived(
    item.kind === 'episode'
      ? item.episodeTitle || item.title
      : item.kind === 'extra'
        ? item.extraName || item.title
        : item.title,
  );
  const subtitle = $derived(
    item.kind === 'episode'
      ? [item.show, episodeLabel(item.season, item.episode)].filter(Boolean).join(' · ')
      : item.kind === 'trailer'
        ? 'Trailer'
        : item.kind === 'extra' && item.extraType
          ? [
              EXTRA_LABELS[item.extraType]?.one ?? 'Extra',
              // A suffix-layout extra's title is its own name (docs/M14-EXTRAS.md, "Reading rules"):
              // the owner would repeat it, so it names the extra alone.
              item.title === title ? '' : item.title,
            ]
              .filter(Boolean)
              .join(' · ')
          : '',
  );
  /**
   * The picture the item's own page opens on. It stands in while the stream is prepared: on a NAS
   * the first frame takes a moment, and a black rectangle says nothing (the same art, darker).
   */
  const art = $derived(backdropImg(item));
</script>

<svelte:window onpagehide={leave} onpageshow={restore} />
<!-- iOS Safari often skips pagehide when the app is switched away from: report when the page is hidden. -->
<!-- Back in view: beat at once, so that a session lost while hidden (timers are throttled) is replaced now. -->
<svelte:document onvisibilitychange={() => (document.hidden ? progress.report(true) : heartbeat.beat())} />

<!-- How this is being played, in the top bar: the badge, and why on demand. -->
{#snippet how()}
  {#if wireless}<span class="airplay-status" role="status">Playing on AirPlay</span>{/if}
  {#if chromecast}<span class="airplay-status" role="status">Playing on Chromecast</span>{/if}
  {#if airplayNotice && !wireless}<span class="airplay-status" role="status">{airplayNotice}</span>{/if}
  {#if airplayError}<span role="alert">{airplayError}</span>{/if}
  {#if castError}<span role="alert">{castError}</span>{/if}
  {#if playback}
    <details class="why">
      <summary title="Playback details" aria-label="Playback details">
        <span class="badge">{methodLabel(playback.method)}</span>
      </summary>
      <div class="why-body panel-card">
        <p class="muted">
          video: {playback.videoAction}, audio: {playback.audioAction}
        </p>
        {#if playback.reasons.length}
          <ul>
            {#each playback.reasons as reason}<li>{reason}</li>{/each}
          </ul>
        {/if}
      </div>
    </details>
  {/if}
{/snippet}

<div class="player" class:background={!active} inert={!active}>
  <div class="frame" bind:this={frame}>
    <!-- svelte-ignore a11y_media_has_caption -->
    <video
      bind:this={video}
      playsinline
      preload="metadata"
      onloadedmetadata={onLoadedMetadata}
      onplay={onPlay}
      onpause={onPause}
      onended={onEnded}
      oncanplay={markReady}
      onplaying={markReady}
      onresize={() => {
        if (el && (el.readyState >= 3 || (!el.paused && el.readyState >= 2))) markReady();
      }}
      onerror={onVideoError}
    ></video>
    {#if art}
      <!-- The item's backdrop, dimmed, until a frame is ready; it fades out under the controls. -->
      <div class="loading-art" class:done={phase !== 'starting'} aria-hidden="true">
        <img src={art.src} srcset={art.srcset} sizes="100vw" alt="" decoding="async" />
      </div>
    {/if}
    {#if wireless && active}
      <AirPlayScreen device={airplayTargetName} />
    {/if}
    {#if video}
      <PlayerControls
        {video}
        busy={phase === 'starting'}
        {title}
        {subtitle}
        {active}
        {airplayAvailable}
        {wireless}
        {castAvailable}
        {chromecast}
        onCast={startCast}
        onAirPlay={pickAirPlay}
        receivers={airplayChoice ? receivers : []}
        onReceiver={connectReceiver}
        year={item.kind === 'movie' || item.kind === 'trailer' ? item.year || undefined : undefined}
        artwork={artSrc(item, 'backdrop')}
        duration={item.durationSec}
        {audioTracks}
        selectedAudio={audioIndex ?? playback?.audioIndex}
        subtitles={subtitleTracks}
        selectedSubtitle={subKey}
        onSelectAudio={selectAudio}
        onSelectSubtitle={selectSubtitle}
        onClose={() => goBack()}
        info={how}
      />
    {/if}
    {#if limit && (phase === 'limit' || phase === 'starting')}
      <div class="overlay limit">
        <PlayLimit {limit} auto={limitAuto} busy={phase === 'starting'} onRetry={retryLimit} />
      </div>
    {:else if phase === 'stopped'}
      <div class="overlay stopped" role="alert">
        <strong>Stopped from another device</strong>
        <span>Someone stopped this video from another device. It won't start again on its own.</span>
        <button class="btn primary" onclick={() => void start(progress.position())}>Play again</button>
      </div>
    {:else if phase === 'error'}
      <div class="overlay" role="alert">
        <strong>Cannot play this item</strong>
        <span>{error}</span>
        <button class="btn" onclick={retry}>Retry</button>
      </div>
    {/if}
  </div>
</div>

{#if !active && (wireless || chromecast)}
  <div class="remote panel-card" aria-label={chromecast ? 'Chromecast playback' : 'AirPlay playback'}>
    <span class="remote-name truncate">{chromecast ? 'Chromecast' : 'AirPlay'}{airplayTargetName && !chromecast ? ` · ${airplayTargetName}` : ''}</span>
    <button class="btn icon" onclick={() => remoteSkip(-10)} aria-label="Back 10 seconds"><Icon name="back10" /></button>
    <button class="btn icon" onclick={remoteToggle} aria-label={remotePaused ? 'Play' : 'Pause'}><Icon name={remotePaused ? 'play' : 'pause'} /></button>
    <button class="btn icon" onclick={() => remoteSkip(10)} aria-label="Forward 10 seconds"><Icon name="fwd10" /></button>
    <div class="remote-progress" aria-hidden="true">
      <span style:width="{item.durationSec ? (remotePos / item.durationSec) * 100 : 0}%"></span>
    </div>
    <span class="remote-clock tabular">{formatClock(remotePos)}</span>
    {#if remoteMenu.length}<Menu items={remoteMenu} text="Audio & subtitles" />{/if}
    <!-- Like other back links, this fixed controller is not a library scroll anchor. -->
    <a class="btn back" href={href.play(item.id)}>Controls</a>
    <button class="btn" onclick={remoteStop}>Disconnect</button>
  </div>
{/if}

<style>
  /* The whole of the host (Play: the window); the picture letterboxed on black. */
  .player,
  .frame {
    position: absolute;
    inset: 0;
  }
  .player.background {
    position: fixed;
    inset: auto;
    width: 1px;
    height: 1px;
    overflow: hidden;
    opacity: 0;
    pointer-events: none;
  }
  .remote {
    position: fixed;
    z-index: var(--z-player);
    bottom: calc(var(--chip-gap) + env(safe-area-inset-bottom));
    left: var(--gutter);
    right: var(--gutter);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--chip-gap);
    padding: var(--gutter-player);
  }
  /* The tab bar is only on phones: the bar leaves room for it below 600 px, none above. */
  @media (max-width: 600px) {
    .remote {
      bottom: calc(var(--tabbar-h) + var(--chip-gap) + env(safe-area-inset-bottom));
    }
  }
  .remote,
  .why-body {
    box-shadow: var(--shadow-popover);
  }
  .remote-name {
    flex: 1;
    min-width: 0;
    font-weight: var(--fw-semibold);
  }
  .remote-progress {
    position: relative;
    flex: 1;
    min-width: 4rem;
    height: 4px;
    border-radius: var(--radius-xs);
    background: var(--fill-track);
    overflow: hidden;
  }
  .remote-progress span {
    position: absolute;
    inset: 0 auto 0 0;
    background: var(--tint);
  }
  .remote-clock {
    font-size: var(--fs-xs);
    color: var(--text-muted);
  }
  .airplay-status {
    font-size: var(--fs-sm);
    color: var(--text-dim);
  }
  .frame {
    background: var(--surface-video);
    overflow: hidden;
  }
  video {
    width: 100%;
    height: 100%;
    display: block;
    background: var(--surface-video);
    object-fit: contain;
  }
  video::cue {
    font-family: var(--font-sans);
    font-size: var(--fs-subtitle);
    font-weight: var(--fw-medium-2);
    color: var(--text-cue);
    background-color: var(--scrim-player-strong);
    line-height: var(--lh-compact);
  }
  /* The item's own art, dimmed, while its stream is prepared: a picture rather than a black
     rectangle. Above the picture (the element is still empty then) and under the controls. */
  .loading-art {
    position: absolute;
    inset: 0;
    pointer-events: none;
    opacity: 1;
    transition: opacity var(--motion-fade) var(--ease);
  }
  .loading-art.done {
    opacity: 0;
  }
  .loading-art img {
    width: 100%;
    height: 100%;
    display: block;
    object-fit: cover;
    filter: brightness(var(--dim-loading-art));
  }
  .overlay {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--space-0600);
    padding: var(--space-1000);
    text-align: center;
    background: var(--scrim-player);
  }
  .overlay strong {
    color: var(--danger);
  }
  .overlay.stopped strong {
    color: var(--text);
    font-size: var(--fs-xl);
  }
  .overlay.limit {
    justify-content: safe center;
    overflow-y: auto;
    background: var(--scrim-player-strong);
  }
  .why {
    flex: none;
    font-size: var(--fs-sm);
  }
  .why summary {
    cursor: pointer;
    display: flex;
    align-items: center;
    gap: var(--space-0600);
  }
  .why-body {
    position: absolute;
    top: 100%;
    right: max(var(--gutter-player), env(safe-area-inset-right));
    max-width: min(26rem, calc(100vw - 2rem));
    padding: var(--space-0600) var(--space-0800);
  }
  .why p,
  .why ul {
    margin: 0;
  }
  .why ul {
    margin-top: var(--space-0400);
    padding-left: var(--space-1200);
    color: var(--text-muted);
  }

</style>
