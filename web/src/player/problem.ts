import { ApiError } from '../api'
import i18n from '../i18n'

// playbackProblem says why a stream didn't start in words anyone follows:
// the server's own wording for problems it explains (a share not
// answering), and plain ones for the rest.
export function playbackProblem(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 507) return i18n.t('common:why.noSpace')
    if (e.status >= 500 && e.status !== 503) return i18n.t('common:why.cantPlay')
    return e.message
  }
  return i18n.t('common:why.cantPlay')
}
