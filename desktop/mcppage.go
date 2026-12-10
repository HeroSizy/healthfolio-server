package desktop

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/herosizy/healthsync-server/model"
)

// The AI assistants page asks which assistant first, then shows that one's steps only:
// the way that needs neither a token nor anything else installed first, marked as the
// simplest, then the way over the network. Under it, the assistants that have connected
// and when each last asked for something, so it is plain whether a connection works.

func (a *App) mcpPage(c *ui.Context, pal *palette) {
	b, _ := a.host.Backend()
	a.header(c, pal, a.t("AI 助手", "AI Assistants"), a.t("让 Claude 等 AI 助手只读查询你的健康数据（通过 MCP）", "Let Claude and other assistants read your health data, read-only (over MCP)"), nil)
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(4, a.gutter(), 22, a.gutter()).Gap(16).Children(func() {
			on := a.ov.MCPEnabled
			a.group(c, pal, a.t("访问权限", "Access"), "", func() {
				sub := a.t("关掉后，所有 AI 助手都连不上，令牌保留，重新打开就能用", "When off, no assistant can connect. Tokens are kept and work again when you turn it back on")
				a.settingRow(c, pal, a.t("允许 AI 助手读取健康数据", "Let AI assistants read health data"), sub, func() {
					if toggle(c, &on, pal).Changed() && b != nil {
						if err := b.SetMCPEnabled(on); err != nil {
							a.toast = a.explain(err)
						}
						a.ov.MCPEnabled = on
						a.mcpTokens = nil
						a.Refresh()
					}
				})
			})
			if !on {
				return
			}
			a.mcpPicker(c, pal)
			cl := mcpClients[max(0, min(a.mcpClient, len(mcpClients)-1))]
			if !a.web {
				a.mcpLocalOption(c, pal, cl)
			}
			a.mcpNetworkOption(c, pal, b, cl)
			a.mcpConnections(c, pal)
			a.mcpAdvancedSection(c, pal, b)
		})
	})
}

// mcpPicker asks which assistant, and says where the data goes.
func (a *App) mcpPicker(c *ui.Context, pal *palette) {
	ui.Column(c).Gap(10).Padding(16, 18).Radius(14).Background(pal.inset).Children(func() {
		ui.Text(c, a.t("要连接哪个 AI 助手？", "Which assistant do you want to connect?")).FontSize(15).FontWeight(650)
		ui.Text(c, a.t("助手只能读，改不了你的数据。它读到的内容会发给它的模型服务商（比如 Claude 发给 Anthropic）。",
			"An assistant can only read, never change your data. What it reads is sent to its model provider (for Claude, Anthropic).")).
			FontSize(12).TextColor(pal.textMuted)
		labels := make([]string, len(mcpClients))
		for i, cl := range mcpClients {
			labels[i] = a.t(cl.zh, cl.en)
		}
		pick := func() {
			if ui.Segmented(c, &a.mcpClient, labels...).Changed() {
				a.mcpReplace, a.mcpManual = "", false
			}
		}
		if a.narrow {
			ui.ScrollHorizontal(c).Scrollbars(false).Children(pick)
		} else {
			ui.Row(c).Children(pick)
		}
	})
}

// option is one way to connect: a title with an optional badge, a line of explanation,
// and the steps.
func (a *App) option(c *ui.Context, pal *palette, key, badge, title, sub string, body func()) {
	ui.Column(c.Key(key)).Gap(10).Padding(16, 18).Radius(14).Background(pal.inset).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(650).TextColor(pal.text)
			if badge != "" {
				ui.Text(c, badge).FontSize(11).FontWeight(650).TextColor(pal.ok).Padding(2, 8).Radius(9).Background(pal.okSoft).SingleLine()
			}
		})
		if sub != "" {
			ui.Text(c, sub).FontSize(12).TextColor(pal.textMuted)
		}
		body()
	})
}

// note is a line of help inside an option.
func (a *App) note(c *ui.Context, pal *palette, zh, en string) {
	ui.Text(c, a.t(zh, en)).FontSize(12).TextColor(pal.textMuted)
}

// mcpLocalOption is the assistant on the computer that runs the server: it starts this
// app's own program and reads the database directly. No token, nothing else to install.
func (a *App) mcpLocalOption(c *ui.Context, pal *palette, cl mcpClient) {
	exe := a.host.StdioCommand()
	simplest := a.t("最简单 · 不用令牌", "Simplest · no token")
	noNeed := a.t("不需要令牌，也不需要另外安装任何东西：助手直接启动 Healthfolio 自带的程序读取数据。", "No token and nothing else to install: the assistant starts Healthfolio's own program and reads the data.")
	switch cl.id {
	case "claude_desktop":
		a.option(c, pal, "local-"+cl.id, simplest, a.t("这台电脑上的 Claude 桌面版", "Claude Desktop on this computer"),
			a.t("点一下就加好。不需要令牌，也不需要安装 Node.js。", "One click. No token, and no Node.js to install."), func() {
				l := a.local()
				ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
					if l != nil && ui.PrimaryButton(c, a.t("添加到 Claude 桌面版", "Add to Claude Desktop")).Disabled(a.mcpBusy).Clicked() {
						a.addToClaudeDesktop(l)
					}
					if ui.Button(c, a.t("手动添加…", "Add by hand…")).Clicked() {
						a.mcpManual = !a.mcpManual
					}
				})
				a.claudeResult(c, pal)
				a.note(c, pal, "加好后：完全退出 Claude（菜单里选「退出」，不只是关窗口）再打开。在输入框的「搜索与工具」里能看到 healthsync，就可以直接问它，比如「我上周睡得怎么样？」",
					"Afterwards: quit Claude completely (Quit in its menu, not just closing the window) and open it again. healthsync then shows under “Search and tools” in the message box, and you can ask, say, “How did I sleep last week?”")
				if a.mcpManual {
					a.note(c, pal, "在 Claude 桌面版里打开 设置 › 开发者 › 编辑配置，会打开 claude_desktop_config.json。把下面这段放进去；文件里已经有 mcpServers 时，只把 healthsync 这一项加进去。",
						"In Claude Desktop open Settings › Developer › Edit Config, which opens claude_desktop_config.json. Put this in; if the file already has mcpServers, add only the healthsync entry to it.")
					a.copyBlock(c, pal, 20, "claude_desktop_config.json", stdioJSON("mcpServers", exe))
				}
			})
	case "claude_code":
		a.option(c, pal, "local-"+cl.id, simplest, a.t("这台电脑上的 Claude Code", "Claude Code on this computer"), noNeed, func() {
			a.copyBlock(c, pal, 21, a.t("在终端里运行这一行", "Run this line in a terminal"), claudeCodeStdio(exe))
			a.note(c, pal, "然后运行 claude mcp list，看到 healthsync 就加好了。", "Then run claude mcp list: healthsync in the list means it is added.")
		})
	case "cursor":
		a.option(c, pal, "local-"+cl.id, simplest, a.t("这台电脑上的 Cursor", "Cursor on this computer"), noNeed, func() {
			a.note(c, pal, "粘贴到 ~/.cursor/mcp.json（没有就新建）。文件里已经有 mcpServers 时，只把 healthsync 这一项加进去。",
				"Paste into ~/.cursor/mcp.json (create it if it isn't there). If the file already has mcpServers, add only the healthsync entry to it.")
			a.copyBlock(c, pal, 22, "~/.cursor/mcp.json", stdioJSON("mcpServers", exe))
		})
	case "vscode":
		a.option(c, pal, "local-"+cl.id, simplest, a.t("这台电脑上的 VS Code", "VS Code on this computer"), noNeed, func() {
			a.note(c, pal, "在 VS Code 的命令面板里运行「MCP: Open User Configuration」，或在项目里新建 .vscode/mcp.json，粘贴进去。",
				"Run “MCP: Open User Configuration” from VS Code's command palette, or create .vscode/mcp.json in a project, and paste this in.")
			a.copyBlock(c, pal, 23, "mcp.json", stdioJSON("servers", exe))
		})
	default:
		a.option(c, pal, "local-"+cl.id, simplest, a.t("这台电脑上的其它助手", "Another assistant on this computer"), noNeed, func() {
			a.note(c, pal, "支持本机 MCP 服务器（stdio）的客户端都用这一段，放进它的 MCP 配置里。", "Any client that runs local MCP servers (stdio) takes this, in its MCP configuration.")
			a.copyBlock(c, pal, 24, "mcpServers", stdioJSON("mcpServers", exe))
		})
	}
}

// addToClaudeDesktop writes the entry into Claude Desktop's configuration.
func (a *App) addToClaudeDesktop(l Local) {
	a.mcpBusy = true
	go func() {
		res := l.AddToClaudeDesktop()
		a.host.Update(func() { a.mcpBusy, a.claudeAdd = false, &res })
	}()
}

// claudeResult says how adding to Claude Desktop went.
func (a *App) claudeResult(c *ui.Context, pal *palette) {
	r := a.claudeAdd
	if r == nil {
		return
	}
	fg, bg := pal.ok, pal.okSoft
	var lines []string
	switch {
	case r.Problem == "not_installed":
		fg, bg = pal.warn, pal.warnSoft
		lines = []string{
			a.t("没找到 Claude 桌面版", "Claude Desktop was not found"),
			a.t("先安装 Claude 桌面版（claude.ai/download）并打开一次，再点上面的按钮。找的位置："+r.Path,
				"Install Claude Desktop (claude.ai/download), open it once, then click the button again. Looked for: "+r.Path),
		}
	case r.Problem == "unreadable":
		fg, bg = pal.danger, pal.dangerSoft
		lines = []string{
			a.t("没有写入：Claude 的配置文件读不懂", "Nothing was written: Claude's configuration could not be read"),
			a.t(r.Path+" 不是合法的 JSON（多半是手动改过，多了逗号或注释）。为了不弄坏它，什么都没有改。修好这个文件，或者用「手动添加」。",
				r.Path+" is not valid JSON (most likely a hand edit left a comma or a comment). To avoid breaking it, nothing was changed. Fix the file, or use “Add by hand”."),
			r.Detail,
		}
	case r.Problem != "":
		fg, bg = pal.danger, pal.dangerSoft
		lines = []string{a.t("没能添加到 Claude 桌面版", "Couldn't add to Claude Desktop"), a.explainText(r.Detail)}
	case !r.Changed:
		lines = []string{
			a.t("Claude 桌面版里已经有了", "Claude Desktop already has it"),
			a.t("不用再加。没看到的话，完全退出 Claude 再打开。", "Nothing to add. If you don't see it, quit Claude completely and open it again."),
		}
	default:
		lines = []string{
			a.t("已添加。现在完全退出 Claude 再打开", "Added. Now quit Claude completely and open it again"),
			a.t("写入了 "+r.Path, "Written to "+r.Path),
		}
		if r.Backup != "" {
			lines = append(lines, a.t("原来的文件备份在 "+r.Backup, "The file as it was is kept at "+r.Backup))
		}
	}
	ui.Column(c.Key("claude-result")).Gap(4).Padding(10, 12).Radius(10).Background(bg).Border(1, fg.Alpha(0.3)).Children(func() {
		for i, s := range lines {
			if s == "" {
				continue
			}
			t := ui.Text(c, s).FontSize(12).TextColor(pal.text).Selectable()
			if i == 0 {
				t.FontSize(13).FontWeight(650)
			}
		}
	})
}

// mcpNetworkOption is the assistant on another computer: over the network, with a token.
func (a *App) mcpNetworkOption(c *ui.Context, pal *palette, b Backend, cl mcpClient) {
	name := a.t(cl.zh, cl.en)
	title := a.t("另一台电脑上的 "+name, name+" on another computer")
	if cl.id == "other" {
		title = a.t("另一台电脑上的助手", "An assistant on another computer")
	}
	badge := ""
	if a.web {
		title = a.t("连接 "+name, "Connect "+name)
		if cl.id == "other" {
			title = a.t("连接其它助手", "Connect another assistant")
		}
	}
	sub := a.t("走网络连到这台服务器，需要一个只读令牌。那台电脑要和服务器在同一个网络里，或者两边都连着 Tailscale。",
		"Over the network to this server, with a read-only token. That computer must be on the same network as the server, or both on Tailscale.")
	a.option(c, pal, "net-"+cl.id, badge, title, sub, func() {
		if cl.id == "claude_desktop" {
			ui.Column(c).Gap(3).Padding(10, 12).Radius(10).Background(pal.warnSoft).Border(1, pal.warn.Alpha(0.3)).Children(func() {
				ui.Text(c, a.t("需要先安装 Node.js", "Node.js must be installed first")).FontSize(13).FontWeight(650).TextColor(pal.text)
				ui.Text(c, a.t("Claude 桌面版只能启动本机程序，所以要用 Node.js 的 npx 命令转接到网络。那台电脑上没装 Node.js（nodejs.org）时，Claude 会报 “spawn npx ENOENT”。",
					"Claude Desktop only starts local programs, so Node.js's npx command bridges to the network. Without Node.js (nodejs.org) on that computer, Claude reports “spawn npx ENOENT”.")).
					FontSize(12).TextColor(pal.textMuted)
				if a.web {
					ui.Text(c, a.t("在运行 Healthfolio 桌面版的那台电脑上不用这么麻烦：打开它的「AI 助手」页，点「添加到 Claude 桌面版」。",
						"On the computer that runs the Healthfolio desktop app there is an easier way: open its AI Assistants page and click “Add to Claude Desktop”.")).
						FontSize(12).TextColor(pal.textMuted)
				}
			})
		}
		ui.Text(c, a.ov.MCPURL).FontSize(12).Font("monospace").TextColor(pal.textMuted).Selectable()
		a.mcpToken(c, pal, b, cl)
	})
}

// mcpToken shows the client's token, made once and found again: the one made in this
// session with its configurations, or that one exists and when it was last used, or the
// button that makes it.
func (a *App) mcpToken(c *ui.Context, pal *palette, b Backend, cl mcpClient) {
	name := a.t(cl.zh, cl.en)
	if cl.id == "other" {
		name = a.t("其它助手", "other assistants")
	}
	if m := a.mcpTokens[cl.id]; m != nil {
		ui.Text(c, a.t("令牌已生成。现在就复制：服务器不保存它的原文，之后不会再显示。", "The token is made. Copy it now: the server does not keep it in readable form, and it will not be shown again later.")).FontSize(12).FontWeight(600).TextColor(pal.accent)
		a.mcpConfigs(c, pal, cl, m)
		return
	}
	if have := clientToken(a.devices, cl.token); have != nil {
		used := a.t("上次使用 ", "last used ") + ago(a.zh, have.LastSeen)
		if neverUsed(*have) {
			used = a.t("还没用过", "not used yet")
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(pal.ok).Shrink(0)
			ui.Text(c, a.t("已经有 "+name+" 的令牌 · "+used, "There is a token for "+name+" already · "+used)).FontSize(13).FontWeight(600).TextColor(pal.text)
		})
		a.note(c, pal, "令牌只在生成的时候显示一次。连接还在用就不用动；配置弄丢了可以换一个新的，旧的会立刻失效。",
			"A token is shown only when it is made. Leave a working connection alone; if you lost the configuration, make a new token, and the old one stops working at once.")
		ui.Row(c).Gap(8).Children(func() {
			if a.mcpReplace != cl.id {
				if ui.Button(c, a.t("换一个新令牌…", "Make a new token…")).Disabled(b == nil).Clicked() {
					a.mcpReplace = cl.id
				}
				return
			}
			if ui.Button(c, a.t("取消", "Cancel")).Clicked() {
				a.mcpReplace = ""
			}
			if ui.Button(c, a.t("换新令牌，旧的失效", "Replace: the old token stops working")).TextColor(pal.danger).Disabled(a.mcpBusy).Clicked() && b != nil {
				a.newClientToken(b, cl, have)
			}
		})
		return
	}
	if ui.PrimaryButton(c, a.t("生成令牌", "Create token")).AlignSelf(ui.Start).Disabled(a.mcpBusy || b == nil).Clicked() && b != nil {
		a.newClientToken(b, cl, nil)
	}
}

// newClientToken makes the client's token, in place of old when there was one.
func (a *App) newClientToken(b Backend, cl mcpClient, old *model.Device) {
	a.mcpBusy = true
	var oldID int64
	if old != nil {
		oldID = old.ID
	}
	go func() {
		if oldID != 0 {
			_ = b.RevokeDevice(oldID)
			_ = b.DeleteDevice(oldID)
		}
		m, err := b.NewMCPToken(cl.token)
		a.host.Update(func() {
			a.mcpBusy, a.mcpReplace = false, ""
			if err != nil {
				a.toast = a.explain(err)
				return
			}
			if a.mcpTokens == nil {
				a.mcpTokens = map[string]*model.MCPConnect{}
			}
			a.mcpTokens[cl.id] = &m
		})
		a.Refresh()
	}()
}

// mcpConfigs is the client's configurations with the token in them.
func (a *App) mcpConfigs(c *ui.Context, pal *palette, cl mcpClient, m *model.MCPConnect) {
	titles := map[string][2]string{
		"claude_code":  {"在那台电脑的终端里运行这一行", "Run this line in a terminal on that computer"},
		"json":         {"粘贴到 ~/.cursor/mcp.json（已有 mcpServers 时只加 healthsync 这一项）", "Paste into ~/.cursor/mcp.json (with mcpServers there already, add only the healthsync entry)"},
		"vscode":       {"粘贴到 .vscode/mcp.json，或命令「MCP: Open User Configuration」打开的文件", "Paste into .vscode/mcp.json, or the file “MCP: Open User Configuration” opens"},
		"stdio_bridge": {"粘贴到 claude_desktop_config.json（Claude 桌面版：设置 › 开发者 › 编辑配置）。需要 Node.js", "Paste into claude_desktop_config.json (Claude Desktop: Settings › Developer › Edit Config). Needs Node.js"},
		"agent_prompt": {"给任何 AI agent 的说明", "Instructions for any agent"},
	}
	if cl.id == "other" {
		titles["json"] = [2]string{"JSON 配置（用 mcpServers 的客户端）", "JSON (clients that use mcpServers)"}
		titles["stdio_bridge"] = [2]string{"只能启动本机程序的客户端（用 Node.js 的 npx 转接，需要先装 Node.js）", "Clients that only start local programs (bridged with Node.js's npx: Node.js must be installed)"}
	}
	n := 0
	for _, id := range cl.configs {
		for _, cfg := range m.ConfigList {
			if cfg.ID == id {
				t := titles[id]
				a.copyBlock(c, pal, 40+n, firstNonEmpty(a.t(t[0], t[1]), cfg.Title), cfg.Text)
				n++
			}
		}
	}
	if n == 0 { // a server that names its configurations otherwise: show what it sent
		for i, cfg := range m.ConfigList {
			a.copyBlock(c, pal, 40+i, cfg.Title, cfg.Text)
		}
	}
}

// mcpConnections lists the assistants that have a way in, and when each last used it.
func (a *App) mcpConnections(c *ui.Context, pal *palette) {
	type row struct {
		key, name, kind, used string
		fresh                 bool
	}
	var rows []row
	fresh := func(iso string) bool {
		t, err := time.Parse(time.RFC3339, iso)
		return err == nil && time.Since(t) < 10*time.Minute
	}
	for _, u := range a.ov.MCPLocal {
		name := firstNonEmpty(stdioClientName(u.Client), a.t("本机的助手", "An assistant on this computer"))
		rows = append(rows, row{"l-" + u.Client, name, a.t("这台电脑 · 不用令牌", "this computer · no token"), a.t("上次使用 ", "last used ") + ago(a.zh, u.LastUsed), fresh(u.LastUsed)})
	}
	for _, d := range a.devices {
		if d.Scope != "mcp" || d.Revoked {
			continue
		}
		used, isFresh := a.t("还没用过", "not used yet"), false
		if !neverUsed(d) {
			used, isFresh = a.t("上次使用 ", "last used ")+ago(a.zh, d.LastSeen), fresh(d.LastSeen)
		}
		kind := a.t("网络 · 令牌", "network · token")
		if d.LastIP != "" && !neverUsed(d) {
			kind += " · " + d.LastIP
		}
		rows = append(rows, row{"t-" + itoa(int(d.ID)), d.Name, kind, used, isFresh})
	}
	a.section(c, pal, a.t("已连接的助手", "Connected assistants"), a.t("能看到「上次使用」就说明连接是通的", "A “last used” time means the connection works"), nil, func() {
		if len(rows) == 0 {
			a.empty(c, pal, a.t("还没有助手连接过。连上并问它一个问题后，这里会显示。", "No assistant has connected yet. Connect one and ask it something: it shows here."), 70)
			return
		}
		ui.Column(c).Radius(10).Background(pal.inset).Padding(4).Children(func() {
			for i, r := range rows {
				if i > 0 {
					ui.Box(c).Height(1).Background(pal.divider).Margin(0, 10)
				}
				ui.Row(c.Key(r.key)).AlignItems(ui.Center).Gap(10).Padding(9, 12).Children(func() {
					dot := pal.textFaint
					if r.fresh {
						dot = pal.ok
					}
					ui.Box(c).Size(8, 8).Radius(4).Background(dot).Shrink(0)
					ui.Text(c, r.name).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
					ui.Text(c, r.kind).FontSize(12).TextColor(pal.textFaint).SingleLine().Grow(1).MinWidth(0)
					ui.Text(c, r.used).FontSize(12).TextColor(pal.textMuted).SingleLine()
				})
			}
		})
		a.note(c, pal, "令牌可以在「配对和设备」里单独撤销。", "A token can be revoked on its own under Pair & Devices.")
	})
}

// mcpAdvancedSection is the prompts, the resources and the skill, for those who want them.
func (a *App) mcpAdvancedSection(c *ui.Context, pal *palette, b Backend) {
	if ui.Button(c.Key("mcp-adv"), a.t("提示词、资源和 Skill（进阶）", "Prompts, resources and skill (advanced)")).AlignSelf(ui.Start).Clicked() {
		a.mcpAdvanced = !a.mcpAdvanced
	}
	if !a.mcpAdvanced {
		return
	}
	a.group(c, pal, a.t("提示词、资源和 Skill", "Prompts, resources and skill"), "", func() {
		ui.Text(c, a.t("连上后，AI 助手里可以直接选这些提示词：每周健康回顾、体检报告解读、睡眠分析、两个时间段对比。也能读取数据库结构、最新体检、近 7 天概况等资源。",
			"Once connected, the assistant offers these prompts: weekly review, checkup review, sleep analysis, compare two periods. It can also read resources such as the database schema, the latest checkup and the last 7 days.")).
			FontSize(12).TextColor(pal.textMuted)
		ui.Text(c, a.t("Skill 告诉 AI 助手怎么查你的数据。用下面的命令装到 Claude Code：", "The skill tells the assistant how to query your data. Install it in Claude Code with this command:")).
			FontSize(12).TextColor(pal.textMuted)
	})
	a.copyBlock(c, pal, 100, "Claude Code skill",
		"mkdir -p ~/.claude/skills/healthsync && curl -fsSL "+strings.TrimSuffix(a.ov.MCPURL, "/mcp")+"/skill.md -o ~/.claude/skills/healthsync/SKILL.md")
	if b != nil {
		a.settingRow(c, pal, "SKILL.md", a.t("用于 Claude.ai、Claude Desktop 等其它客户端：复制后新建一个 skill", "For Claude.ai, Claude Desktop and other clients: copy it into a new skill"), func() {
			if ui.Button(c, a.t("复制 SKILL.md", "Copy SKILL.md")).Clicked() {
				a.host.Copy(b.SkillMD())
				a.toast = a.t("已复制", "Copied")
			}
		})
	}
}
