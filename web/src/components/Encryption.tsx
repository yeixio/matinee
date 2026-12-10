import { Info, ShieldCheck, ShieldAlert, ShieldQuestion } from 'lucide-react'
import { useId } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, type EncryptionStatus } from '../api'

// Settings → Network → Encryption: tells the admin whether people reach this
// server with post-quantum encryption. The server checks its own remote
// access port and connects to its HTTPS addresses the way a browser would
// (internal/api/encryption.go), so an address behind a reverse proxy shows
// what that proxy really does.

const guide = 'https://matinee.yeix.io/docs/server/post-quantum/'

export function Encryption() {
  const { t } = useTranslation()
  const { data } = useQuery({ queryKey: ['encryption'], queryFn: api.encryption, staleTime: 60_000 })
  if (!data) return null
  const remote = data.checks.find((c) => c.kind === 'remote')
  const Icon = data.state === 'on' ? ShieldCheck : data.state === 'off' || data.state === 'partly' ? ShieldAlert : ShieldQuestion
  const tone = data.state === 'on' ? 'text-accent' : data.state === 'off' || data.state === 'partly' ? 'text-danger' : 'text-muted'
  return (
    <section className="space-y-4">
      <h2 className="relative flex items-center gap-2 text-lg font-semibold">
        {t('settings.encryption.title')}
        <AboutTip />
      </h2>
      <div className="space-y-3 rounded-xl border border-line/60 bg-surface/50 p-4">
        <div className="flex items-start gap-3">
          <Icon className={`mt-0.5 size-5 shrink-0 ${tone}`} aria-hidden />
          <div className="min-w-0 flex-1">
            <span className={`block font-medium ${tone}`}>{t(`settings.encryption.state.${data.state}`)}</span>
            <span className="mt-1 block text-sm text-muted">{t(`settings.encryption.${data.state}`)}</span>
          </div>
        </div>
        {data.checks.length > 0 && (
          <ul className="space-y-2 border-t border-line/60 pt-3 text-sm">
            {data.checks.map((c) => (
              <li key={c.kind} className="flex flex-wrap items-baseline gap-x-2">
                <span className="font-medium">{t(`settings.encryption.kind.${c.kind}`)}</span>
                {c.url && <span className="truncate text-muted" dir="ltr">{c.url}</span>}
                <span className="ms-auto">
                  {c.keyExchange ? (
                    <span className={c.postQuantum ? 'text-accent' : 'text-danger'}>
                      {t(c.postQuantum ? 'settings.encryption.pq' : 'settings.encryption.classic')}{' '}
                      <span className="text-muted" dir="ltr">({c.keyExchange})</span>
                    </span>
                  ) : (
                    <span className="text-muted" title={c.problem}>{t('settings.encryption.notChecked')}</span>
                  )}
                </span>
              </li>
            ))}
          </ul>
        )}
        {!!remote?.connections && (
          <p className="text-sm text-muted">
            {t('settings.encryption.connections', { pq: String(remote.postQuantumConnections ?? 0), total: String(remote.connections) })}
            {(remote.postQuantumConnections ?? 0) < remote.connections && ` ${t('settings.encryption.others')}`}
          </p>
        )}
        <a className="inline-block text-sm text-accent hover:underline" href={guide + (needsProxyHelp(data) ? '#behind-a-reverse-proxy' : '')} target="_blank" rel="noreferrer">
          {t(needsProxyHelp(data) ? 'settings.encryption.howTo' : 'settings.encryption.learnMore')}
        </a>
      </div>
    </section>
  )
}

function needsProxyHelp(s: EncryptionStatus) {
  return s.state === 'off' || s.state === 'partly'
}

// The ⓘ next to the title: what post-quantum encryption means, on hover,
// focus or tap.
function AboutTip() {
  const { t } = useTranslation()
  const id = useId()
  return (
    <span className="group inline-flex">
      <button
        type="button"
        className="rounded-full p-0.5 text-muted hover:text-text focus-visible:text-text"
        aria-label={t('settings.encryption.aboutLabel')}
        aria-describedby={id}
      >
        <Info className="size-4" aria-hidden />
      </button>
      <span
        id={id}
        role="tooltip"
        className="pointer-events-none invisible absolute start-0 top-full z-20 mt-2 w-72 max-w-[80vw] rounded-lg border border-line/60 bg-surface p-3 font-sans text-sm font-normal leading-relaxed text-muted opacity-0 shadow-lg transition-opacity group-hover:visible group-hover:opacity-100 group-focus-within:visible group-focus-within:opacity-100"
      >
        {t('settings.encryption.about')}
      </span>
    </span>
  )
}
