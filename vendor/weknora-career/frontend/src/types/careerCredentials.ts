export type CredentialMode='personal'|'deployment'|'blocked'
export interface CredentialState{model_id:string;revision:number;mode:CredentialMode;updated_at:string}
export interface CredentialTarget extends CredentialState{provider:string;model_name:string;destination:string;model_type?:'KnowledgeQA'|'Embedding'}
export interface CredentialPage{encryption_available:boolean;targets:CredentialTarget[];stored:CredentialState[]}
export interface CredentialWrite{expected_revision:number;mode:CredentialMode;api_key:string}
