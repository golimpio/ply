// The Collections section on a film and on a show renders each collection as a 2:3 poster card.
import '../app.css';
import { flushSync, mount, unmount } from 'svelte';
import { describe, expect, it } from 'vitest';
import type { CollectionRef } from '../lib/api';
import CollectionsSection from './CollectionsSection.svelte';

function render(...items: Partial<CollectionRef>[]) {
  const target = document.body.appendChild(document.createElement('div'));
  const collections: CollectionRef[] = items.map((c, i) => ({
    id: c.id ?? i + 1,
    name: c.name ?? `Collection ${i + 1}`,
    poster: c.poster,
    backdrop: c.backdrop,
    count: c.count,
  }));
  const component = mount(CollectionsSection, { target, props: { collections } });
  flushSync();
  return {
    target,
    heading: target.querySelector<HTMLHeadingElement>('#collections-title'),
    grid: target.querySelector<HTMLUListElement>('.collections-grid'),
    cards: [...target.querySelectorAll<HTMLAnchorElement>('a.card.poster')],
    close() {
      unmount(component);
      target.remove();
    },
  };
}

describe('CollectionsSection poster cards', () => {
  it('renders collections as 2:3 poster cards with title, link and optional title count', () => {
    const { heading, grid, cards, close } = render(
      { id: 9, name: 'Lemmy Caution Series', poster: '/api/images/tmdb/w500/p9.jpg', count: 1 },
      { id: 12, name: 'The Mann Collection', count: 3 },
    );
    try {
      expect(heading?.textContent).toBe('Collections');
      expect(grid).not.toBeNull();
      expect(getComputedStyle(grid!).display).toBe('grid');
      expect(cards).toHaveLength(2);
      expect(cards[0].getAttribute('href')).toBe('#/collection/9');
      expect(cards[0].textContent).toContain('Lemmy Caution Series');
      expect(cards[0].textContent).toContain('1 title');
      expect(cards[1].textContent).toContain('3 titles');
      const rect = cards[0].querySelector('.frame')!.getBoundingClientRect();
      expect(rect.height).toBeGreaterThan(rect.width);
    } finally {
      close();
    }
  });

  it('uses singular Collection heading for one item and renders nothing when empty', () => {
    const one = render({ id: 4, name: 'Lemmy Caution Series', count: 1 });
    try {
      expect(one.heading?.textContent).toBe('Collection');
      expect(one.cards).toHaveLength(1);
    } finally {
      one.close();
    }

    const empty = render();
    try {
      expect(empty.heading).toBeNull();
      expect(empty.cards).toHaveLength(0);
    } finally {
      empty.close();
    }
  });
});
