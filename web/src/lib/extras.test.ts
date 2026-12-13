import { describe, expect, it } from 'vitest';
import type { LocalExtra } from './api';
import { EXTRA_LABELS, groupExtras, seasonLabel } from './extras';

const extra = (itemId: number, type: LocalExtra['type'], name = `e${itemId}`): LocalExtra => ({
  itemId,
  name,
  type,
  durationSec: 60,
});

describe('groupExtras', () => {
  it('groups the server’s list by type, keeping its order', () => {
    const list = [extra(1, 'featurette', 'A'), extra(2, 'featurette', 'B'), extra(3, 'other', 'C')];
    expect(groupExtras(list)).toEqual([
      { type: 'featurette', label: 'Featurettes', items: [list[0], list[1]] },
      { type: 'other', label: 'Other extras', items: [list[2]] },
    ]);
  });
  it('gives one group per type present, even when the list interleaves them', () => {
    const list = [extra(1, 'featurette', 'A'), extra(2, 'other', 'C'), extra(3, 'featurette', 'B')];
    expect(groupExtras(list)).toEqual([
      { type: 'featurette', label: 'Featurettes', items: [list[0], list[2]] },
      { type: 'other', label: 'Other extras', items: [list[1]] },
    ]);
  });
  it('has no groups for no extras', () => {
    expect(groupExtras([])).toEqual([]);
  });
  it('falls back to the other label for a type it does not know', () => {
    // A newer server's type, or an older page: a group rather than a thrown error.
    const list = [{ ...extra(1, 'other', 'A'), type: 'mystery' as LocalExtra['type'] }];
    expect(groupExtras(list)).toEqual([{ type: 'mystery', label: 'Other extras', items: [list[0]] }]);
  });
});

describe('seasonLabel', () => {
  it('is empty without a season', () => {
    expect(seasonLabel()).toBe('');
    expect(seasonLabel(undefined)).toBe('');
  });
  it('names Specials and a numbered season', () => {
    expect(seasonLabel(0)).toBe('Specials');
    expect(seasonLabel(3)).toBe('Season 3');
  });
});

describe('EXTRA_LABELS', () => {
  it('labels each type in both forms', () => {
    expect(EXTRA_LABELS.featurette).toEqual({ group: 'Featurettes', one: 'Featurette' });
    expect(EXTRA_LABELS.behindthescenes).toEqual({ group: 'Behind the scenes', one: 'Behind the scenes' });
    expect(EXTRA_LABELS.deleted).toEqual({ group: 'Deleted scenes', one: 'Deleted scene' });
    expect(EXTRA_LABELS.interview).toEqual({ group: 'Interviews', one: 'Interview' });
    expect(EXTRA_LABELS.scene).toEqual({ group: 'Scenes', one: 'Scene' });
    expect(EXTRA_LABELS.short).toEqual({ group: 'Shorts', one: 'Short' });
    expect(EXTRA_LABELS.other).toEqual({ group: 'Other extras', one: 'Extra' });
  });
});
