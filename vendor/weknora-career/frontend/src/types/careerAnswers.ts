import type{KnowledgeHit}from './careerKnowledge'
export interface AnswerModel{id:string;provider:string;model_name:string;destination:string}
export interface AnswerCapabilities{available:boolean;reason:string;models:AnswerModel[]}
export interface AnswerIssue{question:string;model_id:string;mode:'keyword'|'vector'|'hybrid';query_id:string;selections:{policy_id:string;generation:number}[]}
export interface AnswerCitation{candidate_id:string;start:number;end:number;quote:string}
export interface AnswerClaim{text:string;citations:AnswerCitation[]}
export interface AnswerOutput{status:'answered'|'insufficient_evidence';claims:AnswerClaim[]}
export interface AnswerTokenUsage { prompt_tokens: number; completion_tokens: number; total_tokens: number }
export interface AnswerRateQuote { currency: string; prompt_micros_per_million: number; completion_micros_per_million: number }
export interface AnswerCostEstimate { rate: AnswerRateQuote; amount_picos: string }
export interface AnswerView{id:string;question:string;mode:AnswerIssue['mode'];query_id:string|null;model_id:string;provider:string;model_name:string;destination:string;messages:{role:string;content:string}[];evidence:KnowledgeHit[];status:'awaiting_consent'|'sending'|'succeeded'|'unknown'|'cancelled'|'no_evidence';error_code:string;delivery_may_have_occurred:boolean;created_at:string;expires_at:string;output:AnswerOutput|null;token_usage?:AnswerTokenUsage;rate_quote?:AnswerRateQuote;estimated_cost?:AnswerCostEstimate;citations:KnowledgeHit[]}

export function answerTokenUsageText(usage?: AnswerTokenUsage) {
  return usage
    ? `提供方 token 用量 · 输入 ${usage.prompt_tokens} · 输出 ${usage.completion_tokens} · 合计 ${usage.total_tokens}`
    : '未取得提供方 token 用量'
}

function decimalUnits(digits: string, places: number) {
  const padded = digits.padStart(places + 1, '0')
  const fraction = padded.slice(-places).replace(/0+$/, '')
  return padded.slice(0, -places) + (fraction ? `.${fraction}` : '')
}

export function answerRateQuoteText(rate: AnswerRateQuote) {
  return `配置费率（每百万 token）· ${rate.currency} 输入 ${decimalUnits(String(rate.prompt_micros_per_million), 6)} · 输出 ${decimalUnits(String(rate.completion_micros_per_million), 6)}`
}

export function answerCostEstimateText(estimate: AnswerCostEstimate) {
  return `估算费用 · ${formatAnswerCostAmount(estimate.rate.currency, estimate.amount_picos)}`
}

export function formatAnswerCostAmount(currency: string, amountPicos: string) {
  return `${currency} ${decimalUnits(amountPicos, 12)}`
}
