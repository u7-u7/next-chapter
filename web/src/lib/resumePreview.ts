import type { CSSProperties } from 'vue'
import { getResumeBlockStyle, parseResumeMarkdown, type ResumeBlock, type ResumeLayout } from '../../../shared/resume-templates.js'

export const resumeSample = `# 你的姓名
求职方向：填写目标岗位 ｜ 城市：填写所在地
手机：填写联系方式 ｜ 邮箱：填写常用邮箱

## 个人简介
用两三句话介绍你的经验、擅长的方向，以及与目标岗位有关的能力。

## 工作 / 实习经历
### 公司名称 · 岗位名称
起止时间：填写真实年月
- 负责什么：写清你的职责与工作范围。
- 如何完成：描述你采取的具体行动和方法。
- 做成什么：只填写有依据的结果，不添加未经核实的数字。

## 项目经历
### 项目名称 · 个人角色
- 项目背景：说明需要解决的问题。
- 个人贡献：区分团队成果与自己完成的工作。
- 项目结果：补充可核实的产出与收获。

## 教育背景
学校名称 · 专业 · 学历
起止时间：填写真实年月

## 技能与补充
- 选择与岗位有关、能够在面试中说明的技能。
- 根据自己的经历增删章节；不适用的提示请删除。`

export const resumePage = { width: 595.28 * 4 / 3, height: 841.89 * 4 / 3 }
const pixels = (points: number) => `${points * 4 / 3}px`

export function resumePaperStyle(layout: ResumeLayout): CSSProperties {
  return {
    width: `${resumePage.width}px`, minHeight: `${resumePage.height}px`,
    padding: `${pixels(layout.pageMargins.top)} ${pixels(layout.pageMargins.right)} ${pixels(layout.pageMargins.bottom)} ${pixels(layout.pageMargins.left)}`,
    color: layout.textColor, fontFamily: layout.fontFamily === 'serif' ? "'ChapterResumeSerif','Songti SC',STSong,serif" : "'ChapterResumeSans','PingFang SC','Microsoft YaHei',sans-serif",
    '--resume-accent': layout.accent, '--resume-muted': layout.mutedColor, '--resume-soft': layout.softColor,
  }
}

export function resumeBlockStyle(block: ResumeBlock, layout: ResumeLayout): CSSProperties {
  const style = getResumeBlockStyle(block, layout)
  if (block.kind === 'blank') return { height: pixels(style.after) }
  return { fontSize: pixels(style.size), lineHeight: pixels(style.size * 1.3 + style.lineGap), marginTop: pixels(style.before), marginBottom: pixels(style.after), textAlign: style.align }
}

export function previewBlocks(content: string, title: string): ResumeBlock[] { return parseResumeMarkdown(content, title) }
