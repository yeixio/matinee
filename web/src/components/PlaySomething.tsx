import { useQuery } from '@tanstack/react-query'
import { Dices, Info, Play, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { api } from '../api'
import { duration } from '../format'
import { Artwork } from './Artwork'
import { Dialog } from './Collections'
import { Button, Spinner } from './ui'

// Lengths a pick can be kept under, in minutes, with their names; 0 is any length.
const lengths = [
  [0, 'anyLength'],
  [120, 'under2h'],
  [90, 'under90m'],
  [45, 'under45m'],
] as const

// Play something: for when nobody wants to choose. Matinee picks a movie or
// show the person hasn't started (GET /pick), from everything, a library or
// a collection, and Not this one picks again.
export function PlaySomethingButton({ library, collection }: { library?: number; collection?: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button icon={<Dices className="size-4" />} onClick={() => setOpen(true)}>
        {t('playSomething.button')}
      </Button>
      {open && <PlaySomething library={library} collection={collection} onClose={() => setOpen(false)} />}
    </>
  )
}

function PlaySomething({ library, collection, onClose }: { library?: number; collection?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const [maxMinutes, setMaxMinutes] = useState(0)
  const [skip, setSkip] = useState<number[]>([])
  const { data, isFetching } = useQuery({
    queryKey: ['pick', library, collection, maxMinutes, skip],
    queryFn: () => api.pick({ library, collection, maxMinutes, skip }),
    staleTime: Infinity,
    gcTime: 0,
  })
  const it = data?.item
  const facts = it ? [it.year, it.durationMs && it.kind === 'movie' ? duration(it.durationMs) : '', it.kind === 'show' && it.childCount ? t('common:count.seasons', { count: it.childCount }) : ''].filter(Boolean) : []
  return (
    <Dialog title={t('playSomething.title')} onClose={onClose}>
      <div className="space-y-5">
        <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={t('playSomething.length')}>
          {lengths.map(([m, name]) => (
            <button
              key={m}
              role="radio"
              aria-checked={maxMinutes === m}
              onClick={() => {
                setMaxMinutes(m)
                setSkip([])
              }}
              className={`rounded-full px-3 py-1.5 text-sm transition ${maxMinutes === m ? 'bg-accent text-on-accent' : 'bg-text/10 text-text hover:bg-text/15'}`}
            >
              {t(`playSomething.${name}`)}
            </button>
          ))}
        </div>
        {!data ? (
          <div className="grid h-48 place-items-center">
            <Spinner />
          </div>
        ) : it ? (
          <div className={`flex gap-4 transition-opacity ${isFetching ? 'opacity-50' : ''}`}>
            <Artwork item={it} type="poster" className="aspect-[2/3] w-28 shrink-0 rounded-xl ring-1 ring-text/10 sm:w-36" />
            <div className="min-w-0 flex-1 space-y-2">
              <h3 className="text-xl font-semibold">{it.title}</h3>
              {facts.length > 0 && <div className="flex flex-wrap gap-x-3 text-sm text-muted">{facts.map((f, i) => <span key={i}>{f}</span>)}</div>}
              {it.overview && <p className="line-clamp-4 text-sm leading-relaxed text-text/85">{it.overview}</p>}
              <div className="flex flex-wrap gap-2 pt-2">
                {it.playable ? (
                  <Link to={`/watch/${it.id}`} onClick={onClose}>
                    <Button variant="primary" icon={<Play className="size-4 fill-current" />}>
                      {t('item.play')}
                    </Button>
                  </Link>
                ) : (
                  <Link to={`/item/${it.id}`} onClick={onClose}>
                    <Button variant="primary" icon={<Info className="size-4" />}>
                      {t('hero.details')}
                    </Button>
                  </Link>
                )}
                <Button icon={<RefreshCw className="size-4" />} disabled={isFetching} onClick={() => setSkip([...skip, it.id])}>
                  {t('playSomething.notThisOne')}
                </Button>
              </div>
            </div>
          </div>
        ) : (
          <div className="space-y-3 py-6 text-center">
            <p className="text-muted">{skip.length ? t('playSomething.noMore') : t('playSomething.nothing')}</p>
            {skip.length > 0 && <Button onClick={() => setSkip([])}>{t('playSomething.startOver')}</Button>}
          </div>
        )}
      </div>
    </Dialog>
  )
}
