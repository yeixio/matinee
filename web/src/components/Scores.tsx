import { useTranslation } from 'react-i18next'
import type { ItemDetail } from '../api'
import { imdbURL, scoreBadges, type ScoreBadge } from '../scores'

// A dot by the score, readable on light and dark themes alike.
const toneClass: Record<ScoreBadge['tone'], string> = {
  good: 'bg-emerald-500',
  mixed: 'bg-amber-400',
  bad: 'bg-rose-500',
}

// What a movie or show scored on IMDb, Rotten Tomatoes and Metacritic, once
// an admin added an OMDb key (Settings → Content → Scores). IMDb's links to
// the title's page there.
export function Scores({ item }: { item: ItemDetail }) {
  const { i18n } = useTranslation()
  const badges = scoreBadges(item.scores, i18n.language)
  if (badges.length === 0) return null
  const imdb = item.details?.imdbId
  return (
    <ul className="flex flex-wrap gap-2">
      {badges.map((b) => {
        const body = (
          <>
            <span className="text-muted">{b.name}</span>
            <span className="flex items-center gap-1.5 font-semibold tabular-nums text-text">
              <span aria-hidden className={`size-2 rounded-full ${toneClass[b.tone]}`} />
              {b.value}
            </span>
          </>
        )
        const cls = 'flex items-center gap-2 rounded-md border border-text/15 px-2 py-0.5 text-sm'
        return (
          <li key={b.site}>
            {b.site === 'imdb' && imdb ? (
              <a href={imdbURL(imdb)} target="_blank" rel="noreferrer" className={`${cls} hover:border-text/40`}>
                {body}
              </a>
            ) : (
              <span className={cls}>{body}</span>
            )}
          </li>
        )
      })}
    </ul>
  )
}
