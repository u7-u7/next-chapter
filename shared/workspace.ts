export interface Experience {
  id: string
  title: string
  background: string
  responsibility: string
  challenge: string
  action: string
  outcome: string
  skills: string
  revision: number
}

export interface DeletionImpact {
  digest: string
  revision: number | null
  pending: boolean
  sessions: number
  tasks: number
  approvals: number
  drafts: number
  records: number
  snapshots: number
}
