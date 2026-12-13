import { describe, expect, it } from 'vitest';
import {
  endsAtLabel,
  episodeLabel,
  formatAudioTrack,
  formatVideoSpec,
  isExternalSubtitle,
  seasonCode,
  subtitleDetails,
  subtitleFormatLabel,
  trackFlags,
} from './format';

// Mutants caught: seasonCode without padding ("S1"), episodeLabel dropping its season code.
describe('seasonCode', () => {
  it('writes the season as the episode codes do', () => {
    expect(seasonCode(1)).toBe('S01');
    expect(seasonCode(12)).toBe('S12');
    expect(seasonCode(0)).toBe('S00');
    expect(episodeLabel(3, 7)).toBe('S03E07');
    expect(episodeLabel(3, 7).startsWith(seasonCode(3))).toBe(true);
  });
});

describe('formatVideoSpec', () => {
  it('classifies scope 1920x800 as 1080p rather than 800p', () => {
    expect(formatVideoSpec({ width: 1920, height: 800, videoCodec: 'h264' })).toBe('1080p (H.264)');
  });

  it('includes HDR classification and codec when present', () => {
    expect(formatVideoSpec({ width: 3840, height: 1600, hdr: 'hdr10', videoCodec: 'hevc' })).toBe('4K HDR10 (HEVC)');
  });
});

describe('formatAudioTrack', () => {
  it('formats language, codec, channels, and stream title', () => {
    expect(
      formatAudioTrack({
        language: 'rus',
        codec: 'eac3',
        channels: 6,
        title: 'RGB [Bravo Records Georgia]',
      }),
    ).toBe('Russian (E-AC-3 5.1 · RGB [Bravo Records Georgia])');
  });

  it('avoids repeating the language name when the stream title equals it', () => {
    expect(formatAudioTrack({ language: 'eng', codec: 'eac3', channels: 6, title: 'English' })).toBe(
      'English (E-AC-3 5.1)',
    );
  });
});

describe('subtitleFormatLabel', () => {
  it('maps ffprobe codec names and extensions to concise uppercase labels', () => {
    expect(subtitleFormatLabel('subrip')).toBe('SRT');
    expect(subtitleFormatLabel('hdmv_pgs_subtitle')).toBe('PGS');
    expect(subtitleFormatLabel('webvtt')).toBe('VTT');
    expect(subtitleFormatLabel('dvd_subtitle')).toBe('DVD');
    expect(subtitleFormatLabel('ass')).toBe('ASS');
    expect(subtitleFormatLabel('SubRip')).toBe('SRT');
  });

  it('uppercases unknown formats and returns empty string for blank input', () => {
    expect(subtitleFormatLabel('eia_608')).toBe('EIA_608');
    expect(subtitleFormatLabel('')).toBe('');
    expect(subtitleFormatLabel(undefined)).toBe('');
  });
});

describe('isExternalSubtitle', () => {
  it('detects sidecar tracks by external flag or ext key prefix', () => {
    expect(isExternalSubtitle({ key: '3', external: false })).toBe(false);
    expect(isExternalSubtitle({ key: 'ext0', external: true })).toBe(true);
    expect(isExternalSubtitle({ key: 'ext1' })).toBe(true);
  });
});

describe('subtitleDetails', () => {
  it('describes embedded text, embedded image burn-in, and sidecar subtitles', () => {
    expect(subtitleDetails({ key: '2', image: false })).toBe('embedded');
    expect(subtitleDetails({ key: '3', image: true })).toBe('embedded, burned in when selected');
    expect(subtitleDetails({ key: 'ext0', image: false, external: true })).toBe('sidecar');
  });
});

describe('trackFlags', () => {
  it('joins default and forced flags', () => {
    expect(trackFlags({ default: true, forced: true })).toBe('default, forced');
    expect(trackFlags({ default: true })).toBe('default');
    expect(trackFlags({ forced: true })).toBe('forced');
    expect(trackFlags({})).toBe('');
  });
});

describe('endsAtLabel', () => {
  it('names the wall-clock time a duration ends at, and nothing for none', () => {
    const now = new Date(2026, 0, 1, 22, 0, 0); // 22:00
    expect(endsAtLabel(3600, now)).toBe('Ends 23:00');
    expect(endsAtLabel(540, now)).toBe('Ends 22:09');
    expect(endsAtLabel(0, now)).toBe('');
    expect(endsAtLabel(-60, now)).toBe('');
  });
});
