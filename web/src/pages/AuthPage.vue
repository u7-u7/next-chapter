<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import type { User } from '../../../shared/contracts'
import { api, ApiError } from '../lib/api'

const emit = defineEmits<{ authenticated: [user: User] }>()
const registering = ref(false)
const name = ref('')
const email = ref('')
const password = ref('')
const showPassword = ref(false)
const busy = ref(false)
const error = ref('')
const emailInput = ref<HTMLInputElement | null>(null)
let request: AbortController | null = null
let alive = true

async function submit() {
  if (busy.value) return
  if (registering.value && (password.value.length < 8 || password.value.length > 32 || !/[A-Za-z]/.test(password.value) || !/[0-9]/.test(password.value))) {
    error.value = '密码需为 8–32 位，至少包含一个字母和一个数字。'
    return
  }
  if (registering.value && (name.value.trim().length < 2 || name.value.trim().length > 20)) {
    error.value = '名字请填写 2–20 个字符。'
    return
  }
  busy.value = true; error.value = ''; request = new AbortController()
  try {
    const result = await api<{ user: User }>(`/api/auth/${registering.value ? 'register' : 'login'}`, {
      method: 'POST', signal: request.signal,
      body: JSON.stringify({ email: email.value.trim(), password: password.value, ...(registering.value ? { name: name.value.trim() } : {}) }),
    })
    if (!alive) return
    if (!result.user?.id) throw new Error('Incomplete authentication response')
    password.value = ''; emit('authenticated', result.user)
  } catch (cause) {
    if (alive) error.value = cause instanceof ApiError ? cause.message : '暂时无法连接服务，请稍后重试。你填写的内容仍在。'
  } finally { if (alive) busy.value = false }
}
async function toggleMode() {
  if (busy.value) return
  registering.value = !registering.value; password.value = ''; showPassword.value = false; error.value = ''
  await nextTick(); emailInput.value?.focus()
}
onMounted(() => emailInput.value?.focus())
onUnmounted(() => { alive = false; request?.abort(); password.value = '' })
</script>

<template>
  <main class="auth-page">
    <a class="auth-brand" href="/" aria-label="下一程首页"><span class="auth-brand-symbol" aria-hidden="true"><svg width="25" height="25" viewBox="0 0 28 28" fill="none"><path d="M6 5h11l5 5v13H6V5Z" stroke="currentColor" stroke-width="1.5"/><path d="M17 5v6h5M10 14h8m-8 4h6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg></span><span>下一程<span class="auth-brand-dot">.</span></span></a>
    <div class="auth-top-note">求职路上，好好准备。</div>
    <section class="auth-story" aria-labelledby="auth-story-title">
      <div class="auth-story-content">
        <p class="auth-eyebrow">A LITTLE PREPARATION. A NEW CHAPTER.</p>
        <h1 id="auth-story-title">下一程，<br>从真实的你开始。</h1>
        <p class="auth-description">把简历、面试和每一次准备，<br>写进同一本求职笔记。</p>
        <div class="auth-tags"><span>简历打磨</span><span>面试练习</span><span>投递记录</span></div>
        <div class="auth-illustration" aria-hidden="true"><svg viewBox="0 0 460 280" fill="none"><path d="M28 247c72 17 124 15 174-2 64-23 128-30 218-9" stroke="#dfd6c9"/><rect x="126" y="31" width="235" height="224" rx="6" transform="rotate(7 126 31)" fill="#e8e0d2" stroke="#d8cdbd"/><g transform="rotate(-5 209 133)"><rect x="80" y="14" width="238" height="240" rx="6" fill="#faf9f5" stroke="#d8cdbd"/><circle cx="112" cy="46" r="5" fill="#cc785c"/><path d="M128 43h64m-64 9h38" stroke="#b9ad9d" stroke-width="2" stroke-linecap="round"/><path d="M104 76h188" stroke="#e6dfd8"/><text x="104" y="103" fill="#3d3d3a" font-size="13" font-family="'Songti SC', serif">每一段经历，都值得好好表达。</text><path d="M104 124h154m-154 11h177m-177 11h121" stroke="#d8cfc1" stroke-width="3" stroke-linecap="round"/><path d="M104 172h55" stroke="#cc785c" stroke-width="3" stroke-linecap="round"/><path d="M104 189h177m-177 11h151m-151 11h166m-166 11h95" stroke="#d8cfc1" stroke-width="3" stroke-linecap="round"/></g><g transform="rotate(4 342 181)"><rect x="281" y="148" width="139" height="76" rx="9" fill="#efe9de" stroke="#d8cdbd"/><circle cx="303" cy="171" r="8" fill="#cc785c" fill-opacity=".16"/><path d="m299 171 3 3 5-6" stroke="#a9583e" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/><text x="318" y="175" fill="#3d3d3a" font-size="11" font-family="sans-serif">下一步，由你决定</text><path d="M298 195h92m-92 10h59" stroke="#c7bcac" stroke-width="2" stroke-linecap="round"/></g><path d="m367 58 3-13 3 13 13 3-13 3-3 13-3-13-13-3 13-3Z" fill="#cc785c"/><path d="m52 183 2-8 2 8 8 2-8 2-2 8-2-8-8-2 8-2Z" fill="#c7bcac"/></svg></div>
        <div class="auth-key-note"><svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><circle cx="8" cy="8" r="4"/><path d="m11 11 9 9m-5-5 3-3m0 6 3-3" stroke-linecap="round"/></svg><p><strong>每个人自己的 API Key</strong><span>连接自己的模型服务，资料由你确认后发送。</span></p></div>
      </div>
    </section>
    <section class="auth-form-section" aria-labelledby="auth-form-title">
      <div class="auth-form-card">
        <header><p class="auth-eyebrow">{{ registering ? 'A SPACE FOR YOUR NEXT STEP' : 'YOUR CAREER WORKSPACE' }}</p><h2 id="auth-form-title">{{ registering ? '写下你的下一程。' : '欢迎回来。' }}</h2><p>{{ registering ? '创建账号，开始整理属于你的求职准备。' : '继续准备你的下一程。' }}</p></header>
        <form @submit.prevent="submit">
          <fieldset :disabled="busy">
            <div v-if="registering" class="auth-field"><label for="auth-name">用户名</label><input id="auth-name" v-model="name" name="name" autocomplete="username" placeholder="起一个工作区里还没人用的名字" required minlength="2" maxlength="20" /></div>
            <div class="auth-field"><label for="auth-email">邮箱</label><input id="auth-email" ref="emailInput" v-model="email" name="email" type="email" autocomplete="email" placeholder="you@example.com" required maxlength="254" /></div>
            <div class="auth-field"><label for="auth-password">密码</label><div class="auth-password"><input id="auth-password" v-model="password" name="password" :type="showPassword ? 'text' : 'password'" :autocomplete="registering ? 'new-password' : 'current-password'" :placeholder="registering ? '8–32 位，包含字母和数字' : '输入你的密码'" :pattern="registering ? '(?=.*[A-Za-z])(?=.*[0-9]).{8,32}' : undefined" :title="registering ? '8–32 位，至少包含一个字母和一个数字' : undefined" required minlength="8" :maxlength="registering ? 32 : 128" /><button type="button" :aria-label="showPassword ? '隐藏密码' : '显示密码'" :aria-pressed="showPassword" @click="showPassword = !showPassword"><svg v-if="!showPassword" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/></svg><span v-else>隐藏</span></button></div><p v-if="registering" class="auth-password-help">8–32 位，至少包含一个字母和一个数字。</p></div>
            <p v-if="error" class="auth-error" role="alert">{{ error }}</p>
            <button class="auth-submit" type="submit">{{ busy ? registering ? '正在创建…' : '正在登录…' : registering ? '创建我的空间' : '进入我的空间' }}<svg v-if="!busy" width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M4 12h15m-6-6 6 6-6 6" stroke-linecap="round" stroke-linejoin="round"/></svg></button>
          </fieldset>
        </form>
        <div class="auth-mode-switch"><span>{{ registering ? '已经有账号？' : '第一次来到这里？' }}</span><button type="button" :disabled="busy" @click="toggleMode">{{ registering ? '返回登录' : '创建账号' }}<span aria-hidden="true">↗</span></button></div>
        <footer class="auth-form-note"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3m-4 4v3"/></svg><span>你的资料和模型连接，按账号独立管理。</span></footer>
      </div>
    </section>
  </main>
</template>

<style scoped>
.auth-page{display:flex;position:relative;min-height:100dvh;background:#faf9f5;color:#141413;font-family:Inter,'Noto Sans SC','PingFang SC','Microsoft YaHei',sans-serif;line-height:1.6}.auth-page *{box-sizing:border-box}.auth-brand{position:absolute;top:34px;left:48px;display:flex;align-items:center;gap:10px;color:#141413;text-decoration:none;font-family:'Noto Serif SC','Songti SC',serif;font-size:var(--text-brand);z-index:1}.auth-brand-symbol{color:#a9583e;display:grid;place-items:center}.auth-brand-dot{color:#cc785c;margin-left:2px}.auth-top-note{position:absolute;right:47px;top:40px;color:var(--muted);font-size:var(--text-secondary);letter-spacing:1px}.auth-story{flex:0 0 53%;background:#f5f0e8;border-right:1px solid #e6dfd8;padding:135px clamp(36px,6vw,94px) 50px;display:flex;align-items:center}.auth-story-content{max-width:36rem;width:100%;margin:0}.auth-eyebrow{color:#a9583e;font-size:var(--text-micro);font-weight:600;letter-spacing:2px;margin:0 0 24px}.auth-story h1{font-family:'Noto Serif SC','Songti SC',serif;font-size:var(--text-hero);font-weight:400;line-height:1.5;letter-spacing:0;margin:0 0 18px}.auth-description{font-size:var(--text-body);line-height:1.9;color:#6c6a64;margin:0 0 25px}.auth-tags{display:flex;gap:8px;flex-wrap:wrap}.auth-tags span{font-size:var(--text-secondary);color:#6c6a64;border:1px solid #dcd3c7;border-radius:99px;padding:4px 12px}.auth-illustration{width:calc(100% + 30px);margin:28px 0 8px -17px}.auth-illustration svg{display:block;width:100%;height:auto}.auth-key-note{display:flex;gap:11px;align-items:flex-start;border-top:1px solid #e0d7cb;padding-top:23px;color:#a9583e}.auth-key-note svg{flex-shrink:0;margin-top:2px}.auth-key-note p{margin:0}.auth-key-note strong{display:block;font-size:var(--text-body);font-weight:500;color:#3d3d3a;margin-bottom:5px}.auth-key-note span{font-size:var(--text-secondary);color:#6c6a64;line-height:1.8}.auth-form-section{flex:0 0 47%;display:flex;align-items:center;justify-content:center;padding:130px clamp(30px,4vw,70px) 60px}.auth-form-card{width:100%;max-width:28rem}.auth-form-card header{margin-bottom:30px}.auth-form-card header .auth-eyebrow{margin-bottom:16px;font-size:var(--text-micro)}.auth-form-card h2{font-family:'Noto Serif SC','Songti SC',serif;font-size:var(--text-page);line-height:1.5;font-weight:400;margin:0 0 10px}.auth-form-card header>p:last-child{color:#6c6a64;font-size:var(--text-body);line-height:1.8;margin:0}.auth-page fieldset{border:0;padding:0;margin:0;min-width:0}.auth-field{margin-bottom:22px}.auth-field label{display:block;font-size:var(--text-control);font-weight:500;color:#3d3d3a;margin-bottom:9px}.auth-field input{border:1px solid #d8d0c4;border-radius:8px;width:100%;height:3.125rem;padding:11px 13px;color:#141413;background:#faf9f5;font:inherit;font-size:var(--text-body)}.auth-field input::placeholder{color:var(--muted)}.auth-field input:focus{outline:none;border-color:#a9583e;box-shadow:0 0 0 3px #cc785c18}.auth-password-help{font-size:var(--text-secondary);line-height:1.8;color:var(--muted);margin:8px 0 0}.auth-password{display:flex;border:1px solid #d8d0c4;border-radius:8px;overflow:hidden}.auth-password:focus-within{border-color:#a9583e;box-shadow:0 0 0 3px #cc785c18}.auth-password input{border:0;flex:1;min-width:0;border-radius:0}.auth-password input:focus{box-shadow:none}.auth-password button{display:grid;place-items:center;border:0;background:transparent;color:#6c6a64;min-width:44px;min-height:44px;padding:0 10px;font:inherit;font-size:var(--text-control);cursor:pointer}.auth-submit{display:flex;align-items:center;justify-content:center;gap:16px;background:#a9583e;color:#fff;border:1px solid #a9583e;border-radius:8px;font:inherit;font-size:var(--text-control);font-weight:500;width:100%;min-height:3.125rem;cursor:pointer;margin-top:6px}.auth-submit:active{background:#90462f}.auth-page button:disabled,.auth-page fieldset:disabled{opacity:.6;cursor:not-allowed}.auth-mode-switch{display:flex;justify-content:center;align-items:center;gap:8px;color:var(--muted);font-size:var(--text-secondary);margin:23px 0 28px}.auth-mode-switch button{display:flex;align-items:center;gap:4px;border:0;background:transparent;color:#a9583e;font:inherit;padding:6px;cursor:pointer;font-size:var(--text-control);min-height:2.75rem}.auth-form-note{display:flex;justify-content:center;align-items:center;gap:7px;padding-top:23px;border-top:1px solid #e6dfd8;color:var(--muted);font-size:var(--text-secondary)}.auth-form-note svg{flex-shrink:0}.auth-error{padding:11px 13px;border:1px solid #a43b3633;background:#a43b3607;border-radius:8px;color:#8e3530;font-size:var(--text-control);line-height:1.8;margin:0 0 18px;overflow-wrap:anywhere}.auth-page button:focus-visible,.auth-page a:focus-visible{outline:2px solid #a9583e;outline-offset:3px}@media(max-width:1000px){.auth-story{padding-left:36px;padding-right:36px}.auth-form-section{padding-left:35px;padding-right:35px}.auth-story h1{font-size:var(--text-page)}.auth-brand{left:35px;font-size:var(--text-brand)}}@media(max-width:760px){.auth-page{flex-direction:column;padding-top:94px}.auth-brand{top:26px;left:25px;font-size:var(--text-brand)}.auth-top-note{right:25px;top:35px;font-size:var(--text-secondary);letter-spacing:0}.auth-form-section{flex:0 0 auto;order:-1;padding:30px 27px 44px}.auth-form-card{max-width:28rem}.auth-form-card h2{font-size:var(--text-page)}.auth-story{flex:0 0 auto;padding:34px 27px 38px;border-right:0;border-top:1px solid #e6dfd8}.auth-story-content{max-width:400px}.auth-story .auth-eyebrow{font-size:var(--text-micro);margin-bottom:16px}.auth-story h1{font-size:var(--text-page);line-height:1.5;margin-bottom:13px}.auth-story h1 br,.auth-description br{display:none}.auth-description{font-size:var(--text-body);margin-bottom:18px}.auth-illustration{display:none}.auth-key-note{margin-top:24px;padding-top:19px}}@media(prefers-reduced-motion:reduce){.auth-page *{transition:none!important;animation:none!important}}
</style>
