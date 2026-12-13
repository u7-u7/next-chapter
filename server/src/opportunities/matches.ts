// Only a bounded vocabulary can leave the resume reader. No names, contact
// information or arbitrary resume text are passed to SQL or stored in searches.
const skills = [
  '数据分析', '数据治理', '数据仓库', '机器学习', '深度学习', '大语言模型', '大模型', '自然语言处理', '计算机视觉', '推荐系统',
  '前端', '后端', '测试开发', '自动化测试', '质量管理', '嵌入式', '运维', '信息安全', '网络安全', '软件开发', '云计算',
  '产品经理', '用户研究', '需求分析', '产品设计', '交互设计', '平面设计', '视觉设计', '工业设计', '项目管理', '供应链',
  '用户运营', '内容运营', '新媒体', '电商', '市场营销', '品牌推广', '客户成功', '销售', '采购', '物流', '人力资源', '招聘',
  '财务分析', '会计', '审计', '法务', '机械设计', '电气工程', '土木工程', '生物医药', '临床', '教学', '翻译',
  'Python', 'Java', 'JavaScript', 'TypeScript', 'Node.js', 'Golang', 'Go', 'C++', 'C#', 'Rust', 'Swift', 'Kotlin', 'React', 'Vue',
  'Linux', 'Spring', 'Docker', 'Kubernetes', 'Redis', 'SQL', 'MySQL', 'PostgreSQL', 'Spark', 'Hadoop', 'PyTorch', 'TensorFlow',
  'Excel', 'Tableau', 'Power BI', 'Figma', 'Photoshop', 'AutoCAD', 'Android', 'iOS', 'SEO', 'CRM', 'ERP', 'SaaS',
]

export function skillPattern(skill: string) {
  return /^[a-z]/i.test(skill) ? `(^|[^a-z0-9_])${skill.replace(/[.+]/g, '\\$&')}([^a-z0-9_]|$)` : skill
}

export function resumeSkills(text: string) {
  const normalized = text.normalize('NFKC').toLowerCase()
  return skills.map(skill => ({ skill, hits: normalized.match(new RegExp(skillPattern(skill), 'gi'))?.length ?? 0 }))
    .filter(item => item.hits > 0).sort((a, b) => b.hits - a.hits).slice(0, 8).map(item => item.skill)
}
