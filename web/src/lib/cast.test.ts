// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';

// The Cast SDK's globals, mocked with what castMedia touches. The created MediaInfo, LoadRequest and
// metadata are recorded so the test can read back what the sender set on them (the SDK's own shape).
function installMock() {
  const created: { info?: { url: string; contentType: string; hlsSegmentFormat: string; metadata: { title: string } }; req?: { currentTime: number; autoplay: boolean } } = {};
  const session = { loadMedia: vi.fn(async () => {}), endSession: vi.fn() };
  const context = { setOptions: vi.fn(), requestSession: vi.fn(async () => session), getCurrentSession: vi.fn(() => session), getCastState: vi.fn(() => 1), addEventListener: vi.fn() };

  class MediaInfo {
    hlsSegmentFormat = '';
    metadata = { title: '', subtitle: '', images: [] as { url: string }[] };
    constructor(public url: string, public contentType: string) {
      created.info = this;
    }
  }
  class LoadRequest {
    currentTime = 0;
    autoplay = false;
    constructor(_media: unknown) {
      created.req = this;
    }
  }
  class RemotePlayer {
    isPaused = true;
    currentTime = 0;
    isMediaLoaded = false;
  }
  class RemotePlayerController {
    playOrPause() {}
    seek() {}
  }

  window.cast = {
    framework: {
      CastContext: { getInstance: () => context },
      CastContextEventType: { CAST_STATE_CHANGED: 'caststatechanged', SESSION_STATE_CHANGED: 'sessionstatechanged' },
      CastState: { NO_DEVICES_AVAILABLE: 0 },
      RemotePlayer,
      RemotePlayerController,
    },
    media: {
      HlsSegmentFormat: { FMP4: 'fmp4' },
      MediaInfo,
      LoadRequest,
      GenericMediaMetadata: class {
        title = '';
        subtitle = '';
        images = [] as { url: string }[];
      },
    },
  } as never;
  return { created, session, context };
}

async function freshCast() {
  vi.resetModules();
  return import('./cast');
}

afterEach(() => {
  vi.restoreAllMocks();
  delete (window as { cast?: unknown }).cast;
});

describe('castMedia', () => {
  it('marks the HLS segments fMP4 and starts where the play left off', async () => {
    const { created, session, context } = installMock();
    const cast = await freshCast();

    await cast.castMedia({ url: 'http://host/api/sessions/1/index.m3u8', title: 'Film', positionSec: 42 });

    // The Default Media Receiver reads HLS segments as MPEG-TS unless the sender says fmp4.
    expect(created.info?.hlsSegmentFormat).toBe('fmp4');
    expect(created.info?.contentType).toBe('application/x-mpegURL');
    expect(created.req?.currentTime).toBe(42);
    expect(created.req?.autoplay).toBe(true);
    expect(created.info?.metadata.title).toBe('Film');
    expect(session.loadMedia).toHaveBeenCalledOnce();
    expect(context.requestSession).toHaveBeenCalledOnce();
  });
});
