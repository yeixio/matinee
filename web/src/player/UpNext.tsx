import { Play, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { Item } from '../api'
import { Artwork } from '../components/Artwork'
import { episodeCode } from '../format'
import { COUNTDOWN_SECONDS } from './autoplay'
import { useSpoiler } from '../spoilers'

export type UpNextMode = 'countdown' | 'still' | 'similar' | 'picks'

// The card in the corner when an episode's credits start: the next episode
// counting down, "Still watching?" after a few in a row, or after a show's
// last episode a similar title.
export function UpNextCard({
  mode,
  item,
  left,
  onPlay,
  onCancel,
  lifted,
}: {
  mode: Exclude<UpNextMode, 'picks'>
  item: Item
  left: number // seconds, while counting down
  onPlay: () => void
  onCancel: () => void
  lifted: boolean // the player's controls are showing
}) {
  const { t } = useTranslation()
  const heading = { countdown: t('upNext.upNext'), still: t('upNext.stillWatching'), similar: t('upNext.youMightLike') }[mode]
  const spoiler = useSpoiler(item)
  const sub = item.kind === 'episode' ? `${episodeCode(item.seasonIndex, item.index)} · ${spoiler.title}` : item.year ? String(item.year) : ''
  const title = item.kind === 'episode' ? item.showTitle || spoiler.title : item.title
  return (
    <div
      role="dialog"
      aria-label={heading}
      className={`absolute end-4 z-10 w-[min(20rem,calc(100%-2rem))] overflow-hidden rounded-xl bg-black/85 shadow-2xl ring-1 ring-white/10 backdrop-blur transition-[bottom] duration-300 md:end-8 ${
        lifted ? 'bottom-32' : 'bottom-8'
      }`}
      onClick={(e) => e.stopPropagation()}
    >
      {/* Phones keep to the words, so the card doesn't cover the picture. */}
      <div className="relative hidden sm:block">
        <Artwork item={item} type={item.kind === 'episode' ? 'poster' : 'backdrop'} className="aspect-video w-full" label={false} blur={spoiler.blur(item.kind === 'episode' ? 'poster' : 'backdrop')} />
        {mode === 'countdown' && (
          <div className="absolute inset-x-0 bottom-0 h-1 bg-white/20">
            <div
              className="h-full bg-accent transition-[width] duration-1000 ease-linear"
              style={{ width: `${(left / COUNTDOWN_SECONDS) * 100}%` }}
            />
          </div>
        )}
      </div>
      <div className="space-y-3 p-4">
        <div>
          <div className="text-xs font-semibold tracking-wide text-accent uppercase">{heading}</div>
          <div className="mt-1 truncate font-semibold">{title}</div>
          {sub && <div className="truncate text-sm text-white/70">{sub}</div>}
          {mode === 'countdown' && (
            <div className="mt-1 text-sm text-white/60 tabular-nums sm:hidden" aria-hidden>
              <div className="mb-2 h-1 overflow-hidden rounded-full bg-white/20">
                <div className="h-full bg-accent transition-[width] duration-1000 ease-linear" style={{ width: `${(left / COUNTDOWN_SECONDS) * 100}%` }} />
              </div>
            </div>
          )}
          {mode === 'countdown' && (
            <div className="mt-1 text-sm text-white/60 tabular-nums" aria-live="polite">
              {t('upNext.playingIn', { seconds: left })}
            </div>
          )}
        </div>
        <div className="flex gap-2">
          <button
            autoFocus
            onClick={onPlay}
            className="inline-flex h-10 flex-1 items-center justify-center gap-2 rounded-lg bg-accent px-4 text-sm font-semibold text-on-accent hover:bg-accent-strong"
          >
            <Play className="size-4 fill-current" />
            {{ countdown: t('upNext.playNow'), still: t('upNext.keepWatching'), similar: t('upNext.haveALook') }[mode]}
          </button>
          <button
            onClick={onCancel}
            className="inline-flex h-10 items-center justify-center gap-2 rounded-lg bg-white/10 px-4 text-sm hover:bg-white/15"
          >
            {mode === 'similar' ? <X className="size-4" /> : null}
            {mode === 'similar' ? t('close') : mode === 'still' ? t('upNext.stop') : t('cancel')}
          </button>
        </div>
      </div>
    </div>
  )
}

// The card at a movie's end credits (or a show's last episode's): a few
// titles from the library, the first large with Have a look and Close, the
// rest as a small row of posters. Nothing plays by itself; picking one opens
// its page. Phones keep to the first, so the card doesn't cover the picture.
export function PicksCard({
  picks,
  onOpen,
  onClose,
  lifted,
  raised,
}: {
  picks: Item[]
  onOpen: (pick: Item) => void
  onClose: () => void
  lifted: boolean // the player's controls are showing
  raised: boolean // Skip credits shows under it
}) {
  const { t } = useTranslation()
  const [first, ...rest] = picks
  const heading = t('upNext.youMightLike')
  const bottom = raised ? (lifted ? 'bottom-48' : 'bottom-24') : lifted ? 'bottom-32' : 'bottom-8'
  return (
    <div
      role="dialog"
      aria-label={heading}
      data-testid="picks"
      className={`absolute end-4 z-10 w-[min(22rem,calc(100%-2rem))] overflow-hidden rounded-xl bg-black/85 shadow-2xl ring-1 ring-white/10 backdrop-blur transition-[bottom] duration-300 md:end-8 ${bottom}`}
      onClick={(e) => e.stopPropagation()}
    >
      <button className="relative hidden w-full sm:block" onClick={() => onOpen(first)} tabIndex={-1} aria-hidden>
        <Artwork item={first} type="backdrop" className="aspect-video w-full" label={false} />
      </button>
      <div className="space-y-3 p-4">
        <div>
          <div className="text-xs font-semibold tracking-wide text-accent uppercase">{heading}</div>
          <div className="mt-1 truncate font-semibold">{first.title}</div>
          {first.year ? <div className="truncate text-sm text-white/70">{first.year}</div> : null}
        </div>
        <div className="flex gap-2">
          <button
            autoFocus
            onClick={() => onOpen(first)}
            className="inline-flex h-10 flex-1 items-center justify-center gap-2 rounded-lg bg-accent px-4 text-sm font-semibold text-on-accent hover:bg-accent-strong"
          >
            {t('upNext.haveALook')}
          </button>
          <button
            onClick={onClose}
            className="inline-flex h-10 items-center justify-center gap-2 rounded-lg bg-white/10 px-4 text-sm hover:bg-white/15"
          >
            <X className="size-4" />
            {t('close')}
          </button>
        </div>
        {rest.length > 0 && (
          <ul className="hidden grid-cols-5 gap-2 sm:grid">
            {rest.slice(0, 5).map((pick) => (
              <li key={pick.id}>
                <button
                  onClick={() => onOpen(pick)}
                  title={pick.title}
                  aria-label={pick.year ? `${pick.title} (${pick.year})` : pick.title}
                  className="block w-full overflow-hidden rounded-md ring-1 ring-white/10 hover:ring-white/50 focus-visible:ring-2 focus-visible:ring-accent focus-visible:outline-none"
                >
                  <Artwork item={pick} type="poster" className="aspect-[2/3] w-full" label={false} />
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}
