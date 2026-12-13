// A title's extras as its page shows them (docs/M14-EXTRAS.md): the server sends one flat list,
// sorted by type, and the page groups it under the type's label. The season label is lib/format's.
import type { ExtraType, LocalExtra } from './api';

export { seasonLabel } from './format';

/** What each type is called: the group's heading, and one extra of it (the player's "Extra · Sherlock"). */
export const EXTRA_LABELS: Record<ExtraType, { group: string; one: string }> = {
  featurette: { group: 'Featurettes', one: 'Featurette' },
  behindthescenes: { group: 'Behind the scenes', one: 'Behind the scenes' },
  deleted: { group: 'Deleted scenes', one: 'Deleted scene' },
  interview: { group: 'Interviews', one: 'Interview' },
  scene: { group: 'Scenes', one: 'Scene' },
  short: { group: 'Shorts', one: 'Short' },
  other: { group: 'Other extras', one: 'Extra' },
};

export interface ExtraGroup {
  type: ExtraType;
  label: string;
  items: LocalExtra[];
}

/**
 * The server's list as one group per type present, in the order it sent them (its order is the
 * types' own, so the groups come out in that order too).
 */
export function groupExtras(list: LocalExtra[]): ExtraGroup[] {
  const groups: ExtraGroup[] = [];
  const byType = new Map<ExtraType, ExtraGroup>();
  for (const extra of list) {
    let group = byType.get(extra.type);
    if (!group) {
      group = { type: extra.type, label: EXTRA_LABELS[extra.type]?.group ?? 'Other extras', items: [] };
      byType.set(extra.type, group);
      groups.push(group);
    }
    group.items.push(extra);
  }
  return groups;
}
