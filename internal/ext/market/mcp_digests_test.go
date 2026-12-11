package market

import "testing"

func TestMCPDigestMatches(t *testing.T) {
	cases := map[string]string{
		// 全名、短名、以及官方常见前缀修饰都能归一到同一行。
		"com.modelcontextprotocol/memory":                  "基于知识图谱的长期记忆：记住实体与关系，跨会话延续上下文。",
		"io.github.modelcontextprotocol/server-filesystem": "在授权目录内读写文件：查看、搜索、移动、创建目录。受限于你允许的路径。",
		"io.github.example/mcp-server-sequential-thinking": "分步思考工具：把复杂问题拆成一串可修订的推理步骤，常用于规划与推理增强。",
		"io.github.upstash/context7":                       "编程文档即时查询：拉取各类库与框架的最新官方文档片段。",
		"IO.GITHUB.EXAMPLE/PLAYWRIGHT":                     "用 Playwright 驱动浏览器：打开网页、点击填表、截图、抓取页面快照。",
	}
	for name, want := range cases {
		if got := mcpDigest(name); got != want {
			t.Errorf("mcpDigest(%q) = %q, want %q", name, got, want)
		}
	}
}

// The long tail stays in the publisher's own words: a miss answers empty, and
// a generic short name must never be dressed up as a known server.
func TestMCPDigestMisses(t *testing.T) {
	for _, name := range []string{
		"ad.tide/mcp",
		"ae.brainy/grocery-prices",
		"ac.compare/air-conditioners",
		"",
	} {
		if got := mcpDigest(name); got != "" {
			t.Errorf("mcpDigest(%q) = %q, want empty", name, got)
		}
	}
}
