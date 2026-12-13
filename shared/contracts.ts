import type { ApplicationOrigin, ApplicationStatus, ApplicationTracking } from './application-tracker.js'

export interface User { id: string; tenantId: number; name: string; email: string }
export interface RagDocument { id: string; kind: 'resume' | 'job'; title: string; company: string; revision: number; versionId: string; createdAt: string; updatedAt: string; status: 'stored' | 'processing' | 'ready' | 'failed'; fileName?: string; text?: string; policyId?: string; generation?: number; error?: string }
export interface RagHit { id: string; documentId?: string; title?: string; text: string; score: number; source: { policyId: string; generation: number; versionId?: string; start?: number; end?: number; basis?: Record<string, unknown>; evidence?: Record<string, unknown> } }
export type ProviderApi = 'openai-completions' | 'openai-responses' | 'anthropic-messages'
export interface ProviderDefinition { name: string; baseUrl: string; api: ProviderApi; models: { id: string; name: string }[]; templateId?: 'deepseek' | 'openai' | 'anthropic' }
export interface Provider extends Omit<ProviderDefinition, 'api'> { id: string; api?: ProviderApi; custom?: boolean; configured: boolean; enabled: boolean; revision: number; updatedAt: string | null; testedAt?: string | null }
export interface Preferences { providerId: string; modelId: string; allowAi: boolean; dailyLimit: number; revision: number }
export interface Settings { providers: Provider[]; preferences: Preferences; usage: { requests: number; remaining: number } }
export interface ChatMessage { role: 'user' | 'assistant'; content: string; createdAt: string; citations?: RagHit[] }
export interface Session { sessionTokens?: number; legacySession?: boolean; id: string; kind: 'chat' | 'interview'; title: string; documentIds: string[]; messages: ChatMessage[]; updatedAt: string; canReview?: boolean; activeTaskId?: string | null }
export interface Task { id: string; documentIds?: string[]; kind: 'chat' | 'rewrite' | 'interview' | 'review'; sessionId: string | null; status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'interrupted'; output: string; error: string | null; citations: RagHit[]; usage?: { input: number; output: number; total: number }; createdAt: string; updatedAt: string }
export interface ApprovedVersion { id: string; resumeId: string; taskId: string; title: string; content: string; version: number; createdAt: string }
export interface Application { id: string; company: string; role: string; status: ApplicationStatus; notes: string; nextAt: string | null; tracking: ApplicationTracking; origin: ApplicationOrigin | null; revision: number; createdAt: string; updatedAt: string }
