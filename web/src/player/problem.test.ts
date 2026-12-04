import { expect, test } from 'vitest'
import { ApiError } from '../api'
import i18n from '../i18n'
import { playbackProblem } from './problem'

test('plain words for stream start problems', () => {
  expect(playbackProblem(new ApiError(507, 'the server is out of room to convert this video'))).toBe(i18n.t('common:why.noSpace'))
  expect(playbackProblem(new ApiError(500, "couldn't start playback for this file"))).toBe(i18n.t('common:why.cantPlay'))
  expect(playbackProblem(new TypeError('Failed to fetch'))).toBe(i18n.t('common:why.cantPlay'))
  // The server's own explanation stays.
  const share = "this title's files can't be read right now: the network share they're on isn't answering"
  expect(playbackProblem(new ApiError(503, share))).toBe(share)
})
