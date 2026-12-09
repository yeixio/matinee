import { Cast } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type RemoteClient } from '../api'
import { clientId } from '../remote'
import { remoteState, type AudioState } from './AudioPlayer'
import { playOnTargets } from './playOn'
import { isStation } from './station'

// The button in the music player that hands what's playing to another
// player, such as the TV or an Air-Mixer speaker group: that player starts
// it from the same place, and this one pauses. up opens the menu above the
// button, for the bar along the bottom.
export function PlayOnMenu({ s, up = false, large = false }: { s: AudioState; up?: boolean; large?: boolean }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  // undefined while loading; null when the list couldn't be read.
  const [targets, setTargets] = useState<RemoteClient[] | null>()
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const close = (e: PointerEvent) => !ref.current?.contains(e.target as Node) && setOpen(false)
    const key = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    window.addEventListener('pointerdown', close)
    window.addEventListener('keydown', key)
    return () => {
      window.removeEventListener('pointerdown', close)
      window.removeEventListener('keydown', key)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    let gone = false
    setTargets(undefined)
    api
      .clients()
      .then((r) => !gone && setTargets(playOnTargets(r ?? [], clientId())))
      .catch(() => !gone && setTargets(null))
    return () => {
      gone = true
    }
  }, [open])

  const send = async (to: RemoteClient) => {
    setOpen(false)
    const now = remoteState(s)
    if (!now) return
    try {
      // A station has no place to pick up from.
      await api.sendCommand(to.id, { type: 'playItem', itemId: now.itemId, positionMs: isStation(s.current) ? undefined : now.positionMs })
      s.pause()
      s.say(t('playOn.sent', { name: to.name }))
    } catch {
      s.say(t('playOn.failed', { name: to.name }))
    }
  }

  return (
    <div ref={ref} className="relative">
      <button
        onClick={() => setOpen(!open)}
        className={`rounded-full p-2 hover:bg-text/5 hover:text-text ${open ? 'text-accent' : 'text-muted'}`}
        aria-label={t('playOn.title')}
        title={t('playOn.title')}
        aria-haspopup="menu"
        aria-expanded={open}
      >
        <Cast className={large ? 'size-6' : 'size-5'} />
      </button>
      {open && (
        <div className={`absolute end-0 z-40 w-64 rounded-xl border border-line bg-surface p-1.5 text-text shadow-2xl ${up ? 'bottom-full mb-2' : 'top-full mt-2'}`}>
          <div className="px-3 pt-1.5 pb-1 text-xs font-medium tracking-wide text-muted uppercase">{t('playOn.title')}</div>
          {targets === undefined ? (
            <p className="px-3 py-2 text-sm text-muted">{t('playOn.looking')}</p>
          ) : !targets?.length ? (
            <p className="px-3 py-2 text-sm text-muted">{t(targets === null ? 'playOn.unavailable' : 'playOn.none')}</p>
          ) : (
            <ul role="menu">
              {targets.map((c) => (
                <li key={c.id}>
                  <button role="menuitem" onClick={() => send(c)} className="flex w-full flex-col rounded-md px-3 py-2 text-start hover:bg-text/10">
                    <span className="w-full truncate text-sm">{c.name}</span>
                    {c.app && <span className="w-full truncate text-xs text-muted">{c.app}</span>}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}
