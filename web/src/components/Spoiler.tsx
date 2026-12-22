import { Eye } from 'lucide-react'
import { useTranslation } from 'react-i18next'

// RevealButton shows one episode whose spoilers are hidden. It sits on its
// picture, which may be inside a link, so it keeps the click to itself.
export function RevealButton({ onReveal, className = '' }: { onReveal: () => void; className?: string }) {
  const { t } = useTranslation()
  return (
    <button
      type="button"
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        onReveal()
      }}
      className={`flex items-center gap-1.5 rounded-full bg-black/60 px-2.5 py-1 text-xs font-medium text-white/90 backdrop-blur hover:bg-black/80 hover:text-white ${className}`}
      aria-label={t('spoilers.revealHint')}
      title={t('spoilers.revealHint')}
    >
      <Eye className="size-3.5" /> {t('spoilers.reveal')}
    </button>
  )
}
