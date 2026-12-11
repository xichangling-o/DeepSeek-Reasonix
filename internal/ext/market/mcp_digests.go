// mcp_digests.go — built-in Chinese digests for the MCP servers this market's
// readers actually meet first. The registry publishes every row in the
// publisher's own words, usually English and often one line for a long-tail
// entry, so a name that hits this table shows a Chinese summary instead; the
// publisher's text stays in the package description either way. A table, not
// a service: it is revised by hand, and an entry missing from it shows the
// registry's own words — never a guess.
package market

import "strings"

// mcpZhDigests keys on the server's short name, lowercased: the part after
// the registry name's slash, with the common "server-"/"mcp-server-"
// decorations stripped by the lookup.
var mcpZhDigests = map[string]string{
	// 官方参考实现（modelcontextprotocol）
	"everything":                      "官方演示服务器：枚举全部 MCP 能力（工具、资源、提示词、采样），用于验证客户端接入是否正常。",
	"filesystem":                      "在授权目录内读写文件：查看、搜索、移动、创建目录。受限于你允许的路径。",
	"fetch":                           "抓取网页并转为 Markdown 供模型阅读，可忽略 robots.txt 与缓存。",
	"com.modelcontextprotocol/memory": "基于知识图谱的长期记忆：记住实体与关系，跨会话延续上下文。",
	"sequential-thinking":             "分步思考工具：把复杂问题拆成一串可修订的推理步骤，常用于规划与推理增强。",
	"time":                            "获取时间与时区换算：查任意时区的当前时间、做时间运算。",
	"git":                             "对本地 Git 仓库做只读查询与常规操作：状态、日志、diff、提交、分支。",
	"github":                          "GitHub 全功能操作：仓库、Issue、Pull Request、文件、Actions。",
	"gitlab":                          "GitLab 项目操作：仓库、Issue、Merge Request、流水线。",
	"gitee":                           "Gitee（码云）仓库操作：仓库、Issue、Pull Request。",
	// 浏览器与自动化
	"playwright":  "用 Playwright 驱动浏览器：打开网页、点击填表、截图、抓取页面快照。",
	"puppeteer":   "用无头 Chrome 操作网页：导航、点击、执行脚本、截图。",
	"browserbase": "云端浏览器服务：在托管环境里运行网页自动化与抓取任务。",
	"browser":     "受控浏览器入口：打开网页、读页面内容、执行页面交互。",
	"crawl4ai":    "面向 AI 的网站爬取：整站抓取并整理为结构化文本。",
	"firecrawl":   "网页抓取与结构化提取：单页、整站爬取、站点地图、搜索。",
	"webflow":     "Webflow 站点管理：读写网站内容与样式发布。",
	// 搜索与信息
	"brave-search": "Brave 搜索：网页、图片、新闻、本地商户检索。",
	"exa":          "Exa AI 搜索引擎：语义搜索与内容抓取，面向研究与资料收集。",
	"tavily":       "Tavily 搜索：面向 AI 的联网检索与页面内容提取。",
	"perplexity":   "Perplexity 联网问答：把搜索与摘要合成为带引用的回答。",
	"arxiv":        "arXiv 论文检索：按关键词搜论文、读摘要。",
	"wikipedia":    "维基百科查询：搜索词条、读取摘要与正文。",
	"hn-algolia":   "Hacker News 检索：按热度或时间查新闻与讨论。",
	"context7":     "编程文档即时查询：拉取各类库与框架的最新官方文档片段。",
	"deepwiki":     "开源仓库百科：把 GitHub 仓库转成可问答的知识库。",
	"amap":         "高德地图：地理编码、路线规划、POI 检索。",
	"google-maps":  "Google 地图：地址解析、路线、地点检索。",
	"baidu-map":    "百度地图：地理编码、路线规划、地点检索。",
	// 数据库
	"postgres":   "PostgreSQL 数据库：只读 SQL 查询与表结构巡览（可配只读模式）。",
	"postgresql": "PostgreSQL 数据库：连接实例执行查询、查看表结构。",
	"sqlite":     "SQLite 本地数据库：执行 SQL、浏览表结构与数据。",
	"mysql":      "MySQL 数据库：连接实例执行查询与管理。",
	"mssql":      "SQL Server 数据库：执行 T-SQL 查询与元数据浏览。",
	"mongo":      "MongoDB：集合文档的查询与写入。",
	"mongodb":    "MongoDB：连接集群查询与操作集合文档。",
	"redis":      "Redis：键值读写与常见命令执行。",
	"duckdb":     "DuckDB 分析型数据库：对本地与远端文件做 SQL 分析。",
	"supabase":   "Supabase 后端平台：数据库表、认证、存储、边缘函数的管理。",
	"clickhouse": "ClickHouse 列式数据库：执行分析查询。",
	"neon":       "Neon 云原生 Postgres：管理项目、分支数据库与执行查询。",
	"turso":      "Turso 边缘 SQLite：管理数据库实例与执行查询。",
	"pinecone":   "Pinecone 向量数据库：向量入库与相似检索。",
	"qdrant":     "Qdrant 向量数据库：集合管理与语义检索。",
	// 开发与运维
	"docker":            "Docker 容器管理：列出、启动、停止容器，查看日志。",
	"kubernetes":        "Kubernetes 集群操作：查看资源、诊断 Pod、执行常见运维。",
	"k8s":               "Kubernetes 集群操作：kubectl 的结构化封装。",
	"desktop-commander": "本机控制台：执行命令、读写文件、管理进程的桌面全能入口。",
	"sentry":            "Sentry 错误监控：查询报错事件、堆栈与发布健康度。",
	"grafana":           "Grafana 可观测平台：查面板、日志与告警。",
	"prometheus":        "Prometheus 监控：查询指标与告警规则。",
	"cloudflare":        "Cloudflare：管理 DNS、Workers、KV、R2 等资产。",
	"vercel":            "Vercel 部署平台：查项目、部署日志与域名。",
	"netlify":           "Netlify 部署平台：站点部署与日志查看。",
	"aws":               "AWS 云资源操作：常用服务的查询与管理。",
	"aliyun":            "阿里云资源操作：ECS、OSS 等常用服务查询与管理。",
	"terraform":         "Terraform 基础设施即代码：读取配置、plan 预览。",
	"serena":            "语义代码工具：基于语言服务器的符号级检索与编辑。",
	"claude-code":       "Claude Code 会话桥接：读写 Claude Code 的项目上下文。",
	"codex":             "Codex 会话桥接：读写 OpenAI Codex CLI 的会话与配置。",
	// 协作与效率
	"notion":           "Notion 工作区：搜索、读写页面与数据库。",
	"linear":           "Linear 项目管理：Issue、项目、周期的查询与流转。",
	"jira":             "Jira 项目管理：Issue 检索、流转与评论。",
	"confluence":       "Confluence 知识库：空间页面的检索与读写。",
	"asana":            "Asana 任务管理：任务与项目的查询与更新。",
	"trello":           "Trello 看板：卡片与列表的读写。",
	"airtable":         "Airtable 多维表格：表结构与记录的读写。",
	"feishu":           "飞书开放平台：消息、文档、表格、日历等读写。",
	"lark":             "飞书/Lark 开放平台：消息、文档、审批等能力。",
	"dingtalk":         "钉钉开放平台：消息、日程、待办等能力。",
	"wecom":            "企业微信：应用消息、通讯录与文档能力。",
	"slack":            "Slack 工作区：频道消息读写、成员与反应管理。",
	"microsoft-teams":  "Microsoft Teams：团队频道消息与会议操作。",
	"google-drive":     "Google 云端硬盘：文件搜索、读取与创建。",
	"google-calendar":  "Google 日历：日程查询与安排。",
	"gmail":            "Gmail 邮箱：搜索、读取与起草邮件。",
	"outlook":          "Outlook 邮箱：邮件读取与发送。",
	"microsoft-office": "Microsoft 365：Word/Excel/PPT 等文档操作。",
	"obsidian":         "Obsidian 笔记库：读写 Markdown 笔记与检索。",
	"todoist":          "Todoist 待办：任务与项目的管理。",
	"ticktick":         "滴答清单：任务与清单管理。",
	"yuque":            "语雀知识库：文档检索与读写。",
	// 支付与业务
	"stripe":     "Stripe 支付：客户、账单、订阅与支付链接管理。",
	"paypal":     "PayPal 支付：交易查询与发票管理。",
	"shopify":    "Shopify 店铺：商品、订单与客户管理。",
	"plaid":      "Plaid 金融数据：银行账户连接与交易查询。",
	"square":     "Square 收银：支付、目录与订单管理。",
	"brex":       "Brex 企业支出：卡片、交易与报销管理。",
	"quickbooks": "QuickBooks 财务：账目、发票与报表查询。",
	"xero":       "Xero 财务：账目与发票管理。",
	"hubspot":    "HubSpot CRM：联系人、公司与商机的读写。",
	"salesforce": "Salesforce CRM：对象记录的查询与更新。",
	"pipedrive":  "Pipedrive 销售管道：交易与联系人管理。",
	"intercom":   "Intercom 客服：会话与用户管理。",
	"zendesk":    "Zendesk 客服工单：工单检索与回复。",
	"mailchimp":  "Mailchimp 邮件营销：受众与活动管理。",
	"twilio":     "Twilio 通信：短信、电话与 WhatsApp 消息发送。",
	"resend":     "Resend 邮件服务：程序化发送事务邮件。",
	"youtube":    "YouTube：视频搜索、字幕与频道信息获取。",
}

// mcpDigest answers the built-in Chinese summary for one registry server
// name, or "" when this table has no entry for it.
func mcpDigest(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if s, ok := mcpZhDigests[n]; ok {
		return s
	}
	// The registry spells names reverse-domain/slug; the slug is what this
	// table keys on.
	if _, last, found := strings.Cut(n, "/"); found {
		if s, ok := mcpZhDigests[last]; ok {
			return s
		}
		last, _ = strings.CutPrefix(last, "mcp-server-")
		last, _ = strings.CutPrefix(last, "server-")
		last, _ = strings.CutPrefix(last, "mcp-")
		if s, ok := mcpZhDigests[last]; ok {
			return s
		}
	}
	return ""
}
