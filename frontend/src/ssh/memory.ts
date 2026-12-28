/** What this browser remembers about the SSH server of a VM. Never anything secret. */
export interface Remembered {
  user: string
  /** Kind and fingerprint of the server's key, from the first connection. */
  hostKey: string
}
const name = (vm: string) => `myvm.ssh.${vm}`

export function recall(vm: string): Remembered {
  try {
    const { user, hostKey } = JSON.parse(localStorage.getItem(name(vm)) ?? '{}') as Partial<Remembered>
    return { user: user ?? '', hostKey: hostKey ?? '' }
  } catch {
    return { user: '', hostKey: '' }
  }
}
export const remember = (vm: string, r: Remembered) => localStorage.setItem(name(vm), JSON.stringify(r))
