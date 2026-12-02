export interface PreferenceFields {preferred_chat_model_id:string;allow_model_transmission:boolean;allow_interview_memory:boolean;daily_model_call_limit:number}
export interface CareerPreferences extends PreferenceFields{revision:number;created_at:string;updated_at:string}
export interface DailyAnswerEstimate { currency: string; amount_picos: string; requests: number }
export interface DailyAnswerUsage {
  reserved_requests: number
  reported_requests: number
  reported_failures: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  estimates: DailyAnswerEstimate[]
}
export interface PreferenceUsage{utc_date:string;reserved_requests:number;remaining_requests:number;answers?:DailyAnswerUsage}
export interface PreferenceModel{id:string;provider:string;model_name:string;destination:string}
export interface PreferencePage{preferences:CareerPreferences;usage:PreferenceUsage;models:PreferenceModel[];models_available:boolean}
export interface PreferenceWrite extends PreferenceFields{expected_revision:number}
