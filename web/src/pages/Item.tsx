import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, CheckCheck, ChevronRight, ImageOff, Info, LoaderCircle, Play, Shuffle } from 'lucide-react'
import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { api, pendingRefetch, type Item, type ItemDetail, type User } from '../api'
import { ItemQuality, ReportProblem } from '../components/Arr'
import { OtherCopies } from '../components/BoxOffice'
import { Artwork } from '../components/Artwork'
import { AddEmulatorButton } from '../components/GameStreamingSettings'
import { FileDetailsButton, Languages, QualityBadges } from '../components/MediaInfo'
import { PosterGrid } from '../components/Card'
import { AddToCollectionButton } from '../components/Collections'
import { ExtrasRow } from '../components/Extras'
import { EditDetailsButton } from '../components/EditDetails'
import { FixMatchButton } from '../components/MatchPicker'
import { CastRows, KeyPeople, MoreDetailsButton } from '../components/Credits'
import { RelatedRows } from '../components/Related'
import { Scores } from '../components/Scores'
import { StarRating } from '../components/StarRating'
import { TrailerButton } from '../components/Trailer'
import { Button, EmptyState, Spinner } from '../components/ui'
import { WatchListButton } from '../components/WatchListButton'
import { RevealButton } from '../components/Spoiler'
import { useSpoiler } from '../spoilers'
import { useVersion, VersionPicker } from '../components/Versions'
import { clock, duration, progressFraction, ratingLabel, seasonTitle } from '../format'
import { genreName } from '../people'
import { shuffleLink } from '../player/shuffle'
import { AlbumPage, ArtistPage } from './MusicItem'
import { AuthorPage, BookPage } from './BookItem'
import { EpisodePage, PodcastPage } from './PodcastItem'

export default function ItemPage() {
  const id = Number(useParams().id)
  const { t } = useTranslation()
  const { data: item, isPending, isError } = useQuery({
    queryKey: ['item', id],
    queryFn: () => api.item(id),
    refetchInterval: (q) => pendingRefetch(q.state.data && [q.state.data]),
  })
  const { data: children } = useQuery({
    queryKey: ['children', id],
    queryFn: () => api.children(id),
    enabled: !!item && !item.playable,
    refetchInterval: (q) => pendingRefetch(q.state.data),
  })

  // An old bookmark, or a link to something since removed.
  if (isError) return <EmptyState title={t('item.notFound')}>{t('collection.notFoundHint')}</EmptyState>
  if (isPending || !item) {
    return (
      <div className="grid h-[50vh] place-items-center">
        <Spinner />
      </div>
    )
  }
  if (item.kind === 'album') return <AlbumPage item={item} tracks={children} />
  if (item.kind === 'artist') return <ArtistPage item={item} albums={children} />
  if (item.kind === 'book') return <BookPage item={item} />
  if (item.kind === 'author') return <AuthorPage item={item} books={children} />
  if (item.kind === 'podcast') return <PodcastPage item={item} episodes={children} />
  if (item.kind === 'podcastEpisode') return <EpisodePage item={item} />
  // A song opens its album, and a book's part its book.
  if ((item.kind === 'track' || item.kind === 'part') && item.parentId) return <Navigate to={`/item/${item.parentId}`} replace />

  return (
    <div className="animate-fade space-y-10">
      <Header item={item} kids={children} />
      {/* relative keeps the list above the header's absolutely positioned backdrop */}
      {children && (
        <div className="relative">
          <Children item={item} items={children} />
        </div>
      )}
      <div className="relative space-y-10">
        <ExtrasRow item={item} />
        <CastRows item={item} />
        <RelatedRows item={item} />
      </div>
    </div>
  )
}

function Breadcrumbs({ parents }: { parents: Item[] }) {
  if (parents.length === 0) return null
  return (
    <nav className="flex flex-wrap items-center gap-1 text-sm text-muted">
      {parents.map((p) => (
        <span key={p.id} className="flex items-center gap-1">
          <Link to={`/item/${p.id}`} className="hover:text-text">
            {seasonTitle(p)}
          </Link>
          <ChevronRight className="size-4 text-faint rtl:-scale-x-100" />
        </span>
      ))}
    </nav>
  )
}

function Header({ item, kids }: { item: ItemDetail; kids?: Item[] }) {
  const { t } = useTranslation()
  const { data: me } = useQuery<User>({ queryKey: ['me'], queryFn: api.me, staleTime: Infinity })
  const resume = !!item.positionMs && !item.played
  // A title with several files plays the one picked, or the one that suits this screen.
  const [version, pickVersion] = useVersion(item)
  // ?fix=match opens the match picker, as from a "wrong title" problem report.
  const [params, setParams] = useSearchParams()
  const fixing = params.get('fix') === 'match'
  const setFixing = (on: boolean) =>
    setParams(
      (p) => {
        if (on) p.set('fix', 'match')
        else p.delete('fix')
        return p
      },
      { replace: true },
    )
  // An episode's or season's match is its show's.
  const show = item.kind === 'episode' || item.kind === 'season' ? item.parents.find((p) => p.kind === 'show') : undefined
  // Next up in a season: the episode in progress, else the first unwatched one.
  const firstUnwatched =
    kids?.find((c) => c.playable && !c.played && !!c.positionMs) ?? kids?.find((c) => c.playable && !c.played)

  const spoiler = useSpoiler(item)
  const d = item.details
  const facts = [
    item.year,
    d?.certification,
    item.durationMs && duration(item.durationMs),
    item.rating ? `★ ${ratingLabel(item.rating)}` : '',
    d?.genres?.slice(0, 3).map(genreName).join(', '),
  ].filter(Boolean)

  return (
    <section className="relative -mx-4 -mt-4 md:-mx-8 md:-mt-8">
      {item.hasBackdrop || item.kind === 'episode' || item.kind === 'season' ? (
        <div className="absolute inset-x-0 top-0 h-[70vh] max-h-[640px] overflow-hidden">
          <Artwork item={item} type="backdrop" label={false} blur={spoiler.blur('backdrop')} className="size-full opacity-50" />
          <div className="absolute inset-0 bg-gradient-to-t from-ink via-ink/70 to-ink/20" />
        </div>
      ) : (
        <div className="absolute inset-x-0 top-0 h-96 bg-gradient-to-b from-raised to-ink" />
      )}

      <div className="relative flex flex-col gap-6 px-4 pt-8 sm:flex-row sm:items-end md:gap-10 md:px-8 md:pt-24">
        <Artwork
          item={item}
          type="poster"
          blur={spoiler.blur('poster')}
          className={`w-40 shrink-0 rounded-xl shadow-2xl shadow-black/60 ring-1 ring-text/10 md:w-56 ${
            item.kind === 'episode' ? 'aspect-video w-64 md:w-96' : 'aspect-[2/3]'
          }`}
        />
        <div className="min-w-0 flex-1 space-y-4 pb-1">
          <Breadcrumbs parents={item.parents} />
          <h1 className="text-3xl font-semibold md:text-5xl">{spoiler.text ? spoiler.title : seasonTitle(item)}</h1>
          {(spoiler.blur('poster') || spoiler.text) && <RevealButton onReveal={spoiler.reveal} className="w-fit" />}
          {facts.length > 0 && (
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted">
              {facts.map((f, i) => (
                <span key={i}>{f}</span>
              ))}
              {item.played && (
                <span className="flex items-center gap-1 text-accent">
                  <Check className="size-4" /> {t('common:watched.watched')}
                </span>
              )}
            </div>
          )}
          <Scores item={item} />
          <QualityBadges item={item} />
          <Languages item={item} />
          {d?.tagline && item.overview && <p className="max-w-3xl text-text/70 italic">{d.tagline}</p>}
          {item.overview ? (
            !spoiler.text && <p className="max-w-3xl leading-relaxed text-text/85">{item.overview}</p>
          ) : (
            item.pending && (
              <p className="flex items-center gap-2 text-sm text-muted">
                <LoaderCircle className="size-4 animate-spin" /> {t('artwork.fetching')}
              </p>
            )
          )}

          <KeyPeople item={item} />
          <Facts item={item} />
          {item.noEmulator && <NoEmulator item={item} user={me} />}

          <div className="flex flex-wrap gap-3">
            {item.playable && !item.noEmulator && (
              <Link to={version ? `/watch/${version.id}?v=1` : `/watch/${item.id}`}>
                <Button variant="primary" icon={<Play className="size-4 fill-current" />}>
                  {resume ? t('item.resumeFrom', { time: clock(item.positionMs! / 1000) }) : t('item.play')}
                </Button>
              </Link>
            )}
            {resume && (
              <div className="flex items-center">
                <div className="h-1 w-32 overflow-hidden rounded-full bg-text/15">
                  <div className="h-full bg-accent" style={{ width: `${progressFraction(item.positionMs, item.durationMs) * 100}%` }} />
                </div>
              </div>
            )}
            {item.kind === 'season' && firstUnwatched && (
              <Link to={`/watch/${firstUnwatched.id}`}>
                <Button variant="primary" icon={<Play className="size-4 fill-current" />}>
                  {t(firstUnwatched.positionMs ? 'item.resumeEpisode' : 'item.playEpisode', { episode: firstUnwatched.index ?? '' })}
                </Button>
              </Link>
            )}
            {(item.kind === 'show' || item.kind === 'season') && <ShuffleButton item={item} />}
            <VersionPicker item={item} value={version} onChange={pickVersion} />
            <TrailerButton item={item} />
            <WatchListButton item={item} />
            <MarkWatchedButton item={item} />
            <AddToCollectionButton item={item} />
            <ItemQuality item={item} user={me} />
            <ReportProblem item={item} />
            <OtherCopies item={item} />
            <MoreDetailsButton item={item} />
            <FileDetailsButton item={item} user={me} />
            <StarRating item={item} />
            {me?.isAdmin && item.posterTag && <ResetPosterButton item={item} />}
            {me?.isAdmin && (item.kind === 'movie' || item.kind === 'show') && (
              <FixMatchButton item={item} open={fixing} onOpenChange={setFixing} />
            )}
            {me?.isAdmin && ['movie', 'show', 'season', 'episode'].includes(item.kind) && <EditDetailsButton item={item} />}
            {me?.isAdmin && fixing && show && <Navigate to={`/item/${show.id}?fix=match`} replace />}
          </div>
        </div>
      </div>
    </section>
  )
}

// Shuffle plays a show's or season's episodes in random order, on and on,
// without touching Continue watching or Up next (see player/shuffle.ts).
function ShuffleButton({ item }: { item: ItemDetail }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const start = useMutation({
    mutationFn: () => api.shuffleStart(item.id),
    onSuccess: (ep) => navigate(shuffleLink(ep.id, item.id)),
  })
  if (!item.childCount) return null
  return (
    <Button icon={<Shuffle className="size-4" />} disabled={start.isPending} onClick={() => start.mutate()} title={t('item.shuffleHint')}>
      {t('item.shuffle')}
    </Button>
  )
}

// Mark as watched (or not) without playing to the end: a movie, an episode,
// or every episode of a season or show.
function MarkWatchedButton({ item }: { item: ItemDetail }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const container = item.kind === 'season' || item.kind === 'show'
  const { data: count } = useQuery({ queryKey: ['watched', item.id], queryFn: () => api.watched(item.id), enabled: container })
  const mark = useMutation({
    mutationFn: (played: boolean) => api.setWatched(item.id, played),
    onSuccess: (c) => {
      qc.setQueryData(['watched', item.id], c)
      for (const key of ['home', 'item', 'children', 'watched', 'items']) qc.invalidateQueries({ queryKey: [key] })
    },
  })
  if (item.kind !== 'movie' && item.kind !== 'episode' && !container) return null
  if (container && !count?.total) return null
  const watched = container ? count!.played === count!.total : !!item.played
  const shown = mark.isPending && mark.variables !== undefined ? mark.variables : watched
  return (
    <Button
      variant="ghost"
      icon={shown ? <CheckCheck className="size-4 text-accent" /> : <Check className="size-4" />}
      aria-pressed={shown}
      disabled={mark.isPending}
      onClick={() => mark.mutate(!watched)}
    >
      {shown ? t('item.markUnwatched') : t('item.markWatched')}
    </Button>
  )
}

// A poster of its own, such as one imported from another media server, can
// give way to the automatic one.
function ResetPosterButton({ item }: { item: ItemDetail }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const reset = useMutation({
    mutationFn: () => api.resetCover(item.id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['item', item.id] }),
  })
  return (
    <Button variant="ghost" icon={<ImageOff className="size-4" />} disabled={reset.isPending} onClick={() => reset.mutate()}>
      {t('item.resetPoster')}
    </Button>
  )
}

function Children({ item, items }: { item: ItemDetail; items: Item[] }) {
  const { t } = useTranslation()
  if (item.kind === 'season') return <EpisodeList items={items} />
  const title = item.kind === 'show' ? t('item.seasons') : ''
  return (
    <section className="space-y-4">
      {title && <h2 className="text-lg font-semibold">{title}</h2>}
      <PosterGrid items={items} />
    </section>
  )
}

function EpisodeList({ items }: { items: Item[] }) {
  const { t } = useTranslation()
  return (
    <section className="space-y-2">
      <h2 className="mb-4 text-lg font-semibold">{t('item.episodes')}</h2>
      {items.map((ep) => (
        <EpisodeRow key={ep.id} ep={ep} />
      ))}
    </section>
  )
}

// EpisodeRow is one episode of a season. The picture and the title play
// the episode; the overview, cut to two lines, opens in place with Read
// more (Mike, 2026-12-11). With spoilers hidden, an episode not watched yet
// has its picture blurred, and maybe its title and overview hidden, until
// it's revealed.
function EpisodeRow({ ep }: { ep: Item }) {
  const spoiler = useSpoiler(ep)
  return (
    <div className="group flex gap-4 rounded-xl p-2 transition-colors hover:bg-text/5 md:p-3">
      <Link to={`/watch/${ep.id}`} aria-label={spoiler.title} className="relative w-36 shrink-0 md:w-56">
        <Artwork item={ep} type="poster" label={false} blur={spoiler.blur('poster')} className="aspect-video rounded-lg ring-1 ring-text/5" />
        <div className="absolute inset-0 grid place-items-center opacity-0 transition-opacity group-hover:opacity-100">
          <span className="grid size-10 place-items-center rounded-full bg-black/60 backdrop-blur">
            <Play className="size-4 translate-x-0.5 fill-white text-white" />
          </span>
        </div>
        {!!ep.positionMs && !ep.played && (
          <div className="absolute inset-x-2 bottom-2 h-1 overflow-hidden rounded-full bg-black/60">
            <div className="h-full bg-accent" style={{ width: `${progressFraction(ep.positionMs, ep.durationMs) * 100}%` }} />
          </div>
        )}
        {(spoiler.blur('poster') || spoiler.text) && <RevealButton onReveal={spoiler.reveal} className="absolute start-2 top-2" />}
      </Link>
      <div className="min-w-0 flex-1 py-1">
        <Link to={`/watch/${ep.id}`} className="flex items-baseline gap-2">
          <span className="text-sm text-faint tabular-nums">{ep.index ?? '–'}</span>
          <span className="truncate font-medium hover:text-accent-strong">{spoiler.title}</span>
          {ep.played && <Check className="size-4 shrink-0 text-accent" />}
        </Link>
        <div className="mt-0.5 text-xs text-muted">{duration(ep.durationMs)}</div>
        {ep.overview && !spoiler.text && <EpisodeOverview text={ep.overview} />}
      </div>
    </div>
  )
}

// EpisodeOverview is an episode's overview in two lines, with Read more
// when there's more of it.
function EpisodeOverview({ text }: { text: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLParagraphElement>(null)
  const [cut, setCut] = useState(false)
  // Cut is whether the two lines hide any of it, at the width it has now.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const check = () => setCut(el.scrollHeight > el.clientHeight + 1)
    check()
    const ro = new ResizeObserver(check)
    ro.observe(el)
    return () => ro.disconnect()
  }, [text])
  return (
    <div className="mt-2 text-sm text-muted">
      <p ref={ref} className={open ? '' : 'line-clamp-2'}>
        {text}
      </p>
      {(cut || open) && (
        <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="mt-0.5 font-medium text-text/80 hover:text-accent-strong">
          {open ? t('common:music.less') : t('common:music.readMore')}
        </button>
      )}
    </div>
  )
}

// NoEmulator says a game can't be played here yet, and why: Matinee has
// no emulator for its system. It says where one can be added: in Settings
// for an admin, and how, in the guide.
function NoEmulator({ item, user }: { item: Item; user?: User }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const system = item.facts?.find((f) => f.label === 'system')?.value
  return (
    <div className="flex max-w-3xl items-start gap-2 rounded-lg border border-line/60 bg-surface/50 px-3 py-2 text-sm text-text/85">
      <Info className="mt-0.5 size-4 shrink-0 text-accent" />
      <div className="space-y-1">
        <p>{system ? t('games.noEmulatorFor', { system }) : t('games.noEmulator')}</p>
        {user?.isAdmin && (
          <div className="space-y-1 pt-1">
            <AddEmulatorButton onAdded={() => qc.invalidateQueries({ queryKey: ['item', item.id] })} />
            <p className="text-muted">{t('settings.games.emulatorsTrust')}</p>
          </div>
        )}
        <p className="flex flex-wrap gap-x-4 gap-y-1">
          {!user?.isAdmin && <span className="text-muted">{t('games.askAdminEmulator')}</span>}
          <a href={emulatorGuide} target="_blank" rel="noreferrer" className="text-accent hover:underline">
            {t('games.emulatorGuide')}
          </a>
        </p>
      </div>
    </div>
  )
}

const emulatorGuide = 'https://matinee.yeix.io/docs/server/games/#adding-your-own-emulator'

// Facts are labelled lines found for an item, such as who made a game: by a
// plugin, labelled in its words, or by a Games library, labelled with a key
// translated here.
function Facts({ item }: { item: Item }) {
  const { t } = useTranslation()
  if (!item.facts?.length) return null
  return (
    <dl className="grid max-w-3xl grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-sm">
      {item.facts.map((f, i) => (
        <div key={i} className="contents">
          <dt className="text-muted">{t(`games.fact.${f.label}`, { defaultValue: f.label })}</dt>
          <dd className="text-text/85">{f.value}</dd>
        </div>
      ))}
    </dl>
  )
}
