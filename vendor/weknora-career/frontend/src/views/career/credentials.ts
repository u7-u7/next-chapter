import type{CredentialPage,CredentialState}from '../../types/careerCredentials'
import{preferenceStatus}from './preferences'
export function credentialStateValid(v:CredentialState){return !!v&&typeof v.model_id==='string'&&Number.isSafeInteger(v.revision)&&v.revision>=0&&['personal','deployment','blocked'].includes(v.mode)}
export function credentialPageValid(v:CredentialPage){return !!v&&typeof v.encryption_available==='boolean'&&Array.isArray(v.targets)&&Array.isArray(v.stored)&&v.stored.every(credentialStateValid)&&v.targets.every(x=>credentialStateValid(x)&&typeof x.provider==='string'&&typeof x.model_name==='string'&&typeof x.destination==='string'&&(x.model_type===undefined||['KnowledgeQA','Embedding'].includes(x.model_type)))}
export function credentialKeyValid(value:string){return value.length>0&&value.length<=4096&&/^[\x21-\x7e]+$/.test(value)}
export function credentialInputTransport(protocol:string,hostname:string){return protocol==='https:'||['127.0.0.1','localhost','[::1]','::1'].includes(hostname)}
export function credentialModeLabel(mode:string){return mode==='personal'?'个人密钥已加密保存（未验证供应商）':mode==='blocked'?'此模型已停用':'使用部署凭据（可用性另行核对）'}
export function credentialError(e:unknown){const s=preferenceStatus(e);if(s===409)return '配置已在另一页面变化。密钥输入已清空，请读取最新状态后重新核对。';if([400,422].includes(s??0))return '密钥或模型选项不符合要求。密钥输入已清空。';if([401,403,404].includes(s??0))return '个人凭据访问已失效，旧输入与状态已清除。';return '保存结果未确认，密钥输入已清空。请读取最新状态；不会自动重试或回显密钥。'}
