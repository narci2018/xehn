package main

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/tun/netstack"
)

// ---------------------------------------------------------------------------
// WARP underlay for the exit modules' own traffic.
//
// The VPNGate API and the Psiphon network are not reachable on a direct
// connection from the user's network, and neither are direct TCP probes to
// VPN Gate relays. Everything the Psiphon / VPNGate modules FETCH or
// MEASURE therefore rides a WARP tunnel this app establishes itself — the
// same in-process netstack primitive the connect pipeline already uses
// (newTunnel + handshake + stack.tnet), never a parallel stack and never
// a silent fallback to direct. When no underlay can be established the
// caller gets an error and reports the failure honestly (fail-closed).
// ---------------------------------------------------------------------------

// underlayProtoPreference is the reliability order for a throwaway underlay
// when the user's own protocol is unavailable. It mirrors the order the
// app already trusts: AWG first because it is the protocol that survives
// DPI (the register fallback in flags.go sweeps AWG before WG for exactly
// that reason, and AWG is the shipped default protocol), then plain WG,
// then MASQUE (H3) and MASQUE-H2. The chained shapes (GOOL / MASQUE-MM)
// are not underlays: they are two tunnels rendered by mihomo, and the
// existing GUI underlay clamp already maps them back to AWG.
var underlayProtoPreference = []string{protoAWG, protoWG, protoMASQUE, protoMASQUEH2}

// underlayProtoOrder resolves the protocols a throwaway underlay may try,
// most trusted first: the user's selected protocol first when it is a
// single-hop underlay shape, then the shipped preference order. A chained
// or unknown selection contributes nothing and the preference order rules.
func underlayProtoOrder(preferred string) []string {
	preferred = strings.ToLower(strings.TrimSpace(preferred))
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if !protoChained(preferred) {
		for _, p := range underlayProtoPreference {
			if p == preferred {
				add(p)
			}
		}
	}
	for _, p := range underlayProtoPreference {
		add(p)
	}
	return out
}

// underlayAttempt is one protocol plus the cached scan endpoints it may
// handshake with. Callers build the list from underlayProtoOrder and their
// per-protocol scan caches; an attempt with no endpoints is skipped.
type underlayAttempt struct {
	Run     protoRun
	Results []cachedEndpoint
}

// vpnLatencyRoute decides how the VPNGate module's batch latency test may
// reach the relays: through the live session's core when one is up (its
// mixed port already exits via the session's tunnel), otherwise through a
// throwaway underlay built for the test. There is no third route: direct
// is not an option on the user's network.
func vpnLatencyRoute(connected bool, mixedPort int) string {
	if connected && mixedPort > 0 {
		return "session"
	}
	return "underlay"
}

// withUnderlayStack establishes a throwaway WARP netstack from the first
// attempt (in underlayProtoOrder) whose handshake succeeds, runs fn with
// the stack, and closes the tunnel. Endpoint preference inside an attempt
// follows orderVPNGateEndpoints (user pin, then the last endpoint that
// carried a fetch, then scan order), capped at three handshakes per
// protocol — the same budget fetchVPNGateNodesViaWARP uses. Every attempt
// failing is an error, never a reason to dial direct.
func withUnderlayStack(ctx context.Context, attempts []underlayAttempt, prefer string, fn func(stack *ipStack) error) error {
	var lastErr error
	for _, att := range attempts {
		if len(att.Results) == 0 {
			continue
		}
		t, err := newTunnel(att.Run)
		if err != nil {
			lastErr = err
			continue
		}
		used := false
		tried := 0
		for _, ce := range orderVPNGateEndpoints(att.Results, prefer) {
			if !ce.Working || ce.Endpoint == "" {
				continue
			}
			if tried >= 3 {
				break
			}
			tried++
			hctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			ok := t.handshake(hctx, ce.Endpoint, 6*time.Second)
			cancel()
			if !ok {
				lastErr = fmt.Errorf("endpoint %s handshake failed", ce.Endpoint)
				continue
			}
			stack := t.stack()
			if stack == nil || stack.tnet == nil {
				lastErr = fmt.Errorf("tunnel has no netstack")
				continue
			}
			saveVPNGateUnderlay(ce.Endpoint)
			used = true
			err = fn(stack)
			break
		}
		t.Close()
		if used {
			return err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("没有可用的 WARP 底座端点")
	}
	return lastErr
}

// withUnderlayTunnel is withUnderlayStack with the stack's TCP dialer,
// which is what the VPNGate fetch and latency paths consume.
func withUnderlayTunnel(ctx context.Context, attempts []underlayAttempt, prefer string, fn func(dial func(context.Context, string) (net.Conn, error)) error) error {
	return withUnderlayStack(ctx, attempts, prefer, func(stack *ipStack) error {
		return fn(func(c context.Context, addr string) (net.Conn, error) {
			return stack.tnet.DialContext(c, "tcp", addr)
		})
	})
}

// withUnderlaySOCKS runs fn with the loopback address of a SOCKS5 relay
// whose connections exit through the underlay netstack. It exists for the
// Psiphon sidecar: the connect pipeline points the sidecar's Upstream at
// the running core's underlay SOCKS inbound, and a probe has no running
// core, so the relay gives the throwaway netstack the same shape — a
// localhost SOCKS5 endpoint backed by a WARP tunnel this app built. The
// per-connection handler is the socks command's own serveSOCKS, so name
// resolution also happens inside the tunnel, never on the host.
func withUnderlaySOCKS(ctx context.Context, attempts []underlayAttempt, prefer string, fn func(socksAddr string) error) error {
	return withUnderlayStack(ctx, attempts, prefer, func(stack *ipStack) error {
		relay, err := startSOCKSRelay(ctx, stack.tnet)
		if err != nil {
			return err
		}
		defer relay.Close()
		return fn(relay.Addr())
	})
}

// socksRelay is a loopback SOCKS5 listener delegating every connection to
// serveSOCKS (socks.go) over the underlay netstack.
type socksRelay struct {
	ln   net.Listener
	ctx  context.Context
	tnet *netstack.Net
	wg   sync.WaitGroup
}

func startSOCKSRelay(ctx context.Context, tnet *netstack.Net) (*socksRelay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &socksRelay{ln: ln, ctx: ctx, tnet: tnet}
	go r.serve()
	return r, nil
}

// Addr is the "127.0.0.1:port" the sidecar's socks5:// upstream wants.
func (r *socksRelay) Addr() string { return r.ln.Addr().String() }

func (r *socksRelay) Close() {
	_ = r.ln.Close()
	r.wg.Wait()
}

func (r *socksRelay) serve() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return
		}
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			serveSOCKS(r.ctx, c, r.tnet)
		}()
	}
}
