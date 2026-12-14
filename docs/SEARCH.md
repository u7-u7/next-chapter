# 私有资料检索

在「我的简历」或「目标岗位」选择检索模式。举例来说，保存一份含有「维护 Kubernetes 集群」的岗位，等待索引完成，再搜索 `K8s`。向量和混合模式都可以使用这组别名。检索过程在本站运行，不调用外部模型，也不需要额外 Key。将资料发送给 AI 的确认和额度规则保持不变。

| 模式 | 召回和排序 | 适合的查询 |
| --- | --- | --- |
| 关键词 `keyword` | PostgreSQL 中已有的私有 BM25 索引 | 项目名、岗位术语 |
| 向量 `vector` | 对已授权原文分块构造稀疏向量，以余弦相似度排序，忽略零相似度 | `K8s` 与 `Kubernetes`、`machine learning` 与「机器学习」 |
| 混合 `hybrid` | 两路各取前 20 个候选，用倒数排名融合（RRF），按来源和原文区间去重 | 默认模式，适合短语与技术词混合的查询 |

## 数据边界

1. 浏览器向 `POST /api/rag/search` 提交 `query`、可选的 `documentIds` 和 `mode`。未指定资料时排除归档项。指定资料时只检索本人选中的已发布版本。AI 工具同样限制在本次已授权的资料中。
2. [Node 适配器](../server/src/rag/client.ts) 沿用登录凭据和资料版本标识，每批最多 20 份。返回的 `mode` 表示实际模式。旧版 Career 没有回传 `X-Career-Search-Mode` 时识别为关键词模式。若升级过程中不同批次的模式不一致，请求会中止，避免混用不同分数。
3. [Career 仓储](../vendor/weknora-career/internal/application/repository/career_native_index_search.go) 在相同授权事务中验证租户、账号、发布记录、原文摘要与每个分块。撤权、版本变化、索引待清理或证据核对失败时拒绝查询，不放宽资料范围。两路结果都经过原文引用定位和 Node 二次校验。
4. [向量编码器](../vendor/weknora-career/internal/infrastructure/careersparse/vector.go) 使用二值词频、汉字二元组和有限的中英文技能映射。向量仅在请求期间计算，不保存到数据库或跨用户缓存。无需迁移或重建已发布索引。

## 边界与验证

稀疏向量只覆盖现有词项和映射，无法识别任意同义句。向量检索耗时随选中原文长度增加。混合模式每批独立排名，每路贡献为 `1 / (60 + 名次)`，多个批次按融合分数合并，最多返回 20 条。分数不代表百分比或匹配概率。

```sh
node --import tsx --test server/test/rag-client.test.ts server/test/rag-search.test.ts
cd vendor/weknora-career
go test ./internal/infrastructure/careersparse
```

实现参考 [scikit-learn 文本特征提取](https://scikit-learn.org/stable/modules/feature_extraction.html#text-feature-extraction) 和 [pgvector 的混合检索说明](https://github.com/pgvector/pgvector#hybrid-search)，复用仓库已有的 [RRF 融合函数](../vendor/weknora-career/internal/application/repository/career_vector_search.go)。本路径不依赖外部嵌入服务。
