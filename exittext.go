package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Text forms for the exit-module editors. The Mode page's source and policy
// panels are single-line prompt dialogs (the same promptText the rest of
// the GUI uses), so the structured settings are edited as small key=value
// texts. The format/parse pairs live here, out of the Windows GUI files, so
// they can be unit-tested anywhere: format(parse(x)) is stable, and a bad
// edit is rejected by the dialog instead of being saved half-parsed.

// exitSourcesText renders the VPNGate source list for the editor: one URL
// per line, a leading "!" marks a disabled source.
func exitSourcesText(srcs []exitSource) string {
	var b strings.Builder
	for _, s := range srcs {
		if !s.Enabled {
			b.WriteString("!")
		}
		b.WriteString(s.URL)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// parseExitSourcesText is the inverse of exitSourcesText. Entries may be
// separated by newlines, commas or semicolons. An empty text means "no
// configured sources", which the fetch code reads as the official default.
func parseExitSourcesText(text string) ([]exitSource, error) {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';'
	})
	var out []exitSource
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		enabled := true
		if strings.HasPrefix(f, "!") {
			enabled = false
			f = strings.TrimSpace(strings.TrimPrefix(f, "!"))
		}
		u, err := url.Parse(f)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("拉取源 %q 不是有效的 http(s) 地址", f)
		}
		out = append(out, exitSource{URL: f, Enabled: enabled})
	}
	if len(out) > 8 {
		return nil, fmt.Errorf("拉取源最多 8 个")
	}
	return out, nil
}

// policyFields splits a "k=v; k=v" editor text into a map, rejecting
// anything that is not a key=value pair.
func policyFields(text string) (map[string]string, error) {
	out := map[string]string{}
	for _, part := range strings.Split(text, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return nil, fmt.Errorf("%q 不是 key=value 形式", part)
		}
		out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return out, nil
}

func policyInt(fields map[string]string, key string) (int, bool, error) {
	v, ok := fields[key]
	if !ok {
		return 0, false, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, true, fmt.Errorf("%s=%q 不是整数", key, v)
	}
	return n, true, nil
}

// vpnGatePolicyText renders the VPNGate fetch strategy for the editor.
func vpnGatePolicyText(cfg vpnGateExitSettings, order []string) string {
	return fmt.Sprintf("ttl=%d; timeout=%d; order=%s; max=%d; region=%s; cooldown=%d",
		cfg.CacheTTLMinutes, cfg.FetchTimeoutSeconds, strings.Join(order, ","),
		cfg.MaxNodes, cfg.RegionFilter, cfg.FailCooldownMinutes)
}

// parseVPNGatePolicyText parses the editor text back into a settings value.
// Keys: ttl (cache minutes), timeout (fetch seconds), order (comma list of
// warp/cache — "direct" is accepted for old texts but dropped by
// normalize: fetching rides the WARP underlay), max (pool cap), region
// (alpha-2 or empty), cooldown
// (failure minutes). Zero means "shipped default" for every numeric key.
func parseVPNGatePolicyText(text string) (vpnGateExitSettings, error) {
	fields, err := policyFields(text)
	if err != nil {
		return vpnGateExitSettings{}, err
	}
	var out vpnGateExitSettings
	for key := range fields {
		switch key {
		case "ttl", "timeout", "order", "max", "region", "cooldown":
		default:
			return out, fmt.Errorf("未知策略项 %q（可用: ttl/timeout/order/max/region/cooldown）", key)
		}
	}
	if n, ok, err := policyInt(fields, "ttl"); err != nil {
		return out, err
	} else if ok {
		out.CacheTTLMinutes = n
	}
	if n, ok, err := policyInt(fields, "timeout"); err != nil {
		return out, err
	} else if ok {
		out.FetchTimeoutSeconds = n
	}
	if n, ok, err := policyInt(fields, "max"); err != nil {
		return out, err
	} else if ok {
		out.MaxNodes = n
	}
	if n, ok, err := policyInt(fields, "cooldown"); err != nil {
		return out, err
	} else if ok {
		out.FailCooldownMinutes = n
	}
	if v, ok := fields["order"]; ok && v != "" {
		out.FetchOrder = strings.Split(v, ",")
	}
	if v, ok := fields["region"]; ok {
		if strings.EqualFold(v, "auto") {
			v = ""
		}
		out.RegionFilter = v
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Simple proxy editor (简单代理出口)
// ---------------------------------------------------------------------------

// simpleProxiesText renders the standalone proxy list for the editor: one
// entry per line as "名称 | 类型 | 服务器 | 端口 | 用户名 | 密码", with
// the credential fields omitted when empty.
func simpleProxiesText(proxies []ProxySpec) string {
	var b strings.Builder
	for _, p := range proxies {
		parts := []string{
			p.Name, p.Type,
			fieldString(p.Fields["server"]),
			strconv.Itoa(proxyFieldInt(p.Fields["port"])),
			fieldString(p.Fields["username"]),
			fieldString(p.Fields["password"]),
		}
		for len(parts) > 4 && parts[len(parts)-1] == "" {
			parts = parts[:len(parts)-1]
		}
		b.WriteString(strings.Join(parts, " | "))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// parseSimpleProxiesText is the inverse of simpleProxiesText. Types are
// http and socks5 ("socks" is accepted and stored as socks5, the spelling
// mihomo renders). Names must be unique within the text — proxy names are
// global in the rendered config. An empty text is an empty list (the user
// deleted every entry), which the caller saves like any other edit.
func parseSimpleProxiesText(text string) ([]ProxySpec, error) {
	var out []ProxySpec
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) < 4 {
			return nil, fmt.Errorf("每行需为「名称 | 类型 | 服务器 | 端口」，得到 %q", line)
		}
		name, typ, server, portText := parts[0], strings.ToLower(parts[1]), parts[2], parts[3]
		if name == "" {
			return nil, fmt.Errorf("代理名称不能为空: %q", line)
		}
		if seen[name] {
			return nil, fmt.Errorf("代理名称重复: %q", name)
		}
		seen[name] = true
		if typ == "socks" {
			typ = "socks5"
		}
		if typ != "http" && typ != "socks5" {
			return nil, fmt.Errorf("类型 %q 不支持（可用: http / socks5）", parts[1])
		}
		if server == "" {
			return nil, fmt.Errorf("服务器不能为空: %q", line)
		}
		port, err := strconv.Atoi(portText)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("端口 %q 无效（1-65535）", portText)
		}
		fields := map[string]any{"server": server, "port": port}
		if len(parts) > 4 && parts[4] != "" {
			fields["username"] = parts[4]
		}
		if len(parts) > 5 && parts[5] != "" {
			fields["password"] = parts[5]
		}
		out = append(out, ProxySpec{Name: name, Type: typ, Fields: fields, Simple: true})
	}
	if len(out) > 128 {
		return nil, fmt.Errorf("简单代理最多 128 个")
	}
	return out, nil
}

// psiphonSourceText renders the Psiphon config source for the editor:
// "auto", "core", or "custom:<path>".
func psiphonSourceText(cfg psiphonExitSettings) string {
	if cfg.ConfigSource == "custom" {
		return "custom:" + cfg.ConfigPath
	}
	if cfg.ConfigSource == "" {
		return "auto"
	}
	return cfg.ConfigSource
}

// parsePsiphonSourceText parses the source editor text. A bare file path is
// accepted as a custom source, since that is what a user pastes.
func parsePsiphonSourceText(text string) (source, path string, err error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "" || strings.EqualFold(text, "auto"):
		return "auto", "", nil
	case strings.EqualFold(text, "core") || strings.EqualFold(text, "embedded") || strings.EqualFold(text, "external"):
		return "core", "", nil
	case strings.HasPrefix(strings.ToLower(text), "custom:"):
		p := strings.TrimSpace(text[len("custom:"):])
		if p == "" {
			return "", "", fmt.Errorf("custom 来源需要填写 client.config 路径")
		}
		return "custom", p, nil
	case strings.ContainsAny(text, `\/`) || strings.HasSuffix(strings.ToLower(text), ".config"):
		return "custom", text, nil
	default:
		return "", "", fmt.Errorf("无法识别的配置源 %q（可用: auto / core / custom:路径）", text)
	}
}

// psiphonPolicyText renders the Psiphon strategy for the editor.
func psiphonPolicyText(cfg psiphonExitSettings, region string) string {
	return fmt.Sprintf("policy=%s; timeout=%d; restarts=%d; region=%s",
		cfg.RegionPolicy, cfg.TunnelTimeoutSeconds, cfg.MaxRestarts, region)
}

// psiphonPolicyPatch is parsePsiphonPolicyText's result: the settings value
// plus the preferred region, which lives in the older PsiphonRegion field.
type psiphonPolicyPatch struct {
	Settings  psiphonExitSettings
	Region    string
	HasRegion bool
}

// parsePsiphonPolicyText parses keys: policy (auto/fixed/best), timeout
// (tunnel seconds), restarts (watchdog cap), region (alpha-2 or auto).
func parsePsiphonPolicyText(text string) (psiphonPolicyPatch, error) {
	fields, err := policyFields(text)
	if err != nil {
		return psiphonPolicyPatch{}, err
	}
	var out psiphonPolicyPatch
	for key := range fields {
		switch key {
		case "policy", "timeout", "restarts", "region":
		default:
			return out, fmt.Errorf("未知策略项 %q（可用: policy/timeout/restarts/region）", key)
		}
	}
	if v, ok := fields["policy"]; ok {
		out.Settings.RegionPolicy = v
	}
	if n, ok, err := policyInt(fields, "timeout"); err != nil {
		return out, err
	} else if ok {
		out.Settings.TunnelTimeoutSeconds = n
	}
	if n, ok, err := policyInt(fields, "restarts"); err != nil {
		return out, err
	} else if ok {
		out.Settings.MaxRestarts = n
	}
	if v, ok := fields["region"]; ok {
		out.HasRegion = true
		if strings.EqualFold(v, "auto") {
			v = ""
		}
		out.Region = v
	}
	return out, nil
}
