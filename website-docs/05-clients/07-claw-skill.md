# Gamelib Skill

Gamelib Skill 通过当前实例的 REST API 为智能体提供文档导入、检索和知识管理能力。技能源码随产品维护，下载归档后即可从本地安装。

## 下载与安装

1. 在「设置 → 发布集成 → Gamelib Skill」下载 `gamelib-skill.zip`。也可访问当前实例的 `/api/v1/downloads/gamelib-skill.zip`。
2. 解压后得到 `gamelib/`，其中入口为 `SKILL.md`。将该目录放入 OpenClaw 工作区的 `skills/` 目录，或通过所用客户端的本地技能导入功能安装。
3. 在客户端环境设置当前实例的 API 根地址和 API Key：

   ```bash
   export GAMELIB_BASE_URL="https://your-server.example.com/api/v1"
   export GAMELIB_API_KEY="sk-your-api-key"
   ```

4. 使用技能列出知识库，确认凭证和网络可达。Python 脚本只依赖标准库，运行环境需要 `python3`。

技能 ZIP 不包含实例密钥。API Key 的能力及知识库范围由服务端授权配置决定。

## 能力

- 浏览知识库、分页列出文档、读取条目与解析状态。
- 上传文件、导入网页、创建和编辑 Markdown 条目、删除明确指定的条目。
- 单库混合检索与跨库检索。
- 有界轮询文档解析；失败、取消或超时会明确报告。

具体命令和参数见包内 `SKILL.md` 与 `references/api.md`。

## MCP 接入

支持 MCP 的客户端也可使用内置 MCP Server：在「设置 → 发布集成 → MCP Server」创建端点，然后连接 `/mcp/<endpoint_id>`。每个端点具有独立令牌和知识库范围。参见 [MCP 集成](../03-features/08-mcp.md)。
