import { useTranslation } from 'react-i18next'
import { BOOSTS, knownBoost } from './boost'

// Off, Auto and fixed boosts as one row of buttons, in the player's sound
// menu and in Settings → Playback.
export function VolumeBoostPicker({
  value,
  onChange,
  disabled = false,
  dark = false,
}: {
  value: string
  onChange: (b: string) => void
  disabled?: boolean
  dark?: boolean
}) {
  const { t } = useTranslation()
  const current = knownBoost(value)
  const label = (b: string) => (b === 'off' ? t('common:volumeBoost.off') : b === 'auto' ? t('common:volumeBoost.auto') : t('common:volumeBoost.db', { db: b }))
  return (
    <div role="radiogroup" aria-label={t('common:volumeBoost.title')} className="flex flex-wrap gap-1.5">
      {BOOSTS.map((b) => {
        const on = b === current
        return (
          <button
            key={b}
            type="button"
            role="radio"
            aria-checked={on}
            disabled={disabled}
            onClick={() => onChange(b)}
            className={`rounded-full px-3 py-1 text-sm disabled:opacity-50 ${
              on ? 'bg-accent text-on-accent' : dark ? 'bg-white/10 hover:bg-white/20' : 'border border-line bg-surface hover:bg-raised'
            }`}
          >
            <span dir={b === 'off' || b === 'auto' ? undefined : 'ltr'}>{label(b)}</span>
          </button>
        )
      })}
    </div>
  )
}
