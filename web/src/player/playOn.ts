// "Play on": hand what's playing to another of the person's players, such
// as the TV app or an Air-Mixer speaker group (see docs/remote-control.md).

import type { RemoteClient } from '../api'

/** The players this one can hand playback to: online, able to start an item, and not itself. By name. */
export function playOnTargets(clients: RemoteClient[], self: string): RemoteClient[] {
  return clients
    .filter((c) => c.id !== self && c.online && (c.commands ?? []).includes('playItem'))
    .sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id))
}
