package main

import (
	"fmt"
	"strings"
)

// ---------------------------------------------------------------------------
// Standalone ("simple") proxies and exit selection for the Mode page's two
// new modules, 简单代理出口 and 机场出口.
//
// Both modules are management views over the ONE existing subscription
// data plane — there is no second tunnel stack:
//
//   - A simple proxy is a ProxySpec of type http or socks5 flagged
//     ProxySpec.Simple, stored in Settings.CustomProxies alongside the
//     subscription nodes (SubID empty: no subscription owns it).
//   - An airport node is an ordinary subscription node: a ProxySpec whose
//     SubID names its SubSource.
//
// Selecting an exit in either module is exactly the selection the WARP /
// 订阅 view already makes (pickSubscriptionProxy): ConnMode becomes
// "subscription", ActiveProxy names the node, SubAutoSelect is cleared,
// and settings.apply + runConnectSubscription carry it from there. The
// stacked Psiphon / VPNGate exits keep their own switches and mutual
// exclusion in normalize; ConnMode is the base selector, unchanged.
// ---------------------------------------------------------------------------

// proxyFieldInt reads a numeric proxy field (port) across the shapes it
// can take after a settings.json round trip (float64) or a fresh parse
// (int / string).
func proxyFieldInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		var out int
		if _, err := fmt.Sscanf(strings.TrimSpace(n), "%d", &out); err == nil {
			return out
		}
	}
	return 0
}

// proxyEndpoint renders a proxy's "server:port" for list display.
func proxyEndpoint(p ProxySpec) string {
	server := fieldString(p.Fields["server"])
	port := proxyFieldInt(p.Fields["port"])
	if server == "" {
		return "—"
	}
	if port <= 0 {
		return server
	}
	return fmt.Sprintf("%s:%d", server, port)
}

// simpleProxies returns the standalone entries, in stored order.
func (s *clientSettings) simpleProxies() []ProxySpec {
	var out []ProxySpec
	for _, p := range s.CustomProxies {
		if p.Simple {
			out = append(out, p)
		}
	}
	return out
}

// airportNodes returns one subscription's nodes, in stored order.
func (s *clientSettings) airportNodes(subID string) []ProxySpec {
	var out []ProxySpec
	if subID == "" {
		return out
	}
	for _, p := range s.CustomProxies {
		if !p.Simple && p.SubID == subID {
			out = append(out, p)
		}
	}
	return out
}

// proxyByName finds any imported proxy by its (globally unique) name.
func (s *clientSettings) proxyByName(name string) *ProxySpec {
	for i := range s.CustomProxies {
		if s.CustomProxies[i].Name == name {
			return &s.CustomProxies[i]
		}
	}
	return nil
}

// selectExitNode makes one imported proxy THE exit, through the existing
// selection fields the connect pipeline reads: ConnMode "subscription",
// ActiveProxy = the node's name, manual (not auto) selection. For an
// airport node the view filter follows the selection (ActiveSub = its
// subscription) so the page the user returns to shows the chosen node.
// Returns false when the name names nothing — the caller reports it and
// nothing changes (fail-closed: a stale click never invents an exit).
func (s *clientSettings) selectExitNode(name string) bool {
	p := s.proxyByName(name)
	if p == nil {
		return false
	}
	s.ConnMode = "subscription"
	s.ActiveProxy = p.Name
	s.SubAutoSelect = false
	if p.SubID != "" {
		s.ActiveSub = p.SubID
	}
	return true
}

// replaceSimpleProxies swaps the whole standalone set for a freshly edited
// one (the editor's CRUD surface), preserving the measurements of entries
// that survive by name, and repairs ActiveProxy when the exit it named
// was deleted. A name that collides with a non-simple proxy is an error:
// mihomo proxy names are global, and silently renaming would break the
// selection other views already saved.
func (s *clientSettings) replaceSimpleProxies(fresh []ProxySpec) error {
	owned := map[string]bool{}
	for _, p := range s.CustomProxies {
		if !p.Simple {
			owned[p.Name] = true
		}
	}
	for _, p := range fresh {
		if owned[p.Name] {
			return fmt.Errorf("名称 %q 已被订阅节点占用", p.Name)
		}
	}
	old := map[string]ProxySpec{}
	for _, p := range s.CustomProxies {
		if p.Simple {
			old[p.Name] = p
		}
	}
	out := make([]ProxySpec, 0, len(s.CustomProxies)+len(fresh))
	for _, p := range s.CustomProxies {
		if !p.Simple {
			out = append(out, p)
		}
	}
	for _, p := range fresh {
		if o, ok := old[p.Name]; ok {
			p.DelayMS, p.DelayErr, p.CC = o.DelayMS, o.DelayErr, o.CC
		}
		out = append(out, p)
	}
	s.CustomProxies = out
	s.repairActiveProxy()
	return nil
}

// deleteSimpleProxy removes one standalone entry by name and repairs the
// selection. It refuses non-simple names: subscription nodes are deleted
// through their subscription, never row by row here.
func (s *clientSettings) deleteSimpleProxy(name string) bool {
	out := s.CustomProxies[:0]
	found := false
	for _, p := range s.CustomProxies {
		if p.Simple && p.Name == name {
			found = true
			continue
		}
		out = append(out, p)
	}
	if !found {
		return false
	}
	s.CustomProxies = out
	s.repairActiveProxy()
	return true
}

// repairActiveProxy keeps ActiveProxy naming a live proxy after a delete:
// a removed exit falls back to the first remaining proxy (the same repair
// deleteSubscription performs), or to "" when none remain — the connect
// then fails honestly instead of rendering a ghost outbound.
func (s *clientSettings) repairActiveProxy() {
	if s.ActiveProxy == "" {
		return
	}
	for _, p := range s.CustomProxies {
		if p.Name == s.ActiveProxy {
			return
		}
	}
	s.ActiveProxy = ""
	if len(s.CustomProxies) > 0 {
		s.ActiveProxy = s.CustomProxies[0].Name
	}
}
