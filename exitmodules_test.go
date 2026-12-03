package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestExitModulesDefaultsKeepShippedBehaviour pins the compatibility
// promise: a settings file with no exit_modules section (every install
// before this feature) resolves to the exact constants the client shipped
// with, and an old file loads without error.
func TestExitModulesDefaultsKeepShippedBehaviour(t *testing.T) {
	s := defaultSettings()
	s.normalize()
	if got := s.vpnGateCacheTTL(); got != vpnGateCacheTTL {
		t.Errorf("cache TTL = %v, want shipped %v", got, vpnGateCacheTTL)
	}
	if got := s.vpnGateFetchTimeout(); got != vpnGateFetchTimeout {
		t.Errorf("fetch timeout = %v, want shipped %v", got, vpnGateFetchTimeout)
	}
	if got := s.vpnGateMaxNodes(); got != vpnGateMaxNodes {
		t.Errorf("max nodes = %d, want shipped %d", got, vpnGateMaxNodes)
	}
	if got := s.vpnGateFailCooldown(); got != vpnGateFailTTL {
		t.Errorf("fail cooldown = %v, want shipped %v", got, vpnGateFailTTL)
	}
	srcs := s.enabledExitSources()
	if len(srcs) != 1 || srcs[0].URL != vpnGateAPIURL || !srcs[0].Enabled {
		t.Errorf("default sources = %+v, want the single official source", srcs)
	}
	order := s.exitFetchOrder()
	if len(order) != 3 || order[0] != "direct" || order[1] != "warp" || order[2] != "cache" {
		t.Errorf("default fetch order = %v, want [direct warp cache]", order)
	}
	if s.ExitModules.Psiphon.ConfigSource != "auto" || s.ExitModules.Psiphon.RegionPolicy != "auto" {
		t.Errorf("psiphon defaults = %q/%q, want auto/auto",
			s.ExitModules.Psiphon.ConfigSource, s.ExitModules.Psiphon.RegionPolicy)
	}

	// An old settings.json (no exit_modules key at all) must load as the
	// same defaults.
	var old clientSettings
	if err := json.Unmarshal([]byte(`{"theme":"dark","psiphon":true}`), &old); err != nil {
		t.Fatalf("unmarshal old settings: %v", err)
	}
	old.normalize()
	if got := old.enabledExitSources(); len(got) != 1 || got[0].URL != vpnGateAPIURL {
		t.Errorf("old file sources = %+v, want official default", got)
	}
}

// TestExitModulesNormalizeClamps feeds a hand-edited file with duplicates,
// unknown spellings and out-of-range numbers and checks every value lands
// in the range the fetch/probe code understands.
func TestExitModulesNormalizeClamps(t *testing.T) {
	s := defaultSettings()
	s.ExitModules.VPNGate.Sources = []exitSource{
		{Name: " ", URL: " https://mirror.example/api ", Enabled: true},
		{Name: "dup", URL: "https://mirror.example/api", Enabled: true},
		{Name: "empty", URL: " ", Enabled: true},
		{Name: "off", URL: "https://off.example/api", Enabled: false},
	}
	s.ExitModules.VPNGate.CacheTTLMinutes = -5
	s.ExitModules.VPNGate.FetchTimeoutSeconds = 9999
	s.ExitModules.VPNGate.FetchOrder = []string{"warp", "bogus", "warp", "direct"}
	s.ExitModules.VPNGate.MaxNodes = 99999
	s.ExitModules.VPNGate.RegionFilter = "jpn"
	s.ExitModules.VPNGate.FailCooldownMinutes = -1
	s.ExitModules.Psiphon.ConfigSource = "Embedded"
	s.ExitModules.Psiphon.RegionPolicy = "BEST"
	s.ExitModules.Psiphon.TunnelTimeoutSeconds = 99999
	s.ExitModules.Psiphon.MaxRestarts = -2
	s.normalize()

	em := s.ExitModules
	if len(em.VPNGate.Sources) != 2 {
		t.Fatalf("sources = %+v, want 2 after dedupe/drop-empty", em.VPNGate.Sources)
	}
	if em.VPNGate.Sources[0].URL != "https://mirror.example/api" || em.VPNGate.Sources[0].Name == "" {
		t.Errorf("source[0] = %+v, want trimmed URL and a derived name", em.VPNGate.Sources[0])
	}
	if got := s.enabledExitSources(); len(got) != 1 || got[0].URL != "https://mirror.example/api" {
		t.Errorf("enabled sources = %+v, want only the enabled mirror", got)
	}
	if em.VPNGate.CacheTTLMinutes != 0 || em.VPNGate.FailCooldownMinutes != 0 {
		t.Errorf("negative values must clamp to 0 (shipped default), got ttl=%d cooldown=%d",
			em.VPNGate.CacheTTLMinutes, em.VPNGate.FailCooldownMinutes)
	}
	if em.VPNGate.FetchTimeoutSeconds != 120 || em.VPNGate.MaxNodes != 2000 {
		t.Errorf("over-range values must clamp, got timeout=%d max=%d",
			em.VPNGate.FetchTimeoutSeconds, em.VPNGate.MaxNodes)
	}
	if order := s.exitFetchOrder(); len(order) != 2 || order[0] != "warp" || order[1] != "direct" {
		t.Errorf("fetch order = %v, want [warp direct] after dropping bogus/dup", order)
	}
	if em.VPNGate.RegionFilter != "" {
		t.Errorf("region filter = %q, want empty for a non alpha-2 value", em.VPNGate.RegionFilter)
	}
	if em.Psiphon.ConfigSource != "core" {
		t.Errorf("config source = %q, want core (embedded alias)", em.Psiphon.ConfigSource)
	}
	if em.Psiphon.RegionPolicy != "best" {
		t.Errorf("region policy = %q, want best", em.Psiphon.RegionPolicy)
	}
	if em.Psiphon.TunnelTimeoutSeconds != 600 || em.Psiphon.MaxRestarts != 0 {
		t.Errorf("psiphon clamps: timeout=%d restarts=%d, want 600/0",
			em.Psiphon.TunnelTimeoutSeconds, em.Psiphon.MaxRestarts)
	}

	// A custom source with no path falls back to auto instead of breaking
	// every Psiphon start.
	s2 := defaultSettings()
	s2.ExitModules.Psiphon.ConfigSource = "custom"
	s2.normalize()
	if s2.ExitModules.Psiphon.ConfigSource != "auto" {
		t.Errorf("custom without path = %q, want auto", s2.ExitModules.Psiphon.ConfigSource)
	}
	// Configured values win over the shipped constants.
	s3 := defaultSettings()
	s3.ExitModules.VPNGate.CacheTTLMinutes = 30
	s3.normalize()
	if got := s3.vpnGateCacheTTL(); got != 30*time.Minute {
		t.Errorf("configured TTL = %v, want 30m", got)
	}
}

// TestVPNGateLatencyMergeAndSort checks the pure halves of the light test:
// merging never touches the API ping, and results sort reachable-first.
func TestVPNGateLatencyMergeAndSort(t *testing.T) {
	nodes := []vpnGateNode{
		{IP: "1.1.1.1", Port: 443, Proto: "tcp", CountryShort: "JP", PingMS: 111},
		{IP: "2.2.2.2", Port: 443, Proto: "tcp", CountryShort: "US", PingMS: 222},
		{IP: "3.3.3.3", Port: 1194, Proto: "udp", CountryShort: "DE", PingMS: 333},
	}
	m := map[string]vpnGateLatencyEntry{
		nodes[1].id(): {MS: 42},
		nodes[0].id(): {MS: 0}, // measured, unreachable
	}
	merged := mergeVPNGateLatencies(nodes, m)
	if merged[1].LatencyMS != 42 {
		t.Errorf("merged US latency = %d, want 42", merged[1].LatencyMS)
	}
	if merged[0].LatencyMS != 0 || merged[2].LatencyMS != 0 {
		t.Errorf("unmeasured/unreachable nodes must keep LatencyMS 0, got %d/%d",
			merged[0].LatencyMS, merged[2].LatencyMS)
	}
	if merged[0].PingMS != 111 || merged[1].PingMS != 222 {
		t.Errorf("merge must not touch API ping, got %d/%d", merged[0].PingMS, merged[1].PingMS)
	}
	if nodes[1].LatencyMS != 0 {
		t.Error("merge must not mutate the input slice")
	}

	rs := []vpnGateLatencyResult{
		{ID: "b", MS: 90, OK: true},
		{ID: "a", OK: false},
		{ID: "c", MS: 30, OK: true},
	}
	sortVPNGateLatencyResults(rs)
	if rs[0].ID != "c" || rs[1].ID != "b" || rs[2].ID != "a" {
		t.Errorf("sorted results = %+v, want c,b,a", rs)
	}

	jp := filterVPNGateByRegion(nodes, "jp")
	if len(jp) != 1 || jp[0].CountryShort != "JP" {
		t.Errorf("region filter = %+v, want the JP node only", jp)
	}
	if got := filterVPNGateByRegion(nodes, ""); len(got) != 3 {
		t.Errorf("empty filter returned %d nodes, want 3", len(got))
	}
}

// TestVPNGateLatencyStorageRoundTrip writes the latency memory into a temp
// app dir and reads it back.
func TestVPNGateLatencyStorageRoundTrip(t *testing.T) {
	t.Setenv("WARP_CLIENT_HOME", t.TempDir())
	saveVPNGateLatencies(map[string]vpnGateLatencyEntry{
		"jp-1.1.1.1-443": {MS: 55, At: time.Unix(1700000000, 0)},
		"us-2.2.2.2-443": {MS: 0, At: time.Unix(1700000001, 0)},
	})
	got := loadVPNGateLatencies()
	if len(got) != 2 || got["jp-1.1.1.1-443"].MS != 55 {
		t.Fatalf("latencies = %+v, want both entries with JP at 55ms", got)
	}
	if _, ok := got["us-2.2.2.2-443"]; !ok {
		t.Error("an unreachable (MS 0) entry must survive the round trip")
	}
}

// TestPsiphonLatencyStorageRoundTrip does the same for the per-region
// Psiphon results, including best-region selection.
func TestPsiphonLatencyStorageRoundTrip(t *testing.T) {
	t.Setenv("WARP_CLIENT_HOME", t.TempDir())
	savePsiphonLatency(psiphonLatencyResult{Region: "JP", TunnelMS: 3000, RTTMS: 120, EgressIP: "1.2.3.4", At: time.Unix(1700000000, 0)})
	savePsiphonLatency(psiphonLatencyResult{Region: "US", TunnelMS: 5000, RTTMS: 80, At: time.Unix(1700000001, 0)})
	savePsiphonLatency(psiphonLatencyResult{Region: "DE", Err: "timeout", At: time.Unix(1700000002, 0)})

	got := loadPsiphonLatencies()
	if len(got) != 3 || got["JP"].EgressIP != "1.2.3.4" || got["DE"].Err != "timeout" {
		t.Fatalf("psiphon latencies = %+v, want JP/US/DE with fields intact", got)
	}
	if best := bestPsiphonRegion(got); best != "US" {
		t.Errorf("best region = %q, want US (lowest RTT)", best)
	}
	// Re-saving a region replaces, never duplicates.
	savePsiphonLatency(psiphonLatencyResult{Region: "US", RTTMS: 200, At: time.Unix(1700000003, 0)})
	got = loadPsiphonLatencies()
	if len(got) != 3 || got["US"].RTTMS != 200 {
		t.Errorf("after replace: %+v, want US at 200ms and still 3 regions", got)
	}

	rs := []psiphonLatencyResult{got["JP"], got["US"], got["DE"]}
	sortPsiphonLatencyResults(rs)
	if rs[0].Region != "JP" || rs[2].Region != "DE" {
		t.Errorf("sorted = %+v, want JP(120) US(200) DE(err)", rs)
	}
}

// TestResolvePsiphonClientConfigFor checks the three config sources against
// real files in a temp core dir.
func TestResolvePsiphonClientConfigFor(t *testing.T) {
	t.Setenv("PSIPHON_CONFIG", "")
	dir := t.TempDir()
	coreFile := filepath.Join(dir, "client.config")
	if err := os.WriteFile(coreFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(dir, "my.config")
	if err := os.WriteFile(custom, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := resolvePsiphonClientConfigFor(dir, "core", ""); err != nil || got != coreFile {
		t.Errorf("core source = %q, %v; want %q", got, err, coreFile)
	}
	if got, err := resolvePsiphonClientConfigFor(dir, "custom", custom); err != nil || got != custom {
		t.Errorf("custom source = %q, %v; want %q", got, err, custom)
	}
	if _, err := resolvePsiphonClientConfigFor(dir, "custom", custom+".missing"); err == nil {
		t.Error("custom source with a missing file must error, not fall back")
	}
	if _, err := resolvePsiphonClientConfigFor(dir, "custom", ""); err == nil {
		t.Error("custom source with no path must error")
	}
	if got, err := resolvePsiphonClientConfigFor(dir, "auto", ""); err != nil || got != coreFile {
		t.Errorf("auto source = %q, %v; want the core dir file", got, err)
	}
}

// TestExitTextRoundTrips checks the editor texts: format then parse returns
// the same values, and malformed edits are rejected with an error.
func TestExitTextRoundTrips(t *testing.T) {
	srcs := []exitSource{
		{Name: "official", URL: "https://www.vpngate.net/api/iphone/", Enabled: true},
		{Name: "mirror", URL: "https://mirror.example/api", Enabled: false},
	}
	parsed, err := parseExitSourcesText(exitSourcesText(srcs))
	if err != nil {
		t.Fatalf("parse sources: %v", err)
	}
	if len(parsed) != 2 || parsed[0].URL != srcs[0].URL || !parsed[0].Enabled || parsed[1].Enabled {
		t.Errorf("sources round trip = %+v, want %+v", parsed, srcs)
	}
	if _, err := parseExitSourcesText("not a url"); err == nil {
		t.Error("a non-URL source must be rejected")
	}
	if got, err := parseExitSourcesText(""); err != nil || len(got) != 0 {
		t.Errorf("empty sources = %+v, %v; want none, nil", got, err)
	}

	cfg := vpnGateExitSettings{CacheTTLMinutes: 90, FetchTimeoutSeconds: 9, MaxNodes: 120, RegionFilter: "JP", FailCooldownMinutes: 15}
	text := vpnGatePolicyText(cfg, []string{"direct", "warp", "cache"})
	back, err := parseVPNGatePolicyText(text)
	if err != nil {
		t.Fatalf("parse vpn policy: %v", err)
	}
	if back.CacheTTLMinutes != 90 || back.FetchTimeoutSeconds != 9 || back.MaxNodes != 120 ||
		back.RegionFilter != "JP" || back.FailCooldownMinutes != 15 || len(back.FetchOrder) != 3 {
		t.Errorf("vpn policy round trip = %+v (from %q)", back, text)
	}
	if _, err := parseVPNGatePolicyText("ttl=abc"); err == nil {
		t.Error("a non-integer ttl must be rejected")
	}
	if _, err := parseVPNGatePolicyText("bogus=1"); err == nil {
		t.Error("an unknown policy key must be rejected")
	}

	if src, path, err := parsePsiphonSourceText("custom:C:\\cfg\\client.config"); err != nil || src != "custom" || path != `C:\cfg\client.config` {
		t.Errorf("custom source = %q %q %v", src, path, err)
	}
	if src, _, err := parsePsiphonSourceText(`D:\x\client.config`); err != nil || src != "custom" {
		t.Errorf("bare path = %q %v, want custom", src, err)
	}
	if src, _, err := parsePsiphonSourceText("embedded"); err != nil || src != "core" {
		t.Errorf("embedded = %q %v, want core", src, err)
	}
	if _, _, err := parsePsiphonSourceText("whatever"); err == nil {
		t.Error("an unknown psiphon source must be rejected")
	}

	ptext := psiphonPolicyText(psiphonExitSettings{RegionPolicy: "best", TunnelTimeoutSeconds: 30, MaxRestarts: 2}, "JP")
	patch, err := parsePsiphonPolicyText(ptext)
	if err != nil {
		t.Fatalf("parse psiphon policy: %v", err)
	}
	if patch.Settings.RegionPolicy != "best" || patch.Settings.TunnelTimeoutSeconds != 30 ||
		patch.Settings.MaxRestarts != 2 || !patch.HasRegion || patch.Region != "JP" {
		t.Errorf("psiphon policy round trip = %+v (from %q)", patch, ptext)
	}
}
