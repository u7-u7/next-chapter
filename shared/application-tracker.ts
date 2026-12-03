export type ApplicationStatus = 'saved' | 'applied' | 'interview' | 'offer' | 'closed'

export const applicationProgressLabels = {
  saved: '待投递', applied: '已投递', assessment: '待测评', written: '待笔试',
  interview: '面试中', first_interview: '待一面', second_interview: '待二面', hr_interview: '待 HR 面',
  awaiting_result: '面试后等反馈', verbal_offer: '口头 Offer', offer: '已获 Offer',
  rejected: '未通过', withdrawn: '已放弃', closed: '已结束',
} as const

export type ApplicationProgress = keyof typeof applicationProgressLabels
export const applicationProgressOrder = Object.keys(applicationProgressLabels) as ApplicationProgress[]
const progressGroups: Record<ApplicationProgress, ApplicationStatus> = {
  saved: 'saved', applied: 'applied', assessment: 'applied', written: 'applied',
  interview: 'interview', first_interview: 'interview', second_interview: 'interview',
  hr_interview: 'interview', awaiting_result: 'interview', verbal_offer: 'offer', offer: 'offer',
  rejected: 'closed', withdrawn: 'closed', closed: 'closed',
}
export function applicationStatusFor(progress: ApplicationProgress): ApplicationStatus {
  return progressGroups[progress]
}

export const examPolicyLabels = { '': '未注明', required: '需要笔试', exempt: '免笔试', assessment: '仅测评' } as const
export const milestoneLabels = {
  appliedAt: '投递', assessmentAt: '测评', writtenAt: '笔试',
  firstInterviewAt: '一面', secondInterviewAt: '二面', hrInterviewAt: 'HR 面',
} as const
export type MilestoneKey = keyof typeof milestoneLabels
export interface ApplicationTracking extends Record<MilestoneKey, string | null> {
  progress: ApplicationProgress
  recruitmentType: string
  locations: string[]
  industry: string
  cohort: string
  education: string
  salary: string
  examPolicy: keyof typeof examPolicyLabels
  announcementUrl: string
  applyUrl: string
  opensOn: string | null
  deadlineOn: string | null
  deadlineNote: string
  jdText: string
  jdDocumentId: string | null
}
export interface ApplicationOrigin {
  opportunityId: string
  documentId: string | null
  sourceUrl: string
  sourceLinkKind: 'detail' | 'board'
}
export function emptyApplicationTracking(status: ApplicationStatus = 'saved'): ApplicationTracking {
  return {
    progress: status, recruitmentType: '', locations: [], industry: '', cohort: '', education: '',
    salary: '', examPolicy: '', announcementUrl: '', applyUrl: '', opensOn: null, deadlineOn: null,
    deadlineNote: '', jdText: '', jdDocumentId: null, appliedAt: null, assessmentAt: null, writtenAt: null,
    firstInterviewAt: null, secondInterviewAt: null, hrInterviewAt: null,
  }
}
