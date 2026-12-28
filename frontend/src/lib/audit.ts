import type { AuditEntry } from '@/api/types'

const tried = ['start', 'stop', 'restart']

/** The text for an entry. An action that failed must not read as if it was done. */
export const auditText = (a: AuditEntry) => `audit.actions.${tried.includes(a.action) && !a.ok ? `${a.action}-failed` : a.action}`
