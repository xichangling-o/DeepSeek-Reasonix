package control

import (
	"strings"
	"sync"
	"time"

	"reasonix/internal/base/i18n"
	"reasonix/internal/base/textutil"
	"reasonix/internal/contract/config"
	"reasonix/internal/ext/command"
	"reasonix/internal/ext/plugin"
	"reasonix/internal/ext/pluginpkg"
	"reasonix/internal/ext/skill"
)

// SubmitSlashCommands is the built-in surface a frontend gets for free by
// routing raw input through Submit: the verbs submitCommandOrTurnReady and
// managementNotice dispatch, plus the two serve intercepts. The chat TUI's
// catalogue is larger because it implements commands of its own — listing
// those here would offer a window a command nothing answers.
func SubmitSlashCommands(m i18n.Messages) []SlashItem {
	return []SlashItem{
		{Label: "/agent", Insert: "/agent ", Hint: m.CmdAgent, Descend: true},
		{Label: "/compact", Insert: "/compact ", Hint: m.CmdCompact},
		{Label: "/context", Insert: "/context", Hint: m.CmdContext},
		{Label: "/new", Insert: "/new", Hint: m.CmdNew},
		{Label: "/clear", Insert: "/clear", Hint: m.CmdClear},
		{Label: "/rewind", Insert: "/rewind", Hint: m.CmdRewind},
		{Label: "/tree", Insert: "/tree", Hint: m.CmdTree},
		{Label: "/branch", Insert: "/branch ", Hint: m.CmdBranch},
		{Label: "/switch", Insert: "/switch ", Hint: m.CmdSwitchBranch},
		{Label: "/model", Insert: "/model ", Hint: m.CmdModel, Descend: true},
		{Label: "/provider", Insert: "/provider ", Hint: m.CmdProvider, Descend: true},
		{Label: "/effort", Insert: "/effort ", Hint: m.CmdEffort, Descend: true},
		{Label: "/goal", Insert: "/goal ", Hint: m.CmdGoal, Descend: true},
		{Label: "/memory", Insert: "/memory ", Hint: m.CmdMemory, Descend: true},
		{Label: "/remember", Insert: "/remember ", Hint: m.CmdRemember},
		{Label: "/skills", Insert: "/skills ", Hint: m.CmdSkill, Descend: true},
		{Label: "/plugins", Insert: "/plugins ", Hint: m.CmdPlugins, Descend: true},
		{Label: "/hooks", Insert: "/hooks ", Hint: m.CmdHooks, Descend: true},
		{Label: "/feedback", Insert: "/feedback ", Hint: m.CmdFeedback, Descend: true},
		{Label: "/mcp", Insert: "/mcp ", Hint: m.CmdMcp, Descend: true},
		{Label: "/docs", Insert: "/docs ", Hint: m.CmdDocs},
		{Label: "/migrate", Insert: "/migrate", Hint: m.CmdMigrate},
		{Label: "/reload-cmd", Insert: "/reload-cmd", Hint: m.CmdReloadCmd},
		{Label: "/reload", Insert: "/reload", Hint: m.CmdReload},
		{Label: "/rename", Insert: "/rename ", Hint: m.CmdRename},
		{Label: "/forget", Insert: "/forget ", Hint: m.CmdForget},
		{Label: "/remote", Insert: "/remote", Hint: m.CmdRemote},
		{Label: "/sandbox", Insert: "/sandbox", Hint: m.CmdSandbox},
		{Label: "/output-style", Insert: "/output-style", Hint: m.CmdOutputStyle},
		{Label: "/reasoning-language", Insert: "/reasoning-language ", Hint: m.CmdReasonLang, Descend: true},
		{Label: "/language", Insert: "/language ", Hint: m.CmdLanguage, Descend: true},
		{Label: "/currency", Insert: "/currency ", Hint: m.CmdCurrency, Descend: true},
		{Label: "/ask-timeout", Insert: "/ask-timeout ", Hint: m.CmdAskTimeout, Descend: true},
	}
}

// CompletionData assembles everything the composer's menu can need from the
// live session. Frontends read it from the controller rather than gathering it
// themselves, so the same session answers every one of them identically.
func (c *Controller) CompletionData(lang string) CompletionData {
	return c.completionData(lang, true)
}

// CompletionDataFor assembles only what completing this line reads: names read
// the catalogue, a reference reads workspace and MCP hosts, and a command's
// arguments read only the fields its menu renders.
func (c *Controller) CompletionDataFor(lang, line string, cursor int) CompletionData {
	need := completionNeedsFor(line, cursor)
	d := CompletionData{WorkspaceRoot: c.WorkspaceRoot()}
	if need.names {
		m := i18n.M
		if lang != "" {
			m = i18n.Catalog(lang)
		}
		d.Names = c.completionNames(c.Commands(), c.SlashSkills(), m)
	}
	if need.ref {
		if h := c.Host(); h != nil {
			d.ServerNames = h.ServerNames()
			d.Resources = h.Resources()
		}
	}
	if need.args {
		d.ArgData = c.completionArgDataFor(line)
	}
	if need.sessions {
		d.Sessions = c.sessionOptions()
	}
	return d
}

// completionArgDataFor builds only the ArgData the line's command menu reads.
func (c *Controller) completionArgDataFor(line string) ArgData {
	cmd := line
	if i := strings.IndexAny(line, " \t\n"); i >= 0 {
		cmd = line[:i]
	}
	prior := slashArgPrior(line)
	key := cmd
	if len(prior) > 1 {
		key = cmd + "\x00" + strings.Join(prior[1:], "\x00")
	}
	cacheable := len(prior) == 1 && (cmd == "/model" || cmd == "/provider")
	if !cacheable && cmd == "/mcp" && len(prior) == 2 && prior[1] == "connect" {
		cacheable = true
	}
	c.argFlights.mu.Lock()
	if cacheable {
		if e, ok := c.argFlights.recent[key]; ok && c.argFlights.clock().Sub(e.at) < argDataCacheTTL {
			data := e.data
			c.argFlights.mu.Unlock()
			return data
		}
	}
	if f := c.argFlights.inflight[key]; f != nil {
		c.argFlights.mu.Unlock()
		<-f.done
		return f.data
	}
	f := &argDataFlight{done: make(chan struct{})}
	if c.argFlights.inflight == nil {
		c.argFlights.inflight = map[string]*argDataFlight{}
	}
	c.argFlights.inflight[key] = f
	c.argFlights.mu.Unlock()

	data := c.buildArgDataFor(cmd, prior)

	c.argFlights.mu.Lock()
	delete(c.argFlights.inflight, key)
	if cacheable {
		if c.argFlights.recent == nil {
			c.argFlights.recent = map[string]argDataEntry{}
		}
		c.argFlights.recent[key] = argDataEntry{at: c.argFlights.clock(), data: data}
	}
	f.data = data
	close(f.done)
	c.argFlights.mu.Unlock()
	return data
}

func (c *Controller) buildArgDataFor(cmd string, prior []string) ArgData {
	var d ArgData
	switch cmd {
	case "/agent":
		d.Compositions = c.compositionArgItems()
	case "/mcp":
		if len(prior) == 2 && prior[1] == "connect" {
			rootCfg, err := config.LoadForRootReadOnly(c.workspaceRoot)
			if err != nil {
				rootCfg = nil
			}
			d.DisconnectedMCP = c.disconnectedMCPNamesOf(rootCfg)
		}
	case "/model":
		if len(prior) == 1 {
			d.ModelRefs = configuredModelRefs(loadUserConfig())
			d.CurrentModel = c.ModelRef()
		}
	case "/provider":
		if len(prior) == 1 {
			d.ProviderNames = configuredProviderNames(loadUserConfig())
			d.CurrentModel = c.ModelRef()
			d.CurrentProvider, _, _ = strings.Cut(d.CurrentModel, "/")
		}
	case "/skill", "/skills":
		if len(prior) == 2 {
			switch prior[1] {
			case "disable":
				d.Skills = c.SlashSkills()
			case "enable":
				d.DisabledSkills = c.DisabledSkills()
			}
		}
	case "/plugin", "/plugins":
		if len(prior) == 2 && (prior[1] == "show" || prior[1] == "cat") {
			d.PluginNames = installedPluginNames()
		}
	case "/effort":
		if len(prior) <= 1 {
			d.CurrentModel = c.ModelRef()
		}
	case "/memory":
		if len(prior) == 2 {
			switch prior[1] {
			case "revisions", "restore", "recover":
				d.MemoryRefs, d.MemoryArchives = MemoryCompletionData(c.Memory())
			}
		}
	}
	return d
}

const argDataCacheTTL = 2 * time.Second

type argDataFlights struct {
	mu       sync.Mutex
	now      func() time.Time
	inflight map[string]*argDataFlight
	recent   map[string]argDataEntry
}

type argDataFlight struct {
	done chan struct{}
	data ArgData
}

type argDataEntry struct {
	at   time.Time
	data ArgData
}

func (c *argDataFlights) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func loadUserConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	return cfg
}

func (c *Controller) completionData(lang string, withArgs bool) CompletionData {
	m := i18n.M
	if lang != "" {
		m = i18n.Catalog(lang)
	}
	commands := c.Commands()
	skills := c.SlashSkills()
	d := CompletionData{
		Names:         c.completionNames(commands, skills, m),
		WorkspaceRoot: c.WorkspaceRoot(),
	}
	if !withArgs {
		return d
	}
	// Each load parses every enabled plugin package, so the two the arguments
	// need (the user's and this workspace's) are read once and shared.
	userCfg, err := config.Load()
	if err != nil {
		userCfg = nil
	}
	rootCfg, err := config.LoadForRootReadOnly(c.workspaceRoot)
	if err != nil {
		rootCfg = nil
	}
	d.ArgData = ArgData{
		Compositions:    c.compositionArgItems(),
		Skills:          skills,
		DisabledSkills:  c.DisabledSkills(),
		ConfiguredMCP:   configuredMCPNamesOf(rootCfg),
		DisconnectedMCP: c.disconnectedMCPNamesOf(rootCfg),
		ModelRefs:       configuredModelRefs(userCfg),
		CurrentModel:    c.ModelRef(),
		ProviderNames:   configuredProviderNames(userCfg),
		PluginNames:     installedPluginNames(),
	}
	d.CurrentProvider, _, _ = strings.Cut(d.CurrentModel, "/")
	d.MemoryRefs, d.MemoryArchives = MemoryCompletionData(c.Memory())
	if h := c.Host(); h != nil {
		d.ServerNames = h.ServerNames()
		d.Resources = h.Resources()
	}
	return d
}

// completionNames orders the catalogue the way Submit resolves it: a custom
// command beats a skill of the same name, and both beat nothing — so the menu's
// answer and the kernel's are the same answer.
func (c *Controller) completionNames(commands []command.Command, skills []skill.Skill, m i18n.Messages) []SlashItem {
	docs := "/" + ResolvedBuiltinSlashName(DocsSlashName, commands, skills)
	builtin := SubmitSlashCommands(m)
	items := make([]SlashItem, 0, len(commands)+len(skills)+len(builtin))
	for _, b := range builtin {
		if b.Label == "/docs" {
			b.Insert = docs + strings.TrimPrefix(b.Insert, b.Label)
			b.Label = docs
		}
		b.Kind = "builtin"
		items = append(items, b)
	}
	seen := map[string]bool{}
	for _, cmd := range commands {
		if cmd.Hidden || seen[cmd.Name] {
			continue
		}
		seen[cmd.Name] = true
		items = append(items, SlashItem{
			Label: "/" + cmd.Name, Insert: "/" + cmd.Name + " ",
			Hint: sourcedHint(m, cmd.Plugin, cmd.Description), Kind: "command",
		})
	}
	docsOwner := ResolveSlashCommandOwner(DocsSlashName, commands, skills)
	for _, sk := range skills {
		name := sk.SlashName()
		if name == "" || seen[name] || (docsOwner == SlashOwnerCustom && name == DocsSlashName) {
			continue
		}
		seen[name] = true
		kind := "skill"
		if sk.RunAs == skill.RunSubagent {
			kind = "subagent"
		}
		items = append(items, SlashItem{
			Label: "/" + name, Insert: "/" + name + " ",
			Hint: sourcedHint(m, sk.Plugin, sk.Description), Kind: kind,
		})
	}
	if h := c.Host(); h != nil {
		for _, p := range h.Prompts() {
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			items = append(items, promptSlashItem(p))
		}
	}
	return items
}

// The declarations come from an MCP server, so they are data, not text the
// host wrote: controls and escape sequences are removed and each field is cut
// to what a menu row can carry, with the count of what was left out.
const (
	maxPromptArgs      = 6
	maxPromptArgName   = 48
	maxPromptArgDesc   = 120
	maxPromptItemHint  = 200
	promptTruncatedEnd = "…"
)

func clampDisplay(s string, limit int) string {
	s = textutil.SanitizeDisplay(s)
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + promptTruncatedEnd
	}
	return s
}

func promptSlashItem(p plugin.Prompt) SlashItem {
	item := SlashItem{
		Label: "/" + p.Name, Insert: "/" + p.Name + " ",
		Hint: clampDisplay(p.Description, maxPromptItemHint), Kind: "prompt",
	}
	for i, a := range p.Args {
		if i == maxPromptArgs {
			item.MoreArgs = len(p.Args) - maxPromptArgs
			break
		}
		item.Args = append(item.Args, SlashArg{
			Name: clampDisplay(a.Name, maxPromptArgName), Description: clampDisplay(a.Description, maxPromptArgDesc), Required: a.Required,
		})
	}
	return item
}

// Where a command came from matters as much as what it does once plugins can
// install them: two rows named the same differ only by their source.
func sourcedHint(m i18n.Messages, plugin, description string) string {
	if plugin == "" {
		return description
	}
	if description == "" {
		return m.PluginSourced + plugin
	}
	return m.PluginSourced + plugin + " · " + description
}

func configuredModelRefs(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	var out []string
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if !p.Configured() {
			continue
		}
		for _, model := range p.ChatModelList() {
			out = append(out, p.Name+"/"+model)
		}
	}
	return out
}

func configuredProviderNames(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	var out []string
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if p.Configured() {
			out = append(out, p.Name)
		}
	}
	return out
}

func installedPluginNames() []string {
	names, err := pluginpkg.InstalledNames(config.ReasonixHomeDir())
	if err != nil {
		return nil
	}
	return names
}
