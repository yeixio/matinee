import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, KeyRound, RefreshCw } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { api, type MyTrakt } from '../api'
import { formatLocale } from '../i18n'
import { Button, Field, inputClass } from './ui'

// Trakt: each person connects their own Trakt account here, with a code
// entered on trakt.tv, once an admin has set up a Trakt app (TraktApp,
// under Add-ons). Plays, watched marks, ratings and the watch list go to
// Trakt; plays, ratings and the watch list made elsewhere come back.

const link = 'text-accent underline'

function when(iso: string) {
  const mins = Math.round((Date.now() - new Date(iso).getTime()) / 60000)
  const rtf = new Intl.RelativeTimeFormat(formatLocale(), { numeric: 'auto' })
  if (mins < 1) return rtf.format(0, 'minute')
  if (mins < 60) return rtf.format(-mins, 'minute')
  if (mins < 60 * 24) return rtf.format(-Math.round(mins / 60), 'hour')
  return new Date(iso).toLocaleString(formatLocale(), { dateStyle: 'medium', timeStyle: 'short' })
}

/** Settings → You → Trakt. */
export function TraktAccount({ admin }: { admin: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { data } = useQuery({
    queryKey: ['myTrakt'],
    queryFn: api.myTrakt,
    // Keep checking while a code waits to be entered or a sync runs.
    refetchInterval: (q) => {
      const d = q.state.data
      return d?.signIn?.state === 'waiting' || d?.syncing ? 3000 : false
    },
  })
  const set = (v: MyTrakt) => qc.setQueryData(['myTrakt'], v)
  const connect = useMutation({ mutationFn: api.connectTrakt, onSuccess: set })
  const cancel = useMutation({ mutationFn: api.cancelTraktSignIn, onSuccess: set })
  const options = useMutation({ mutationFn: api.setMyTrakt, onSuccess: set })
  const sync = useMutation({ mutationFn: api.syncTrakt, onSuccess: () => setTimeout(() => qc.invalidateQueries({ queryKey: ['myTrakt'] }), 1500) })
  const disconnect = useMutation({ mutationFn: api.disconnectTrakt, onSuccess: set })
  const error = connect.error ?? cancel.error ?? options.error ?? sync.error ?? disconnect.error

  const title = <h2 className="text-lg font-semibold">{t('settings.trakt.title')}</h2>
  const intro = (
    <p className="text-sm text-muted">
      <Trans i18nKey="settings.trakt.intro" components={{ site: <a href="https://trakt.tv" target="_blank" rel="noreferrer" className={link} /> }} />
    </p>
  )
  if (!data) return null
  if (!data.available && !data.connected) {
    return (
      <section className="space-y-4">
        {title}
        {intro}
        <div className="rounded-xl border border-line/60 bg-surface/50 p-4 text-sm">
          {admin ? (
            <Trans i18nKey="settings.trakt.setUpFirst" components={{ go: <Link to="/settings/add-ons#trakt-app" className={link} /> }} />
          ) : (
            t('settings.trakt.askAdmin')
          )}
        </div>
      </section>
    )
  }

  const si = data.signIn
  if (!data.connected) {
    const waiting = si?.state === 'waiting'
    return (
      <section className="space-y-4">
        {title}
        {intro}
        <div className="space-y-3 rounded-xl border border-line/60 bg-surface/50 p-4">
          {waiting ? (
            <>
              <ol className="list-decimal space-y-2 ps-5 text-sm">
                <li>
                  <Trans
                    i18nKey="settings.trakt.step1"
                    values={{ site: si.verificationUrl.replace(/^https?:\/\//, '') }}
                    components={{ site: <a href={si.verificationUrl} target="_blank" rel="noreferrer" className={link} /> }}
                  />
                </li>
                <li>
                  {t('settings.trakt.step2')}
                  <span className="mt-2 block font-mono text-3xl font-bold tracking-[0.2em] select-all" aria-live="polite">
                    {si.userCode}
                  </span>
                </li>
                <li>{t('settings.trakt.step3')}</li>
              </ol>
              <p className="text-xs text-muted">
                {t('settings.trakt.waiting', { time: new Date(si.expiresAt).toLocaleTimeString(formatLocale(), { timeStyle: 'short' }) })}
              </p>
              <div className="flex flex-wrap gap-2">
                <Button variant="primary" icon={<ExternalLink className="size-4" />} onClick={() => window.open(si.verificationUrl, '_blank', 'noreferrer')}>
                  {t('settings.trakt.open')}
                </Button>
                <Button variant="ghost" disabled={cancel.isPending} onClick={() => cancel.mutate()}>
                  {t('settings.trakt.cancel')}
                </Button>
              </div>
            </>
          ) : (
            <>
              {si && si.state !== 'connected' && <p className="text-sm text-danger">{t(`settings.trakt.state.${si.state}`)}</p>}
              <Button variant="primary" disabled={connect.isPending} onClick={() => connect.mutate()}>
                {t('settings.trakt.connect')}
              </Button>
            </>
          )}
          {error && <p className="text-sm text-danger">{error.message}</p>}
        </div>
      </section>
    )
  }

  const problem =
    data.error === 'signed-out'
      ? t('settings.trakt.signedOut')
      : data.error === 'watchlist-full'
        ? t('settings.trakt.watchListFull')
        : data.error
          ? t('settings.trakt.failed', { error: data.error })
          : ''
  return (
    <section className="space-y-4">
      {title}
      {intro}
      <div className="space-y-3 rounded-xl border border-line/60 bg-surface/50 p-4">
        <p className="text-sm">
          {data.username ? (
            <Trans
              i18nKey="settings.trakt.connectedAs"
              values={{ name: data.username }}
              components={{ user: <a href={`https://trakt.tv/users/${encodeURIComponent(data.username)}`} target="_blank" rel="noreferrer" className={link} /> }}
            />
          ) : (
            t('settings.trakt.connected')
          )}
        </p>
        <p className="text-xs text-muted">
          {data.syncing ? t('settings.trakt.syncing') : data.syncedAt ? t('settings.trakt.syncedAt', { when: when(data.syncedAt) }) : t('settings.trakt.firstSync')}
        </p>
        {problem && <p className="text-sm text-danger">{problem}</p>}
        {data.error === 'signed-out' && (
          <Button variant="primary" disabled={connect.isPending} onClick={() => connect.mutate()}>
            {t('settings.trakt.reconnect')}
          </Button>
        )}
      </div>
      <p className="text-sm text-muted">{t('settings.trakt.sends')}</p>
      {(
        [
          ['importHistory', data.importHistory],
          ['syncWatchList', data.syncWatchList],
        ] as const
      ).map(([key, on]) => (
        <label key={key} className="flex cursor-pointer items-start gap-4 rounded-xl border border-line/60 bg-surface/50 p-4">
          <span className="min-w-0 flex-1">
            <span className="block font-medium">{t(`settings.trakt.${key}`)}</span>
            <span className="mt-1 block text-sm text-muted">{t(`settings.trakt.${key}Detail`)}</span>
          </span>
          <input
            type="checkbox"
            className="mt-1 size-5 accent-[var(--color-accent)]"
            checked={on}
            disabled={options.isPending}
            onChange={(e) => options.mutate({ [key]: e.target.checked })}
          />
        </label>
      ))}
      {error && <p className="text-sm text-danger">{error.message}</p>}
      <div className="flex flex-wrap gap-2">
        <Button icon={<RefreshCw className={`size-4 ${data.syncing ? 'animate-spin' : ''}`} />} disabled={sync.isPending || data.syncing} onClick={() => sync.mutate()}>
          {t('settings.trakt.syncNow')}
        </Button>
        <Button
          variant="ghost"
          disabled={disconnect.isPending}
          onClick={() => confirm(t('settings.trakt.confirmDisconnect')) && disconnect.mutate()}
        >
          {t('settings.trakt.disconnect')}
        </Button>
      </div>
    </section>
  )
}

/** Settings → Add-ons → Trakt: the app on trakt.tv people connect through. */
export function TraktApp() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { data } = useQuery({ queryKey: ['traktApp'], queryFn: api.traktApp })
  const [id, setId] = useState('')
  const [secret, setSecret] = useState('')
  const [saved, setSaved] = useState(false)
  const done = (v: Awaited<ReturnType<typeof api.traktApp>>) => {
    qc.setQueryData(['traktApp'], v)
    qc.invalidateQueries({ queryKey: ['myTrakt'] })
  }
  const save = useMutation({
    mutationFn: () => api.saveTraktApp(id.trim(), secret.trim()),
    onSuccess: (v) => {
      done(v)
      setId('')
      setSecret('')
      setSaved(true)
    },
  })
  const remove = useMutation({
    mutationFn: api.deleteTraktApp,
    onSuccess: (v) => {
      done(v)
      setSaved(false)
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate()
  }
  const hint = data?.hint ?? '…'
  const using = {
    settings: t('settings.traktApp.usingSaved', { hint }),
    environment: t('settings.traktApp.usingEnvironment', { hint }),
    none: t('settings.traktApp.none'),
  }[data?.source ?? 'none']
  const newApp = 'https://trakt.tv/oauth/applications/new'
  return (
    <section className="space-y-4">
      <h2 className="text-lg font-semibold">{t('settings.traktApp.title')}</h2>
      <p className="text-sm text-muted">{t('settings.traktApp.intro')}</p>
      <form onSubmit={submit} className="space-y-3 rounded-xl border border-line/60 bg-surface/50 p-4">
        <p className="text-sm">
          {using}
          {data?.connected && ' ' + t('settings.traktApp.people', { count: data.people })}
        </p>
        <ol className="list-decimal space-y-2 ps-5 text-sm text-muted">
          <li>
            <Trans i18nKey="settings.traktApp.step1" components={{ site: <a href={newApp} target="_blank" rel="noreferrer" className={link} /> }} />
          </li>
          <li>
            <Trans i18nKey="settings.traktApp.step2" values={{ uri: 'urn:ietf:wg:oauth:2.0:oob' }} components={{ code: <code className="rounded bg-text/10 px-1 py-0.5 font-mono text-text select-all" /> }} />
          </li>
          <li>{t('settings.traktApp.step3')}</li>
        </ol>
        <Field label={t('settings.traktApp.clientId')}>
          <input autoComplete="off" spellCheck={false} className={inputClass} value={id} onChange={(e) => setId(e.target.value)} />
        </Field>
        <Field label={t('settings.traktApp.clientSecret')}>
          <input type="password" autoComplete="off" spellCheck={false} className={inputClass} value={secret} onChange={(e) => setSecret(e.target.value)} />
        </Field>
        {(save.error || remove.error) && <p className="text-sm text-danger">{(save.error ?? remove.error)?.message}</p>}
        {saved && !save.error && <p className="text-sm text-muted">{t('settings.traktApp.saved')}</p>}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant="primary" icon={<KeyRound className="size-4" />} disabled={!id.trim() || !secret.trim() || save.isPending}>
            {t('settings.traktApp.save')}
          </Button>
          {data?.source === 'settings' && (
            <Button type="button" variant="ghost" disabled={remove.isPending} onClick={() => remove.mutate()}>
              {t('settings.traktApp.remove')}
            </Button>
          )}
        </div>
      </form>
    </section>
  )
}
