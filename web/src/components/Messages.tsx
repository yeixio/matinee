import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Megaphone, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type AdminMessage } from '../api'
import { formatLocale } from '../i18n'
import { Button, Field, inputClass } from './ui'

// Messages from the admin (see internal/api/messages.go): banners on Home
// each person can dismiss, and the admin's card in Settings → People and
// profiles to put them up.

/** What a message says: the server's own words for one it sent by itself. */
function messageText(m: AdminMessage, t: (key: string, o?: Record<string, unknown>) => string): string {
  if (m.auto === 'update') return t('messages.autoUpdate')
  if (m.auto === 'restart') return t('messages.autoRestart')
  return m.text
}

/** The messages for this person, as banners on Home. */
export function MessageBanners() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { data } = useQuery({ queryKey: ['messages'], queryFn: api.messages, refetchInterval: 5 * 60_000, retry: false })
  const dismiss = useMutation({
    mutationFn: api.dismissMessage,
    onMutate: (id: string) => qc.setQueryData<AdminMessage[]>(['messages'], (ms) => ms?.filter((m) => m.id !== id)),
    onSettled: () => qc.invalidateQueries({ queryKey: ['messages'] }),
  })
  if (!data?.length) return null
  return (
    <div className="space-y-2">
      {data.map((m) => (
        <div key={m.id} role="status" className="flex items-start gap-3 rounded-xl border border-accent/30 bg-accent/10 p-3 md:p-4">
          <Megaphone className="mt-0.5 size-5 shrink-0 text-accent" />
          <div className="min-w-0 flex-1">
            <p className="whitespace-pre-line text-text">{messageText(m, t)}</p>
            {m.from && <p className="mt-1 text-xs text-muted">{t('messages.from', { name: m.from })}</p>}
          </div>
          <button
            onClick={() => dismiss.mutate(m.id)}
            className="grid size-8 shrink-0 place-items-center rounded-full text-muted hover:bg-text/10 hover:text-text"
            aria-label={t('messages.dismiss')}
            title={t('messages.dismiss')}
          >
            <X className="size-4" />
          </button>
        </div>
      ))}
    </div>
  )
}

const audiences = ['everyone', 'household', 'friends'] as const

/** Settings → People and profiles → Messages, for an admin. */
export function MessageSettings() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { data } = useQuery({ queryKey: ['message-board'], queryFn: api.messageBoard })
  const [text, setText] = useState('')
  const [audience, setAudience] = useState<(typeof audiences)[number]>('everyone')
  const [ends, setEnds] = useState('')
  const [kids, setKids] = useState(false)
  const done = () => {
    qc.invalidateQueries({ queryKey: ['message-board'] })
    qc.invalidateQueries({ queryKey: ['messages'] })
    qc.invalidateQueries({ queryKey: ['notifications'] })
  }
  const post = useMutation({
    mutationFn: () => api.postMessage({ text, audience, kids, endsAt: ends ? Math.floor(new Date(ends).getTime() / 1000) : undefined }),
    onSuccess: () => {
      setText('')
      setEnds('')
      done()
    },
  })
  const remove = useMutation({ mutationFn: api.deleteMessage, onSuccess: done })
  const auto = useMutation({ mutationFn: api.setMessageSettings, onSuccess: (b) => qc.setQueryData(['message-board'], b) })
  const when = (unix: number) => new Date(unix * 1000).toLocaleString(formatLocale(), { dateStyle: 'medium', timeStyle: 'short' })
  return (
    <section className="space-y-4">
      <div>
        <h2 className="text-lg font-semibold">{t('messages.title')}</h2>
        <p className="mt-1 text-sm text-muted">{t('messages.hint')}</p>
      </div>
      <form
        className="space-y-4 rounded-xl border border-line/60 bg-surface/50 p-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (text.trim()) post.mutate()
        }}
      >
        <Field label={t('messages.text')}>
          <textarea
            className={`${inputClass} min-h-20 py-2`}
            maxLength={500}
            value={text}
            placeholder={t('messages.placeholder')}
            onChange={(e) => setText(e.target.value)}
          />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('messages.audience')}>
            <select className={inputClass} value={audience} onChange={(e) => setAudience(e.target.value as (typeof audiences)[number])}>
              {audiences.map((a) => (
                <option key={a} value={a}>
                  {t(`messages.audiences.${a}`)}
                </option>
              ))}
            </select>
          </Field>
          <Field label={t('messages.ends')}>
            <input type="datetime-local" className={inputClass} value={ends} onChange={(e) => setEnds(e.target.value)} />
          </Field>
        </div>
        <label className="flex cursor-pointer items-center gap-3 text-sm">
          <input type="checkbox" className="size-4 accent-[var(--color-accent)]" checked={kids} onChange={(e) => setKids(e.target.checked)} />
          {t('messages.kids')}
        </label>
        {post.error && <p className="text-sm text-danger">{post.error.message}</p>}
        <Button variant="primary" type="submit" icon={<Megaphone className="size-4" />} disabled={!text.trim() || post.isPending}>
          {t('messages.post')}
        </Button>
      </form>
      {data && data.messages.length > 0 && (
        <ul className="divide-y divide-line/50 rounded-xl border border-line/60 bg-surface/50">
          {[...data.messages].reverse().map((m) => (
            <li key={m.id} className="flex items-start gap-3 p-4">
              <div className="min-w-0 flex-1">
                <p className="whitespace-pre-line">{messageText(m, t)}</p>
                <p className="mt-1 text-xs text-muted">
                  {[
                    t(`messages.audiences.${m.audience}`),
                    m.kids ? t('messages.withKids') : '',
                    m.endsAt ? t('messages.until', { when: when(m.endsAt) }) : t('messages.untilTakenDown'),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              </div>
              <Button variant="ghost" icon={<Trash2 className="size-4" />} disabled={remove.isPending} onClick={() => remove.mutate(m.id)}>
                {t('messages.takeDown')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <label className="flex cursor-pointer items-start gap-4 rounded-xl border border-line/60 bg-surface/50 p-4">
        <span className="min-w-0 flex-1">
          <span className="block font-medium">{t('messages.autoTitle')}</span>
          <span className="mt-1 block text-sm text-muted">{t('messages.autoHint')}</span>
        </span>
        <input
          type="checkbox"
          className="mt-1 size-5 accent-[var(--color-accent)]"
          checked={!!data?.autoRestart}
          disabled={!data || auto.isPending}
          onChange={(e) => auto.mutate({ autoRestart: e.target.checked })}
        />
      </label>
    </section>
  )
}
