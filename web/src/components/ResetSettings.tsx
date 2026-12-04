import { RotateCcw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { Button } from './ui'

// Reset to default, at the bottom of Settings: a person's own settings go
// back to how a new account starts, and an admin's reset takes the
// server's settings back too. Libraries, accounts, keys, connections,
// remote access, backups and the like stay (see internal/api/reset.go).
// It asks first, and says what changes and what stays.

// localSettings are what this browser keeps itself: its choices, not
// what's playing, nor per-title fixes such as a film's lip sync.
const localSettings = [
  'matinee.language',
  'matinee-theme',
  'matinee.audioDelay',
  'matinee.clearVoice',
  'matinee.subtitles',
  'matinee.visualizer',
  'matinee.music.volume',
  'matinee.watchCountry',
]
const localPrefixes = ['matinee.books.speed.']

/** Clears this browser's own settings from storage. */
export function clearLocalSettings(storage: Storage = localStorage) {
  for (const k of localSettings) storage.removeItem(k)
  for (let i = storage.length - 1; i >= 0; i--) {
    const k = storage.key(i)
    if (k && localPrefixes.some((p) => k.startsWith(p))) storage.removeItem(k)
  }
}

export function ResetSettings({ admin }: { admin: boolean }) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const reset = async () => {
    if (!confirm(admin ? t('settings.reset.confirmAdmin') : t('settings.reset.confirm'))) return
    setBusy(true)
    setError('')
    try {
      if (admin) await api.resetSettings()
      await api.resetMySettings()
      clearLocalSettings()
      // Language, theme and every page's settings start fresh.
      window.location.reload()
    } catch (e) {
      setError((e as Error).message)
      setBusy(false)
    }
  }
  return (
    <section aria-labelledby="reset-title" className="space-y-3 rounded-xl border border-danger/40 p-4">
      <h2 id="reset-title" className="font-semibold">
        {t('settings.reset.title')}
      </h2>
      <p className="text-sm text-muted">{admin ? t('settings.reset.detailAdmin') : t('settings.reset.detail')}</p>
      <Button variant="danger" icon={<RotateCcw className="size-4" />} disabled={busy} onClick={reset}>
        {t('settings.reset.button')}
      </Button>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
    </section>
  )
}
