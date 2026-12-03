//go:build windows

package main

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/lxn/walk"
)

// Exit management modules on the Mode page. Architecture A: these pages only
// manage the two stacked exits (their fetch sources, fetch strategy and
// latency tests); the connection pipeline is unchanged, still WARP underlay
// plus exit replacement, still fail-closed, and Psiphon/OpenVPN stay
// mutually exclusive. VPNGate manages a real per-node list; Psiphon has no
// node list, so it manages the client.config source and per-region results.

const exitHeadH = 118.0

// paintExitTabs is the module switch row: one chip per view. The first is
// the original WARP / subscription view; the rest are management modules.
// Psiphon / VPNGate manage the stacked exits over a WARP base; 简单代理 /
// 机场 manage nodes of the subscription pipeline itself.
func (u *natUI) paintExitTabs(c *walk.Canvas, x, y, w float64) {
	tabs := []struct{ view, label string }{
		{"", "WARP / 订阅"},
		{"simple", "简单代理出口"},
		{"airport", "机场出口"},
		{"psiphon", "Psiphon 出口"},
		{"vpngate", "VPNGate 出口"},
	}
	cx := x
	for _, t := range tabs {
		cw := u.chipAt(c, "exitview:"+t.view, tr(t.label), cx, y, u.m.exitView == t.view, true)
		cx += cw + 6
	}
	switch u.m.exitView {
	case "psiphon", "vpngate":
		u.textR(c, tr("管理面独立 · 连接仍为 WARP 打底 + 出口替换"), u.f.f8, th.faint,
			u.r(x+w-360, y+4, 360, 20))
	case "simple", "airport":
		u.textR(c, tr("管理面独立 · 选中节点即为出口（订阅管线）"), u.f.f8, th.faint,
			u.r(x+w-360, y+4, 360, 20))
	}
}

func (u *natUI) paintExitModule(c *walk.Canvas, x, y, w float64) {
	switch u.m.exitView {
	case "psiphon":
		u.paintPsiphonModule(c, x, y, w)
	case "simple":
		u.paintSimpleModule(c, x, y, w)
	case "airport":
		u.paintAirportModule(c, x, y, w)
	default:
		u.paintVPNGateModule(c, x, y, w)
	}
}

// exitButtons draws one row of action buttons and returns the next free x.
func (u *natUI) exitButtons(c *walk.Canvas, x, y float64, defs []struct {
	id, label string
	primary   bool
	enabled   bool
}) {
	cx := x
	for _, d := range defs {
		bw := float64(u.measure(c, tr(d.label), u.f.f10b))/u.k + 28
		u.button(c, cx, y, bw, 32, d.id, tr(d.label), d.primary, d.enabled)
		cx += bw + 8
	}
}

// exitTableFrame draws the shared table card with a header row and footer,
// and returns the geometry the row painter needs.
func (u *natUI) exitTableFrame(c *walk.Canvas, x, y, w float64, cols []struct {
	at    float64
	label string
}, foot string) (gridY, tableH float64) {
	const headH, footH = 36.0, 30.0
	tableH = u.dh - 14 - y
	if tableH < 160 {
		tableH = 160
	}
	u.cardPlain(c, x, y, w, tableH)
	for _, col := range cols {
		u.txt(c, x+w*col.at, y+10, 160, 18, tr(col.label), u.f.f8, th.faint)
	}
	u.hline(c, x+16, y+headH, w-32, th.line)
	u.hline(c, x+16, y+tableH-footH, w-32, th.line)
	u.txt(c, x+16, y+tableH-footH+7, w-32, 18, foot, u.f.f8, th.dim)
	return y + headH + 4, tableH
}

// scrollWindow clamps u.m.scroll to a list of n rows with maxRows visible
// and returns the visible slice bounds.
func (u *natUI) scrollWindow(n, maxRows int) (start, end int) {
	if maxRows < 1 {
		maxRows = 1
	}
	maxScroll := n - maxRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if u.m.scroll > maxScroll {
		u.m.scroll = maxScroll
	}
	if u.m.scroll < 0 {
		u.m.scroll = 0
	}
	end = u.m.scroll + maxRows
	if end > n {
		end = n
	}
	return u.m.scroll, end
}

// ---------------------------------------------------------------------------
// VPNGate module
// ---------------------------------------------------------------------------

func (u *natUI) paintVPNGateModule(c *walk.Canvas, x, y, w float64) {
	cfg := u.m.set.ExitModules.VPNGate
	srcs := u.m.set.enabledExitSources()
	names := make([]string, 0, len(srcs))
	for _, s := range srcs {
		names = append(names, s.Name)
	}
	u.cardPlain(c, x, y, w, exitHeadH)
	u.txt(c, x+16, y+12, w-32, 20, tr("VPNGate 出口节点"), u.f.f13b, th.text)
	ttl := tr("3 小时（默认）")
	if cfg.CacheTTLMinutes > 0 {
		ttl = trf("%d 分钟", cfg.CacheTTLMinutes)
	}
	u.txt(c, x+16, y+40, w-32, 16,
		trf("拉取源: %s · 缓存 %s · 顺序 %s", strings.Join(names, ", "), ttl,
			strings.Join(u.m.set.exitFetchOrder(), " → ")), u.f.f8, th.dim)
	region := tr("全部地区")
	if cfg.RegionFilter != "" {
		region = regionName(cfg.RegionFilter)
	}
	u.txt(c, x+16, y+58, w-32, 16,
		trf("列表地区: %s · 节点 %d 个 · 实测延迟与 API Ping 分开显示，连接前仍走 OpenVPN 握手实测",
			region, len(u.m.vpnNodes)), u.f.f8, th.faint)
	u.exitButtons(c, x+16, y+80, []struct {
		id, label string
		primary   bool
		enabled   bool
	}{
		{"exit:vpnsrc", "拉取源管理", false, true},
		{"exit:vpnpolicy", "拉取策略", false, true},
		{"vpnrefresh", "刷新节点", false, !u.m.vpnPoolBusy},
		{"exit:vpnlat", "延迟测试", true, !u.m.exitBusy && !u.m.vpnPoolBusy},
	})

	rows := filterVPNGateByRegion(
		mergeVPNGateLatencies(u.m.vpnNodes, loadVPNGateLatencies()), cfg.RegionFilter)
	needle := strings.ToLower(strings.TrimSpace(u.m.nodeSearch))
	if needle != "" {
		kept := rows[:0]
		for _, n := range rows {
			if strings.Contains(strings.ToLower(n.HostName+" "+n.IP+" "+n.CountryLong+" "+n.CountryShort), needle) {
				kept = append(kept, n)
			}
		}
		rows = kept
	}
	cols := []struct {
		at    float64
		label string
	}{
		{0.02, "节点"}, {0.30, "国家 / 地区"}, {0.46, "IP : 端口"},
		{0.64, "API Ping"}, {0.76, "实测延迟"}, {0.88, "选中"},
	}
	gridY, tableH := u.exitTableFrame(c, x, y+exitHeadH+14, w, cols,
		trf("共 %d 个节点 · 点击一行设为固定节点（pin）", len(rows)))
	if len(rows) == 0 {
		u.textC(c, tr("暂无节点，点击「刷新节点」拉取（经 WARP 底座）"),
			u.f.f10, th.faint, u.r(x+16, y+exitHeadH+14+tableH/2-12, w-32, 24))
		return
	}
	const rowH = 58.0
	maxRows := int((tableH - 36 - 30 - 8) / rowH)
	start, end := u.scrollWindow(len(rows), maxRows)
	lat := loadVPNGateLatencies()
	for i, n := range rows[start:end] {
		ry := gridY + float64(i)*rowH
		active := u.m.set.OpenVPNNode != "" && u.m.set.OpenVPNNode == n.id()
		u.modeRowBg(c, x, ry, w, rowH, "pickvpnnode:"+n.id(), active)
		name := n.HostName
		if name == "" {
			name = n.IP
		}
		u.txt(c, x+w*0.02, ry+9, w*0.26, 20, clipName(name), u.f.f10b, th.text)
		u.txt(c, x+w*0.02, ry+31, w*0.26, 16, strings.ToUpper(n.Proto)+" · "+trf("会话 %d", n.Sessions), u.f.f8, th.faint)
		u.txt(c, x+w*0.30, ry+(rowH-18)/2, w*0.14, 18, regionName(n.CountryShort), u.f.f9, th.dim)
		u.txt(c, x+w*0.46, ry+(rowH-18)/2, w*0.16, 18, n.endpoint(), u.f.fmono, th.dim)
		ping := "—"
		if n.PingMS > 0 {
			ping = itoa(int64(n.PingMS)) + " ms"
		}
		u.txt(c, x+w*0.64, ry+(rowH-18)/2, 80, 18, ping, u.f.f9, th.dim)
		latTxt, latCol := tr("未检测"), th.faint
		if e, ok := lat[n.id()]; ok {
			if e.MS > 0 {
				latTxt, latCol = itoa(e.MS)+" ms", homeLatColor(int(e.MS))
			} else {
				latTxt, latCol = tr("不可达"), th.bad
			}
		}
		u.txt(c, x+w*0.76, ry+(rowH-18)/2, 90, 18, latTxt, u.f.f10b, latCol)
		u.modeSelectCell(c, x, ry, w, rowH, active)
		u.addSpot("pickvpnnode:"+n.id(), u.r(x+8, ry+2, w-100, rowH-4), true)
	}
}

// ---------------------------------------------------------------------------
// Psiphon module
// ---------------------------------------------------------------------------

func (u *natUI) paintPsiphonModule(c *walk.Canvas, x, y, w float64) {
	cfg := u.m.set.ExitModules.Psiphon
	srcText := psiphonSourceText(cfg)
	resolved, rerr := resolvePsiphonClientConfigFor(coreDirOrEmpty(), cfg.ConfigSource, cfg.ConfigPath)
	state := tr("已就绪")
	if rerr != nil {
		state = tr("未就绪: ") + rerr.Error()
	} else {
		srcText += " · " + resolved
	}
	u.cardPlain(c, x, y, w, exitHeadH)
	u.txt(c, x+16, y+12, w-32, 20, tr("Psiphon 出口地区"), u.f.f13b, th.text)
	u.txt(c, x+16, y+40, w-32, 16, tr("配置源: ")+srcText, u.f.f8, th.dim)
	u.txt(c, x+16, y+58, w-32, 16,
		trf("状态: %s · 地区策略 %s · 首选地区 %s · 延迟按地区逐个实测（每个地区数秒到数十秒）",
			state, cfg.RegionPolicy, regionName(u.m.set.PsiphonRegion)), u.f.f8, th.faint)
	u.exitButtons(c, x+16, y+80, []struct {
		id, label string
		primary   bool
		enabled   bool
	}{
		{"exit:psisrc", "配置源管理", false, true},
		{"exit:psipolicy", "拉取策略", false, true},
		{"exit:psilat", "延迟测试", true, !u.m.exitBusy && !u.m.connected && !u.m.working && !u.m.connecting},
	})

	regions := currentPsiphonRegions()
	lat := loadPsiphonLatencies()
	cols := []struct {
		at    float64
		label string
	}{
		{0.02, "地区"}, {0.30, "状态"}, {0.44, "建隧道"},
		{0.58, "探针 RTT"}, {0.72, "出口 IP"}, {0.88, "选中"},
	}
	gridY, tableH := u.exitTableFrame(c, x, y+exitHeadH+14, w, cols,
		trf("共 %d 个地区 · 点击一行设为首选地区", len(regions)))
	const rowH = 58.0
	maxRows := int((tableH - 36 - 30 - 8) / rowH)
	start, end := u.scrollWindow(len(regions), maxRows)
	for i, r := range regions[start:end] {
		ry := gridY + float64(i)*rowH
		active := u.m.set.PsiphonRegion == r.cc
		u.modeRowBg(c, x, ry, w, rowH, "pickregion:"+r.cc, active)
		u.flagChip(c, x+w*0.02, ry+(rowH-23)/2, 34, 23, r.cc)
		u.txt(c, x+w*0.02+44, ry+(rowH-18)/2, w*0.20, 18, regionName(r.cc), u.f.f10b, th.text)
		status, scol := tr("未测"), th.faint
		tunnel, rtt, egress, when := "—", "—", "—", ""
		if e, ok := lat[r.cc]; ok {
			when = e.At.Format("15:04:05")
			if e.Err != "" {
				status, scol = tr("失败"), th.bad
			} else {
				status, scol = tr("已测"), th.ok
				tunnel = itoa(e.TunnelMS) + " ms"
				rtt = itoa(e.RTTMS) + " ms"
				if e.EgressIP != "" {
					egress = e.EgressIP
				}
			}
		}
		u.txt(c, x+w*0.30, ry+(rowH-18)/2, w*0.12, 18, status, u.f.f9, scol)
		u.txt(c, x+w*0.44, ry+(rowH-18)/2, 90, 18, tunnel, u.f.f9, th.dim)
		u.txt(c, x+w*0.58, ry+(rowH-18)/2, 90, 18, rtt, u.f.f9, th.dim)
		u.txt(c, x+w*0.72, ry+(rowH-18)/2, w*0.14, 18, egress, u.f.fmono, th.dim)
		if when != "" {
			u.txt(c, x+w*0.72, ry+(rowH-18)/2+18, w*0.14, 14, when, u.f.f8, th.faint)
		}
		u.modeSelectCell(c, x, ry, w, rowH, active)
		u.addSpot("pickregion:"+r.cc, u.r(x+8, ry+2, w-100, rowH-4), true)
	}
}

// coreDirOrEmpty is coreDir for painters, which cannot return an error.
func coreDirOrEmpty() string {
	d, err := coreDir()
	if err != nil {
		return ""
	}
	return d
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

// exitSetView switches the Mode page between the main view and the two exit
// modules. Entering the VPNGate module loads the cached pool only: opening
// a management page never fetches or probes by itself.
func (u *natUI) exitSetView(view string) {
	u.m.exitView = view
	u.m.scroll = 0
	if view == "vpngate" {
		u.loadVPNGateCacheOnly()
	}
	u.invalidate()
}

func (u *natUI) exitEditVPNSources() {
	cur := exitSourcesText(u.m.set.ExitModules.VPNGate.Sources)
	text, ok := u.promptTextCheck(tr("VPNGate 拉取源管理"),
		tr("每行一个 http(s) 地址，行首加 ! 表示停用；清空 = 恢复官方默认源"), cur,
		func(s string) error {
			_, err := parseExitSourcesText(s)
			return err
		})
	if !ok {
		return
	}
	srcs, err := parseExitSourcesText(text)
	if err != nil {
		u.addLog(tr("拉取源保存失败: ")+err.Error(), true)
		return
	}
	u.mutateSettings(func(s *clientSettings) { s.ExitModules.VPNGate.Sources = srcs })
	u.addLog(trf("VPNGate 拉取源已更新: %d 个", len(srcs)), false)
}

func (u *natUI) exitEditVPNPolicy() {
	cur := vpnGatePolicyText(u.m.set.ExitModules.VPNGate, u.m.set.exitFetchOrder())
	text, ok := u.promptTextCheck(tr("VPNGate 拉取策略"),
		tr("ttl/timeout/order/max/region/cooldown，数字 0 = 默认值"), cur,
		func(s string) error {
			_, err := parseVPNGatePolicyText(s)
			return err
		})
	if !ok {
		return
	}
	pol, err := parseVPNGatePolicyText(text)
	if err != nil {
		u.addLog(tr("拉取策略保存失败: ")+err.Error(), true)
		return
	}
	u.mutateSettings(func(s *clientSettings) { s.ExitModules.VPNGate = pol })
	u.addLog(tr("VPNGate 拉取策略已更新"), false)
}

func (u *natUI) exitEditPsiphonSource() {
	cur := psiphonSourceText(u.m.set.ExitModules.Psiphon)
	text, ok := u.promptTextCheck(tr("Psiphon 配置源管理"),
		tr("auto = 环境变量/core 目录；core = 强制 core 目录；custom:路径 = 自定义 client.config"), cur,
		func(s string) error {
			_, _, err := parsePsiphonSourceText(s)
			return err
		})
	if !ok {
		return
	}
	source, path, err := parsePsiphonSourceText(text)
	if err != nil {
		u.addLog(tr("配置源保存失败: ")+err.Error(), true)
		return
	}
	u.mutateSettings(func(s *clientSettings) {
		s.ExitModules.Psiphon.ConfigSource = source
		s.ExitModules.Psiphon.ConfigPath = path
	})
	u.addLog(tr("Psiphon 配置源已更新: ")+source, false)
}

func (u *natUI) exitEditPsiphonPolicy() {
	cur := psiphonPolicyText(u.m.set.ExitModules.Psiphon, u.m.set.PsiphonRegion)
	text, ok := u.promptTextCheck(tr("Psiphon 拉取策略"),
		tr("policy=auto/fixed/best；timeout = 单地区建隧道超时秒；restarts = 守护重启上限；region = 首选地区或 auto"), cur,
		func(s string) error {
			_, err := parsePsiphonPolicyText(s)
			return err
		})
	if !ok {
		return
	}
	patch, err := parsePsiphonPolicyText(text)
	if err != nil {
		u.addLog(tr("策略保存失败: ")+err.Error(), true)
		return
	}
	u.mutateSettings(func(s *clientSettings) {
		s.ExitModules.Psiphon.RegionPolicy = patch.Settings.RegionPolicy
		s.ExitModules.Psiphon.TunnelTimeoutSeconds = patch.Settings.TunnelTimeoutSeconds
		s.ExitModules.Psiphon.MaxRestarts = patch.Settings.MaxRestarts
		if patch.HasRegion {
			s.PsiphonRegion = patch.Region
		}
	})
	u.addLog(tr("Psiphon 策略已更新"), false)
}

// exitVPNLatency runs the batch TCP light test over the module's current
// scope (region filter applied). Every dial rides a tunnel — the live
// session's core when one is up, otherwise a throwaway WARP underlay —
// because the relays do not answer direct dials from the user's network.
// It measures port reachability only; the OpenVPN handshake probe remains
// the admission test for a connect. No underlay means an honest failure,
// never a direct fallback.
func (u *natUI) exitVPNLatency() {
	if u.m.exitBusy {
		return
	}
	nodes := filterVPNGateByRegion(u.m.vpnNodes, u.m.set.ExitModules.VPNGate.RegionFilter)
	if len(nodes) == 0 {
		u.addLog(tr("暂无可测节点，请先点「刷新节点」"), true)
		return
	}
	u.m.exitBusy = true
	u.addLog(trf("开始 VPNGate 延迟轻测: %d 个节点（经 WARP 底座）", len(nodes)), false)
	u.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, 2*time.Minute)
		defer cancel()
		var results []vpnGateLatencyResult
		var rerr error
		st, _ := loadState()
		if vpnLatencyRoute(st.Connected, st.MixedPort) == "session" {
			mp := st.MixedPort
			results = measureVPNGateLatenciesWithDial(ctx, nodes, func(c context.Context, addr string) (net.Conn, error) {
				return socks5Dial(c, mp, addr, vpnGateProbeTimeout)
			})
		} else if attempts, prefer, aerr := u.underlayAttempts(); aerr != nil {
			rerr = aerr
		} else {
			rerr = withUnderlayTunnel(ctx, attempts, prefer, func(dial func(context.Context, string) (net.Conn, error)) error {
				results = measureVPNGateLatenciesWithDial(ctx, nodes, dial)
				return nil
			})
		}
		okN := 0
		for _, r := range results {
			if r.OK {
				okN++
			}
		}
		u.sync(func() {
			u.m.exitBusy = false
			if rerr != nil {
				u.addLog(tr("VPNGate 延迟轻测失败: 无法建立 WARP 底座: ")+rerr.Error(), true)
			} else {
				u.m.vpnNodes = mergeVPNGateLatencies(u.m.vpnNodes, loadVPNGateLatencies())
				u.addLog(trf("VPNGate 延迟轻测完成: %d/%d 可达", okN, len(results)), false)
			}
			u.invalidate()
		})
	}()
}

// exitPsiphonLatency probes every listed region in sequence. Each probe
// starts its own sidecar, so this is refused while a session is up: the
// numbers must never disturb (or be confused with) the live tunnel.
func (u *natUI) exitPsiphonLatency() {
	if u.m.exitBusy {
		return
	}
	if u.m.connected || u.m.working || u.m.connecting {
		u.addLog(tr("已连接时不能做 Psiphon 地区实测，请先断开"), true)
		return
	}
	regions := currentPsiphonRegions()
	if len(regions) == 0 {
		u.addLog(tr("暂无地区列表"), true)
		return
	}
	u.m.exitBusy = true
	u.addLog(trf("开始 Psiphon 地区实测: %d 个地区（经 WARP 底座，逐个串行，每个数秒到数十秒）", len(regions)), false)
	u.invalidate()
	go func() {
		attempts, prefer, aerr := u.underlayAttempts()
		if aerr != nil {
			u.sync(func() {
				u.m.exitBusy = false
				u.addLog(tr("Psiphon 地区实测失败: 无法建立 WARP 底座: ")+aerr.Error(), true)
				u.invalidate()
			})
			return
		}
		for _, r := range regions {
			res := probePsiphonRegion(u.ctx, r.cc, attempts, prefer)
			u.sync(func() {
				if res.Err != "" {
					u.addLog(trf("Psiphon 地区 %s 实测失败: %s", res.Region, res.Err), true)
				} else {
					u.addLog(trf("Psiphon 地区 %s: 建隧道 %d ms，探针 %d ms，出口 %s",
						res.Region, res.TunnelMS, res.RTTMS, res.EgressIP), false)
				}
				u.invalidate()
			})
		}
		u.sync(func() {
			u.m.exitBusy = false
			// The "best" region policy spends the measurements immediately:
			// the lowest-RTT region becomes the preferred exit region.
			if u.m.set.ExitModules.Psiphon.RegionPolicy == "best" {
				if best := bestPsiphonRegion(loadPsiphonLatencies()); best != "" {
					u.mutateSettings(func(s *clientSettings) { s.PsiphonRegion = best })
					u.addLog(tr("已按实测最优更新首选地区: ")+best, false)
				}
			}
			u.addLog(tr("Psiphon 地区实测完成"), false)
			u.invalidate()
		})
	}()
}

// ---------------------------------------------------------------------------
// Simple proxy module (简单代理出口)
// ---------------------------------------------------------------------------

// proxyDelayCell resolves a node's latency cell text and colour from its
// stored measurement: 未检测 (never tested), the measured ms, or 不可达
// (tested, no answer). Shared by the simple and airport tables.
func proxyDelayCell(p ProxySpec) (string, walk.Color) {
	if p.DelayErr {
		return tr("不可达"), th.bad
	}
	if p.DelayMS > 0 {
		return itoa(int64(p.DelayMS)) + " ms", homeLatColor(p.DelayMS)
	}
	return tr("未检测"), th.faint
}

// paintProxyRows draws the shared node table (name / type / endpoint /
// latency / select) used by the simple and airport modules and returns
// nothing; row clicks carry "pickexitnode:<name>".
func (u *natUI) paintProxyRows(c *walk.Canvas, x, y, w float64, rows []ProxySpec, foot string) {
	cols := []struct {
		at    float64
		label string
	}{
		{0.02, "节点"}, {0.30, "类型"}, {0.44, "服务器"},
		{0.68, "延迟"}, {0.88, "选中"},
	}
	gridY, tableH := u.exitTableFrame(c, x, y, w, cols, foot)
	const rowH = 58.0
	maxRows := int((tableH - 36 - 30 - 8) / rowH)
	start, end := u.scrollWindow(len(rows), maxRows)
	for i, p := range rows[start:end] {
		ry := gridY + float64(i)*rowH
		active := u.m.set.ConnMode == "subscription" && u.m.set.ActiveProxy == p.Name && !u.m.set.SubAutoSelect
		u.modeRowBg(c, x, ry, w, rowH, "pickexitnode:"+p.Name, active)
		u.txt(c, x+w*0.02, ry+9, w*0.26, 20, clipName(p.Name), u.f.f10b, th.text)
		sub := p.Type
		if fieldString(p.Fields["username"]) != "" {
			sub += " · " + tr("有认证")
		}
		u.txt(c, x+w*0.02, ry+31, w*0.26, 16, sub, u.f.f8, th.faint)
		u.txt(c, x+w*0.30, ry+(rowH-18)/2, w*0.12, 18, strings.ToUpper(p.Type), u.f.f9, th.dim)
		u.txt(c, x+w*0.44, ry+(rowH-18)/2, w*0.22, 18, proxyEndpoint(p), u.f.fmono, th.dim)
		latTxt, latCol := proxyDelayCell(p)
		u.txt(c, x+w*0.68, ry+(rowH-18)/2, 90, 18, latTxt, u.f.f10b, latCol)
		u.modeSelectCell(c, x, ry, w, rowH, active)
		u.addSpot("pickexitnode:"+p.Name, u.r(x+8, ry+2, w-100, rowH-4), true)
	}
}

func (u *natUI) paintSimpleModule(c *walk.Canvas, x, y, w float64) {
	rows := u.m.set.simpleProxies()
	u.cardPlain(c, x, y, w, exitHeadH)
	u.txt(c, x+16, y+12, w-32, 20, tr("简单代理节点"), u.f.f13b, th.text)
	exit := tr("未选择")
	if u.m.set.ConnMode == "subscription" && u.m.set.proxyByName(u.m.set.ActiveProxy) != nil &&
		u.m.set.proxyByName(u.m.set.ActiveProxy).Simple {
		exit = u.m.set.ActiveProxy
	}
	u.txt(c, x+16, y+40, w-32, 16,
		trf("共 %d 个独立 HTTP / SOCKS5 代理 · 当前出口: %s", len(rows), exit), u.f.f8, th.dim)
	u.txt(c, x+16, y+58, w-32, 16,
		tr("点击一行即设为出口；增删改在「代理管理」里按行编辑（删行 = 删除）"), u.f.f8, th.faint)
	u.exitButtons(c, x+16, y+80, []struct {
		id, label string
		primary   bool
		enabled   bool
	}{
		{"exit:simpleedit", "代理管理", false, true},
		{"exit:simplelat", "延迟测试", true, !u.subDelayBusy.Load() && !u.m.working && !u.m.connecting},
	})
	if len(rows) == 0 {
		_, tableH := u.exitTableFrame(c, x, y+exitHeadH+14, w, nil,
			tr("共 0 个代理"))
		u.textC(c, tr("暂无代理，点击「代理管理」添加（每行一个）"),
			u.f.f10, th.faint, u.r(x+16, y+exitHeadH+14+tableH/2-12, w-32, 24))
		return
	}
	needle := strings.ToLower(strings.TrimSpace(u.m.nodeSearch))
	if needle != "" {
		kept := rows[:0]
		for _, p := range rows {
			if strings.Contains(strings.ToLower(p.Name+" "+proxyEndpoint(p)), needle) {
				kept = append(kept, p)
			}
		}
		rows = kept
	}
	u.paintProxyRows(c, x, y+exitHeadH+14, w, rows,
		trf("共 %d 个代理 · 点击一行设为出口", len(rows)))
}

// ---------------------------------------------------------------------------
// Airport module (机场出口)
// ---------------------------------------------------------------------------

// airportSubID is the subscription the airport module works on: the view
// filter when it still names a live source, otherwise the first source.
func (u *natUI) airportSubID() string {
	if u.m.set.subSourceByID(u.m.set.ActiveSub) != nil {
		return u.m.set.ActiveSub
	}
	if len(u.m.set.SubSources) > 0 {
		return u.m.set.SubSources[0].ID
	}
	return ""
}

func (u *natUI) paintAirportModule(c *walk.Canvas, x, y, w float64) {
	subs := u.m.set.SubSources
	selID := u.airportSubID()
	var sel *SubSource
	if selID != "" {
		sel = u.m.set.subSourceByID(selID)
	}
	rows := u.m.set.airportNodes(selID)
	u.cardPlain(c, x, y, w, exitHeadH)
	u.txt(c, x+16, y+12, w-32, 20, tr("机场订阅节点"), u.f.f13b, th.text)
	selName := tr("未选择")
	if sel != nil {
		selName = sel.Name
	}
	u.txt(c, x+16, y+40, w-32, 16,
		trf("共 %d 个订阅 · 当前订阅: %s · 节点 %d 个", len(subs), selName, len(rows)), u.f.f8, th.dim)
	u.txt(c, x+16, y+58, w-32, 16,
		tr("先选订阅，再点击某个节点即设为出口；订阅的增删改与节点页共用同一份数据"), u.f.f8, th.faint)
	u.exitButtons(c, x+16, y+80, []struct {
		id, label string
		primary   bool
		enabled   bool
	}{
		{"suburl", "添加订阅", false, true},
		{"exit:airportedit", "编辑订阅", false, sel != nil},
		{"exit:airportdel", "删除订阅", false, sel != nil},
		{"subrefreshcur", "刷新订阅", false, sel != nil},
		{"exit:airportlat", "延迟测试", true, sel != nil && !u.subDelayBusy.Load() && !u.m.working && !u.m.connecting},
	})

	// Subscription selector chips, one per source.
	chipsY := y + exitHeadH + 10
	cx := x
	for _, src := range subs {
		label := trf("%s（%d）", src.Name, u.m.set.nodesOfSub(src.ID))
		cw := u.chipAt(c, "airportsub:"+src.ID, label, cx, chipsY, src.ID == selID, true)
		cx += cw + 6
	}
	tableY := chipsY + 40
	if len(rows) == 0 {
		_, tableH := u.exitTableFrame(c, x, tableY, w, nil, tr("共 0 个节点"))
		u.textC(c, tr("该订阅暂无节点，点击「刷新订阅」拉取"),
			u.f.f10, th.faint, u.r(x+16, tableY+tableH/2-12, w-32, 24))
		return
	}
	needle := strings.ToLower(strings.TrimSpace(u.m.nodeSearch))
	if needle != "" {
		kept := rows[:0]
		for _, p := range rows {
			if strings.Contains(strings.ToLower(p.Name+" "+proxyEndpoint(p)), needle) {
				kept = append(kept, p)
			}
		}
		rows = kept
	}
	u.paintProxyRows(c, x, tableY, w, rows,
		trf("共 %d 个节点 · 点击一行设为出口", len(rows)))
}

// ---------------------------------------------------------------------------
// Actions (simple + airport)
// ---------------------------------------------------------------------------

// pickExitNode is the two new modules' row action: it applies the shared
// selection (selectExitNode — the same fields pickSubscriptionProxy sets)
// and saves. A live session is marked dirty rather than silently kept on
// the old exit, matching deleteSubscription's repair behaviour.
func (u *natUI) pickExitNode(name string) {
	if !u.m.set.selectExitNode(name) {
		u.addLog(tr("出口节点设置失败")+": "+name, true)
		u.invalidate()
		return
	}
	if u.m.connected {
		u.m.setDirty = true
	}
	if err := saveSettings(u.m.set); err != nil {
		u.addLog(tr("设置保存失败: ")+err.Error(), true)
	}
	u.addLog(tr("当前出口节点")+": "+name, false)
	u.invalidate()
}

// exitEditSimpleProxies is the simple module's CRUD surface: the whole
// standalone list as editable lines (add = new line, delete = remove the
// line), validated by the same parser the dialog checks before closing.
func (u *natUI) exitEditSimpleProxies() {
	cur := simpleProxiesText(u.m.set.simpleProxies())
	text, ok := u.promptTextCheck(tr("简单代理管理"),
		tr("每行一个: 名称 | 类型(http/socks5) | 服务器 | 端口 | 用户名 | 密码（后两项可空）；删行即删除"), cur,
		func(s string) error {
			_, err := parseSimpleProxiesText(s)
			return err
		})
	if !ok {
		return
	}
	fresh, err := parseSimpleProxiesText(text)
	if err != nil {
		u.addLog(tr("代理保存失败: ")+err.Error(), true)
		return
	}
	var rerr error
	u.mutateSettings(func(s *clientSettings) { rerr = s.replaceSimpleProxies(fresh) })
	if rerr != nil {
		u.addLog(tr("代理保存失败: ")+rerr.Error(), true)
		return
	}
	u.addLog(trf("简单代理已更新: %d 个", len(fresh)), false)
}

// exitSimpleLatency measures the standalone entries with the shared
// subscription delay pass (mihomo delay API over a throwaway core, or the
// live session's core when one is up).
func (u *natUI) exitSimpleLatency() {
	if !u.subDelayBusy.CompareAndSwap(false, true) {
		u.addLog(tr("延迟测试正在进行中"), false)
		return
	}
	proxies := u.m.set.simpleProxies()
	if len(proxies) == 0 {
		u.subDelayBusy.Store(false)
		u.addLog(tr("暂无简单代理，请先点「代理管理」添加"), true)
		return
	}
	u.runProxyDelayTest(proxies)
}

// exitAirportLatency measures the selected subscription's nodes with the
// same shared delay pass.
func (u *natUI) exitAirportLatency() {
	if !u.subDelayBusy.CompareAndSwap(false, true) {
		u.addLog(tr("延迟测试正在进行中"), false)
		return
	}
	proxies := u.m.set.airportNodes(u.airportSubID())
	if len(proxies) == 0 {
		u.subDelayBusy.Store(false)
		u.addLog(tr("该订阅暂无节点，请先点「刷新订阅」"), true)
		return
	}
	u.runProxyDelayTest(proxies)
}

func (u *natUI) exitAirportEdit() {
	if id := u.airportSubID(); id != "" {
		u.editSubscription(id)
	}
}

func (u *natUI) exitAirportDelete() {
	if id := u.airportSubID(); id != "" {
		u.deleteSubscription(id)
	}
}
