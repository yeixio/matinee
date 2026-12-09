import { describe, expect, it } from 'vitest'
import type { RemoteClient } from '../api'
import { playOnTargets } from './playOn'

const client = (id: string, name: string, over: Partial<RemoteClient> = {}): RemoteClient => ({
  id,
  name,
  platform: 'web',
  online: true,
  commands: ['playItem'],
  ...over,
})

describe('playOnTargets', () => {
  it('lists the other players that are on and can start something, by name', () => {
    const clients = [
      client('me', 'This browser'),
      client('tv', 'TV'),
      client('mixer', 'Kitchen', { platform: 'air-mixer' }),
      client('phone', 'Phone', { online: false }),
      client('ha', 'Sensor', { commands: ['pause'] }),
      client('old', 'Old app', { commands: undefined }),
    ]
    expect(playOnTargets(clients, 'me').map((c) => c.id)).toEqual(['mixer', 'tv'])
  })

  it('is empty when this is the only player', () => {
    expect(playOnTargets([client('me', 'This browser')], 'me')).toEqual([])
  })
})
