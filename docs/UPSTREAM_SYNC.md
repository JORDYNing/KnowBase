# KnowBase 与 WeKnora 的源码同步记录

2026-12-08 比对并合入 WeKnora 的 main 分支从共同基线起的 1,131 个提交。KnowBase 源码版本由 0.8.2 更新为 0.9.1。下次同步可从下表的上游提交继续比对。已部署实例的运行版本可在「设置 → 系统信息」中查看。

| 项目 | 提交或范围 |
| --- | --- |
| 本轮共同基线 | `150d8cc605ed9305a5fc4ad1b8789dae238decce` |
| 合入的上游提交 | `f32dc4bcd3cd81c1b1e246d0352d0555ee7ee6c2` |
| 本轮比对的本地来源 | 工作区源码快照，含公开 KnowBase 分支之后的本地修改 |
| 下轮比对起点 | 以上合入的上游提交 |

上游新增了内置助手、子智能体协作、定时任务、操作审批和凭据库。知识库更新包括图片检索、OCR 校正、保留旧索引的重解析，以及 Wiki 进度管理。数据源新增 Nextcloud，并更新飞书、Confluence 和 Notion 同步。[上游提交区间](https://github.com/Tencent/WeKnora/compare/150d8cc605ed9305a5fc4ad1b8789dae238decce...f32dc4bcd3cd81c1b1e246d0352d0555ee7ee6c2)

## 项目定制

- Go 模块使用 `github.com/JORDYNing/KnowBase`，配置使用 `GAMELIB_` 前缀，项目镜像使用 `knowbase/`。
- 人员使用飞书登录，由团队审批加入空间 10000。知识库与智能体继续按本项目的团队访问规则授权。上游依赖跨空间共享、独立云解析及旧发布渠道的代码按现有功能范围适配。
- 保留 YouTube 搜索、字幕入库、SteamDB 和微信公众号文章读取。原工作区缺失的 YouTube 客户端及测试取自 [KnowBase 的功能分支](https://github.com/JORDYNing/KnowBase/tree/9f56ab49ded270282ed3d4e6be6c680326f64ee8/internal/infrastructure/youtube)。
- REST 技能下载使用项目自己的嵌入式技能包。其三个源文件从项目已发布的 ZIP 恢复，已按交付记录核对 SHA-256。

## 数据库迁移

| 数据库 | 已有的本地迁移 | 本轮引入的上游编号 | 对应的本地编号 |
| --- | --- | --- | --- |
| PostgreSQL | 115–118 | 115–142 | 119–146 |
| SQLite | 35–38 | 35–55 | 39–59 |

编号以本项目迁移文件为准。已有库从记录的本地版本继续升级，空库按同一套文件顺序初始化。下次同步时，从上游 PostgreSQL 142、SQLite 55 之后继续比对，并检查之后是否又增加了本地迁移。

已在临时 PostgreSQL 16 和 SQLite 库验证空库初始化和从本地旧版本升级。PostgreSQL 验证使用了关闭向量扩展的路径。默认 Compose 更新了 ParadeDB 镜像；服务器配置另行固定数据库镜像，此次未验证服务器镜像中的 `pg_search` 和 `vector` 扩展升级。

## 合并验证

- 后端使用 Go 1.26.11 通过 `go test -tags sqlite_fts5 ./...`、`go vet -tags sqlite_fts5 ./...` 和服务端编译。CLI 和 Go SDK 分别在自己的模块中通过测试。Lite 端到端测试使用本地飞书身份提供方，覆盖登录、文档入库、检索和流式问答。
- 前端使用 Node 24 通过类型检查、生产构建和 3,081 项测试，其中一项单独启用真实 Chromium 验证浏览器接管。
- DocReader 使用 Python 3.10.18 运行 665 项测试，647 项通过、18 项按环境跳过。Go 客户端连接本地 DocReader，通过带鉴权的 gRPC 读取网页和文档。
- 默认 Compose 配置及服务器覆盖配置通过解析。Helm chart 通过 lint 和 15 项测试。文档站通过构建、站内链接检查和 Chrome 集成测试。
