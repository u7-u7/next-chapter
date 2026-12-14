// Package careersparse computes local, request-scoped text vectors without
// persisting or sending private text to an embedding service.
package careersparse

import (
	"math"
	"strings"
	"unicode"
)

// Equal axis names let a query match common skills across languages. Aliases
// for Latin text only match whole tokens (e.g. Java never matches JavaScript).
var aliases = map[string]string{
	"js": "javascript", "ts": "typescript", "k8s": "kubernetes", "golang": "go",
	"pg": "postgresql", "postgres": "postgresql", "py": "python",
	"ai": "人工智能", "ml": "机器学习", "nlp": "自然语言处理", "llm": "大模型",
	"cv": "计算机视觉", "qa": "质量保证", "devops": "开发运维",
	"frontend": "前端", "backend": "后端", "testing": "测试", "automation": "自动化",
	"database": "数据库", "cache": "缓存", "container": "容器", "distributed": "分布式",
	"concurrency": "并发", "microservices": "微服务", "performance": "性能",
	"analytics": "分析", "growth": "增长", "retention": "留存", "conversion": "转化",
	"marketing": "营销", "operations": "运营", "recruitment": "招聘",
}

var phrases = map[string]string{
	"人工智能": "人工智能", "机器学习": "机器学习", "自然语言处理": "自然语言处理",
	"计算机视觉": "计算机视觉", "质量保证": "质量保证", "开发运维": "开发运维",
	"大模型": "大模型", "数据库": "数据库", "自动化": "自动化", "分布式": "分布式", "微服务": "微服务",
	"降本": "成本优化", "降低成本": "成本优化", "节约成本": "成本优化",
	"提效": "效率优化", "提升效率": "效率优化", "提高效率": "效率优化",
	"machine learning": "机器学习", "artificial intelligence": "人工智能",
	"natural language processing": "自然语言处理", "computer vision": "计算机视觉",
}

// Binary term frequencies keep repeated skill lists from dominating the score.
// The norm is precomputed once per query. No document or tenant global cache.
type Vector struct {
	terms map[string]struct{}
	norm  float64
}

func Encode(text string) Vector {
	terms := make(map[string]struct{})
	lower := strings.ToLower(text)
	var prev rune
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		token := strings.TrimRight(lower[start:end], ".")
		if alias, ok := aliases[token]; ok {
			token = alias
		}
		if token != "" {
			terms[token] = struct{}{}
		}
		start = -1
	}
	for i, r := range lower {
		if unicode.Is(unicode.Han, r) {
			flush(i)
			if prev != 0 {
				terms[string([]rune{prev, r})] = struct{}{}
			}
			prev = r
			continue
		}
		prev = 0
		if unicode.IsLetter(r) || unicode.IsNumber(r) || (start >= 0 && strings.ContainsRune(".+#", r)) {
			if start < 0 {
				start = i
			}
		} else {
			flush(i)
		}
	}
	flush(len(lower))
	for phrase, concept := range phrases {
		if strings.Contains(lower, phrase) {
			terms[concept] = struct{}{}
		}
	}
	return Vector{terms, math.Sqrt(float64(len(terms)))}
}

func (v Vector) Cosine(other Vector) float64 {
	if v.norm == 0 || other.norm == 0 {
		return 0
	}
	var common float64
	if len(other.terms) < len(v.terms) {
		v, other = other, v
	}
	for term := range v.terms {
		if _, ok := other.terms[term]; ok {
			common++
		}
	}
	return min(1, common/(v.norm*other.norm))
}
