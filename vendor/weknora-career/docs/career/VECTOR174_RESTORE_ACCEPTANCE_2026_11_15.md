# 私有向量／混合检索完整容器与非空恢复 · 2026-11-15

本轮补第7.3/10.4项的持久向量、owner BM25、混合结果及删除后恢复边界。复用准确`85dd32127254caeb59a7e8feeb5adb1f7059359c`完整三镜像和独立174副本，未修改业务代码、未重建镜像；原173验收实例未修改。镜像ID和原生Go1.26.11/AnyDoc/BRS/reader见[前轮完整174证据](FULL174_UPGRADE_ACCEPTANCE_2026_11_15.md)。

**所有文本和向量都是显式SYNTHETIC数值fixture，真实供应商请求0。** 它验证实际原生HTTP客户端、pgvector持久化、BM25/RRF、权限及恢复，不是百炼/OpenAI语义质量、真实相关性指标或录用概率。机器摘要见[脱敏记录](evidence/2026-11-15/vector174-restoration-proof.json)。

## 合法身份、来源及受控协议

正常注册/登录Alice、Bob、Charlie三个新合成账号。Alice通过只写成员和审计、不发送邀请消息的原生直加API，将Bob加入同空间并授予admin；Charlie留在独立空间。全程没有直接SQL伪造成员或HTTP身份。

Alice通过正规API保存并明确授权发布3份手写JD，含Unicode/emoji/组合字符，形成1个真实owner BM25语料；较长Golang原文按512 rune/64 overlap形成两片，Python与neutral各一片。Bob同空间另有1份重复Golang来源、独立owner语料。Bob发布前后Alice关键词完整JSON及分数相等，未共享统计或混入命中。

原生模型API保存固定loopback目标的空部署密钥Embedding模型；独立private YAML只开启`career_embedding`及该单一ID，其他生成/外部服务保持关闭。Alice通过正规个人凭据API加密保存只在测试服务有效的SYNTHETIC字符串，再设置日请求上限10。模型保存、凭据保存和capabilities读取没有请求该服务。

受控HTTP服务与app共享网络命名空间，仅监听127.0.0.1:19126；非root、只读、无额外capability。它只接受登记的输入SHA及测试认证，固定输出二维数值，不连接任何外部模型。不同范围有不同向量，并故意反转返回行，检查客户端按index正确归位；模型display name与材料标题均说明SYNTHETIC。

## 真实发布、查询与隔离

- 原文预览逐字核对实际范围、文本、2维和接收方；未确认时计数不变。Golang两片一次请求，Python通过正常登录页面单独预览/勾选/确认，neutral另一次明确确认。真实私有pgvector保存4行；Golang原文范围0与448分别为`[1,0]`、`[0.8,0.6]`，并未因反序响应错配。
- 浏览器单独选择3份来源，预览并明确确认`SYNTHETIC Golang`混合查询；另一次独立确认Python精确向量查询。实际保存2条查询向量；各4命中，混合ranking=`hybrid_rrf_60_v1`，没有暗中改成另一检索方式。
- 来源3批加查询2次共**5次受控HTTP、6项input、5次预算预留**；批次为`[2,1,1,1,1]`，拒绝数0。当前实现是限定owner/source/model后的精确pgvector扫描，没有HNSW/ANN或无限规模声明。
- 同空间admin Bob、跨空间Charlie读取Alice来源/查询/结果，以及Alice混入Bob来源，共11次404/no-store；失败没有新增模型请求或预算。管理员没有私有数据例外。
- 浏览器核对第一引用，512个Unicode字符与保存结果逐字一致；390px无页面横向溢出。是本页指定路径，不是完整VoiceOver或十五路由验收。

随后通过正常偏好API关闭Alice发送许可，保留同一model ID、native参数、URL、维度、个人凭据及修订。旧结果免费重读和两个原查询确认重放均不新增请求，计数仍5；新账号预算5，旧合成历史10，全局15。

## 配对备份与物理身份拒绝

保存来源、进度、回执、两份完整query/results、两个owner关键词结果及全部偏好JSON后，正式quiet174全0；空闲队列暂停，停止app/reader/fixture/UI，无其他数据库客户端。工具生成174/v3快照，**191表、15序列、1939 ACL项、4707 schema定义**，包括4条来源向量、2条查询向量、意向/运行/查询/个人密文和全部预算事实。

同一冻结窗口归档原生files卷及整个Redis持久化目录；分别10240字节（1份93字节原生文件）、15452160字节（AOF manifest/base/incr及dump共4份）。Career原件仍是BYTEA，不以空文件卷代替原件恢复。归档/manifest/配对SHA和env私下保留。

新建准确recovery标签、独立cluster/network/三卷，使用template0、单事务pg_restore并保留ACL；解包到新空卷后逐文件内容/SHA/权限/UID/GID核对。首次严格preflight退出**1**，并确认：所有191逻辑表、扩展、迁移、权限、schema和序列都匹配，失败仅来自两个旧BM25物理OID/filenode/heap身份。没有按名字接管或放宽正常保护。

默认ROLLBACK事务重绑并重建后回滚，191表/15序列重新全部相等。明确COMMIT及check-result均0，两个owner heap/index文件身份实际变化、corpus generation各+1，policy generation仍1。只允许两张物理目录的指定字段变化；其余189表包括两张向量表、意向、运行、查询、授权和预算完整指纹保持。向量引用逻辑policy/generation而非BM25物理行，没有需要重建的向量ANN索引。

## 默认关闭与同空间免费重读

恢复首启用准确85dd五服务、stock YAML、AUTO_MIGRATE=false/AUTO_RECOVER_DIRTY=false，JWT/AES身份保留，PG/Redis用新密码。实际SQL174/dirty=false、4+2向量仍在；关键词完整结果/分数保持。默认embedding关闭时，两次查询历史仍succeeded，但排名接口200并明确`model_unavailable`，不是历史丢失，也不自动降级或发送。

随后只挂与源相同的Embedding允许配置，保持model/URL/维度/个人密文/修订不变，个人发送仍false；同一fixture代码和配置在新进程计数0启动。完整五服务及fixture停机/启动（同容器ID、新Linux PID）前后均验证：

- 两份完整vector/hybrid results/citations、query view、3份来源/进度、3份发布回执、两个owner关键词结果及三账号偏好JSON完全相等。
- 原3个批次和2个查询确认重放，不新发、不拆批、不重试；fixture新epoch仍0、预算仍15。
- embedding_vectors、query_vectors、预算、intents/runs/queries及source policies共7张关键表完整指纹保持。
- 两个corpus正常身份/heap核验均0差异；来源policy generation不被物理恢复改写。

冷重启后正常网页登录，从最近查询恢复旧ID，512字符原文高亮逐字相同、390px无溢出；fixture仍0。该结论没有靠重新发布来源、重新生成向量或修改模型来获得。

## 新确认、撤销与删除后重启

额外正常开启一次合成账号发送许可，单独预览/确认新查询：只增加1个认证成功的受控HTTP及1条预算，源15条预算的排除新query后完整指纹仍相等。受控服务核对原个人测试密钥，实际验证恢复后AES解密/认证链；随后正常关闭发送许可。此时Alice6、全局16，不和此前免费重读窗口混为一组计数。

恢复副本中撤销Golang授权：其2条来源向量为0，包含该来源的旧2个和新1个整次查询连同全部query vectors都失效，6路query/view读取404；没有缩小原选择集合后继续返回结果。接着正式删除影响预览/明确级联同意删除neutral原件，它的向量也为0；Python仍1条向量、关键词结果可用，Bob完整关键词结果不变，native purge/cleanup实际待处理0，全16条预算事实保留。

观察浏览器时，来源刷新已把失效查询命中与父级原文mark清除，显示“来源已失效”；手动读取按钮此时已不在DOM，未冒称执行过那次点击。app/reader/fixture/UI再次实际停机/启动后，三次query和被删原件仍404，query vectors0、Python来源向量1、预算16，fixture新epoch0，没有复活或隐式重发。

## 源未变与收尾

目标操作结束后，源只先开PG/Redis：全部191表、15序列、ACL/schema和原两个物理语料身份都与冻结快照相等。源恢复stock默认配置并移除fixture，原4条来源向量/2条查询向量/15条预算保留，关键词JSON/分数不变；排名历史仍在，默认关闭时明确不可用。发送许可始终保持关闭。

最终源与目标两个174五服务栈停机保卷，fixture停机或移除，四条所属转发取消，浏览器空间结束。本轮没有构建或临时swap；原173实例仍五服务healthy且未修改。私有原始日志、凭据、授权键、fixture配置和备份不上传。

首次seed校验把人工JD入口裁剪外层空白前的文本当作已保存文本摘要，正确被断言拒绝；读回后使用同一已有文档/幂等键的规范化文本，后续分片与引用严格对照保存版本，没有改业务实现或重建账号来规避。当前证据代码仍85dd，本轮仅增加文档。

## 未完成范围

SYNTHETIC数值不证明真实embedding语义质量、人工相关性或因果优劣；没有真实DeepSeek/百炼调用，旧密钥仍未撤销。更多模型空间、规模/并发、繁忙/在途恢复、备份后撤销合并、OpenViking非空完整容器恢复、独立资产保留、全部业务/VoiceOver及货币成本仍待。当前正常静态恢复不授权重放活跃模型任务，也不证明备份/WAL/提供方物理擦除或全产品完成。

![恢复后历史混合查询的512字符原文核对](evidence/2026-11-15/vector174-restored-reference-mobile.png)
