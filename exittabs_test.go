package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// TestUnderlayProtoOrder pins the throwaway-underlay protocol choice: the
// user's own single-hop protocol first, then the shipped reliability
// order (AWG — the DPI survivor and default — then WG, MASQUE, MASQUE-H2).
// Chained shapes (GOOL / MASQUE-MM) are mihomo renderings, not underlays,
// so they contribute nothing and the preference order rules.
func TestUnderlayProtoOrder(t *testing.T) {
	cases := []struct {
		preferred string
		want      []string
	}{
		{"awg", []string{"awg", "wg", "masque", "masque-h2"}},
		{"wg", []string{"wg", "awg", "masque", "masque-h2"}},
		{"masque-h2", []string{"masque-h2", "awg", "wg", "masque"}},
		{"wwarp", []string{"awg", "wg", "masque", "masque-h2"}},
		{"masque-mm", []string{"awg", "wg", "masque", "masque-h2"}},
		{"", []string{"awg", "wg", "masque", "masque-h2"}},
		{"bogus", []string{"awg", "wg", "masque", "masque-h2"}},
	}
	for _, tc := range cases {
		got := underlayProtoOrder(tc.preferred)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("underlayProtoOrder(%q) = %v, want %v", tc.preferred, got, tc.want)
		}
	}
}

// TestVPNLatencyRoute pins the batch test's routing decision: a live
// session's core is the route when one is up; otherwise a throwaway
// underlay must be built. Direct is never a route.
func TestVPNLatencyRoute(t *testing.T) {
	if got := vpnLatencyRoute(true, 7890); got != "session" {
		t.Errorf("live session route = %q, want session", got)
	}
	if got := vpnLatencyRoute(true, 0); got != "underlay" {
		t.Errorf("portless session route = %q, want underlay", got)
	}
	if got := vpnLatencyRoute(false, 7890); got != "underlay" {
		t.Errorf("idle route = %q, want underlay", got)
	}
}

// TestExitFetchOrderDropsDirect pins the fetch-channel contract: "direct"
// is a legacy spelling that normalize and the resolver both drop, and the
// shipped default is WARP then cache.
func TestExitFetchOrderDropsDirect(t *testing.T) {
	s := defaultSettings()
	if got := s.exitFetchOrder(); strings.Join(got, ",") != "warp,cache" {
		t.Errorf("default order = %v, want [warp cache]", got)
	}
	s.ExitModules.VPNGate.FetchOrder = []string{"direct", "cache", "warp"}
	s.normalize()
	if got := s.exitFetchOrder(); strings.Join(got, ",") != "cache,warp" {
		t.Errorf("stored order with direct = %v, want [cache warp]", got)
	}
	s.ExitModules.VPNGate.FetchOrder = []string{"direct"}
	s.normalize()
	if got := s.exitFetchOrder(); strings.Join(got, ",") != "warp,cache" {
		t.Errorf("direct-only order = %v, want the [warp cache] default", got)
	}
}

// TestSimpleProxiesTextRoundTrip checks the editor format/parse pair is
// stable and that the parser rejects what the dialog must not save.
func TestSimpleProxiesTextRoundTrip(t *testing.T) {
	in := []ProxySpec{
		{Name: "家里宽带", Type: "socks5", Simple: true,
			Fields: map[string]any{"server": "192.168.1.10", "port": 1080}},
		{Name: "公司 HTTP", Type: "http", Simple: true,
			Fields: map[string]any{"server": "proxy.example.com", "port": 8080, "username": "u1", "password": "p1"}},
	}
	text := simpleProxiesText(in)
	back, err := parseSimpleProxiesText(text)
	if err != nil {
		t.Fatalf("parse simple proxies: %v", err)
	}
	if len(back) != 2 || back[0].Name != "家里宽带" || back[0].Type != "socks5" ||
		proxyFieldInt(back[0].Fields["port"]) != 1080 || !back[0].Simple {
		t.Errorf("round trip[0] = %+v (from %q)", back[0], text)
	}
	if back[1].Type != "http" || fieldString(back[1].Fields["username"]) != "u1" ||
		fieldString(back[1].Fields["password"]) != "p1" {
		t.Errorf("round trip[1] = %+v", back[1])
	}
	if simpleProxiesText(back) != text {
		t.Errorf("format(parse(x)) drifted:\n%q\n%q", simpleProxiesText(back), text)
	}

	// "socks" is accepted and stored as the mihomo spelling.
	got, err := parseSimpleProxiesText("a | socks | 10.0.0.1 | 1080")
	if err != nil || len(got) != 1 || got[0].Type != "socks5" {
		t.Errorf("socks alias = %+v, %v; want one socks5 entry", got, err)
	}
	for _, bad := range []string{
		"a | vmess | 10.0.0.1 | 1080",                          // unsupported type
		"a | http | 10.0.0.1 | 99999",                          // port out of range
		"a | http | 10.0.0.1 | x",                              // port not a number
		"a | http |  | 8080",                                   // no server
		"a | http | 10.0.0.1",                                  // too few fields
		"a | http | 10.0.0.1 | 80\na | socks5 | 10.0.0.2 | 81", // duplicate name
	} {
		if _, err := parseSimpleProxiesText(bad); err == nil {
			t.Errorf("bad editor text %q must be rejected", bad)
		}
	}
	if got, err := parseSimpleProxiesText("  \n"); err != nil || len(got) != 0 {
		t.Errorf("empty text = %+v, %v; want none, nil", got, err)
	}
}

// TestSelectExitNode pins the shared exit selection the two new modules
// make: the same fields the WARP / 订阅 view's pick sets, plus the view
// filter following an airport selection.
func TestSelectExitNode(t *testing.T) {
	s := defaultSettings()
	s.CustomProxies = []ProxySpec{
		{Name: "独立", Type: "socks5", Simple: true, Fields: map[string]any{"server": "10.0.0.1", "port": 1080}},
		{Name: "机场-香港01", Type: "ss", SubID: "sub1", Fields: map[string]any{"server": "hk.example", "port": 443}},
	}
	s.SubSources = []SubSource{{ID: "sub1", Name: "机场A", Kind: "url", URL: "https://a.example/sub"}}
	s.SubAutoSelect = true
	s.normalize()

	if !s.selectExitNode("独立") {
		t.Fatal("selecting a simple proxy must succeed")
	}
	if s.ConnMode != "subscription" || s.ActiveProxy != "独立" || s.SubAutoSelect {
		t.Errorf("after simple select: mode=%q active=%q auto=%v", s.ConnMode, s.ActiveProxy, s.SubAutoSelect)
	}
	if !s.selectExitNode("机场-香港01") {
		t.Fatal("selecting an airport node must succeed")
	}
	if s.ActiveProxy != "机场-香港01" || s.ActiveSub != "sub1" {
		t.Errorf("after airport select: active=%q sub=%q, want the node and its subscription",
			s.ActiveProxy, s.ActiveSub)
	}
	before := s.ActiveProxy
	if s.selectExitNode("不存在") {
		t.Error("selecting a ghost node must fail")
	}
	if s.ActiveProxy != before {
		t.Errorf("a failed select changed the exit: %q -> %q", before, s.ActiveProxy)
	}
}

// TestReplaceAndDeleteSimpleProxies covers the editor's save path: name
// collisions with subscription nodes are refused, surviving entries keep
// their measurements, and deleting the active exit repairs the selection.
func TestReplaceAndDeleteSimpleProxies(t *testing.T) {
	s := defaultSettings()
	s.CustomProxies = []ProxySpec{
		{Name: "机场-香港01", Type: "ss", SubID: "sub1", Fields: map[string]any{"server": "hk.example", "port": 443}},
		{Name: "旧代理", Type: "http", Simple: true, DelayMS: 42,
			Fields: map[string]any{"server": "10.0.0.1", "port": 8080}},
	}
	s.ActiveProxy = "旧代理"

	collide := []ProxySpec{{Name: "机场-香港01", Type: "http", Simple: true,
		Fields: map[string]any{"server": "10.0.0.9", "port": 80}}}
	if err := s.replaceSimpleProxies(collide); err == nil {
		t.Error("a name owned by a subscription node must be refused")
	}

	fresh := []ProxySpec{
		{Name: "旧代理", Type: "http", Simple: true, Fields: map[string]any{"server": "10.0.0.2", "port": 8080}},
		{Name: "新代理", Type: "socks5", Simple: true, Fields: map[string]any{"server": "10.0.0.3", "port": 1080}},
	}
	if err := s.replaceSimpleProxies(fresh); err != nil {
		t.Fatalf("replace: %v", err)
	}
	simples := s.simpleProxies()
	if len(simples) != 2 || simples[0].DelayMS != 42 {
		t.Errorf("simples after replace = %+v, want 2 with the survivor's measurement kept", simples)
	}
	if len(s.CustomProxies) != 3 {
		t.Errorf("total proxies = %d, want 3 (subscription node untouched)", len(s.CustomProxies))
	}

	if s.deleteSimpleProxy("机场-香港01") {
		t.Error("deleting a subscription node through the simple path must be refused")
	}
	if !s.deleteSimpleProxy("旧代理") {
		t.Fatal("deleting a simple proxy must succeed")
	}
	if s.ActiveProxy == "旧代理" || s.proxyByName(s.ActiveProxy) == nil {
		t.Errorf("active after delete = %q, want a live proxy", s.ActiveProxy)
	}
}

// TestNormalizeDropsBrokenSimpleEntries pins the settings guard: a
// hand-edited simple entry that cannot dial is dropped on load, a valid
// one survives, and non-simple nodes are never touched by the guard.
func TestNormalizeDropsBrokenSimpleEntries(t *testing.T) {
	s := defaultSettings()
	s.CustomProxies = []ProxySpec{
		{Name: "好", Type: "socks5", Simple: true, Fields: map[string]any{"server": "10.0.0.1", "port": float64(1080)}},
		{Name: "坏类型", Type: "vmess", Simple: true, Fields: map[string]any{"server": "10.0.0.1", "port": 1080}},
		{Name: "无服务器", Type: "http", Simple: true, Fields: map[string]any{"port": 8080}},
		{Name: "无端口", Type: "http", Simple: true, Fields: map[string]any{"server": "10.0.0.1"}},
		{Name: "订阅节点", Type: "vmess", SubID: "sub1", Fields: map[string]any{"server": "hk.example", "port": 443}},
	}
	s.normalize()
	names := map[string]bool{}
	for _, p := range s.CustomProxies {
		names[p.Name] = true
	}
	if !names["好"] || !names["订阅节点"] || len(names) != 2 {
		t.Errorf("after normalize = %v, want only 好 and 订阅节点", names)
	}
	if got := s.simpleProxies(); len(got) != 1 || got[0].Name != "好" {
		t.Errorf("simpleProxies = %+v, want just the valid entry", got)
	}
	if got := s.airportNodes("sub1"); len(got) != 1 || got[0].Name != "订阅节点" {
		t.Errorf("airportNodes = %+v, want the subscription's node", got)
	}
}

// TestMeasureVPNGateLatenciesWithDial proves the batch test measures
// through the dialer it is handed (the underlay route), not around it: a
// reachable listener answers, a dead port does not, and UDP profiles are
// skipped as before.
func TestMeasureVPNGateLatenciesWithDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, portText, _ := net.SplitHostPort(ln.Addr().String())
	port := proxyFieldInt(portText)

	nodes := []vpnGateNode{
		{HostName: "live", IP: "127.0.0.1", Port: port, Proto: "tcp", CountryShort: "JP"},
		{HostName: "dead", IP: "127.0.0.1", Port: 1, Proto: "tcp", CountryShort: "JP"},
		{HostName: "udp", IP: "127.0.0.1", Port: port, Proto: "udp", CountryShort: "JP"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// The dialer stands in for the underlay route: it adds a few ms of
	// "tunnel" latency, because a bare loopback dial rounds to 0 ms and
	// LatencyMS 0 is the unreachable spelling.
	results := measureVPNGateLatenciesWithDial(ctx, nodes, func(c context.Context, addr string) (net.Conn, error) {
		time.Sleep(3 * time.Millisecond)
		var d net.Dialer
		return d.DialContext(c, "tcp", addr)
	})
	if len(results) != 2 {
		t.Fatalf("results = %+v, want 2 (UDP skipped)", results)
	}
	byID := map[string]vpnGateLatencyResult{}
	for _, r := range results {
		byID[r.ID] = r
	}
	if !byID[nodes[0].id()].OK {
		t.Errorf("live node result = %+v, want OK", byID[nodes[0].id()])
	}
	if byID[nodes[1].id()].OK {
		t.Errorf("dead node result = %+v, want not OK", byID[nodes[1].id()])
	}
}
