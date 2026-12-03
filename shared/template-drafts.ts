export interface TemplateDraftSummary { id: string; title: string; templateId: string; revision: number; updatedAt: string }
export interface TemplateDraft extends TemplateDraftSummary { content: string; resumeId: string | null; approvedId: string | null }
