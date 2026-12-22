// Hide spoilers (Settings → You → Playback): pictures, and with "all" the
// descriptions, titles and chapter names, of episodes a person hasn't
// watched yet. A person can reveal one episode at a time; what they reveal
// stays revealed until the page is reloaded.

import { useQuery } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'
import { api, type Item } from './api'
import i18n from './i18n'

export type SpoilerMode = 'off' | 'pictures' | 'all'

/** What to hide of an item. */
export type Hidden = { picture: boolean; text: boolean }

const shown: Hidden = { picture: false, text: false }

/** What of an item a person who chose mode hides: only an episode they
 * haven't watched, and not one they revealed. */
export function hiddenOf(item: Pick<Item, 'id' | 'kind' | 'played'> | undefined, mode: SpoilerMode | string | undefined, revealedIds: ReadonlySet<number>): Hidden {
  if (!item || item.kind !== 'episode' || item.played || revealedIds.has(item.id)) return shown
  if (mode === 'all') return { picture: true, text: true }
  if (mode === 'pictures') return { picture: true, text: false }
  return shown
}

/** Whether an episode's picture of this type is its own (a still from it),
 * not one borrowed from its show, which gives nothing away. */
export function ownPicture(item: Pick<Item, 'kind' | 'hasPoster' | 'hasBackdrop'>, type: 'poster' | 'backdrop'): boolean {
  return item.kind === 'episode' && !!(type === 'poster' ? item.hasPoster : item.hasBackdrop)
}

/** The title an episode goes by while its own is hidden: "Episode 7". */
export function hiddenTitle(item: Pick<Item, 'index'>): string {
  return item.index != null ? i18n.t('spoilers.episodeN', { n: item.index }) : i18n.t('spoilers.episode')
}

let revealedIds = new Set<number>()
const listeners = new Set<() => void>()

/** Shows one episode's pictures and words, until the page reloads. */
export function reveal(id: number) {
  revealedIds = new Set(revealedIds).add(id)
  listeners.forEach((l) => l())
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

/** The person's choice for hiding spoilers. */
export function useSpoilerMode(): SpoilerMode {
  const { data } = useQuery({ queryKey: ['playback'], queryFn: api.playback, staleTime: 60_000, retry: false })
  return (data?.spoilers as SpoilerMode | undefined) ?? 'off'
}

/** What to hide of an item, with a way to reveal it and the title it goes
 * by meanwhile. */
export function useSpoiler(item: Item | undefined) {
  const mode = useSpoilerMode()
  const ids = useSyncExternalStore(subscribe, () => revealedIds)
  const hidden = hiddenOf(item, mode, ids)
  return {
    ...hidden,
    /** Whether to blur the item's picture of a type: only its own. */
    blur: (type: 'poster' | 'backdrop') => hidden.picture && !!item && ownPicture(item, type),
    title: item && hidden.text ? hiddenTitle(item) : item?.title ?? '',
    reveal: () => item && reveal(item.id),
  }
}
