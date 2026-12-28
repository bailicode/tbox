package netops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

const (
	KindPhysical = "physical"
	KindProxyTun = "proxy-tun"
	KindVirtual  = "virtual"
	KindLoopback = "loopback"
)

var (
	prefixFakeIP   = netip.MustParsePrefix("198.18.0.0/15")
	prefixCGNAT    = netip.MustParsePrefix("100.64.0.0/10")
	prefixDocV4A   = netip.MustParsePrefix("192.0.2.0/24")
	prefixDocV4B   = netip.MustParsePrefix("198.51.100.0/24")
	prefixDocV4C   = netip.MustParsePrefix("203.0.113.0/24")
	prefixDocV6    = netip.MustParsePrefix("2001:db8::/32")
	defaultPubURLs = []string{
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
		"https://icanhazip.com",
	}
)

// IPAddressEntry describes a single classified network interface address.
type IPAddressEntry struct {
	Interface string `json:"interface"`
	Kind      string `json:"kind"`
	Tag       string `json:"tag,omitempty"`
	Primary   bool   `json:"primary"`
	Family    string `json:"family"`
	IP        string `json:"ip"`
	CIDR      string `json:"cidr"`
	PrefixLen int    `json:"prefix_len"`
	MAC       string `json:"mac,omitempty"`
	MTU       int    `json:"mtu,omitempty"`
	Up        bool   `json:"up"`
}

// CIDRInfo holds calculated IPv4 or IPv6 subnet properties.
type CIDRInfo struct {
	Input       string      `json:"input"`
	CIDR        string      `json:"cidr"`
	Family      string      `json:"family"`
	Address     string      `json:"address"`
	Network     string      `json:"network"`
	PrefixLen   int         `json:"prefix_len"`
	Netmask     string      `json:"netmask,omitempty"`
	Wildcard    string      `json:"wildcard,omitempty"`
	Broadcast   string      `json:"broadcast,omitempty"`
	FirstUsable string      `json:"first_usable"`
	LastUsable  string      `json:"last_usable"`
	UsableHosts json.Number `json:"usable_hosts"`
	Scope       string      `json:"scope"`
}

// PublicIPResult represents a resolved public egress IP response.
type PublicIPResult struct {
	IP        string  `json:"ip"`
	Family    string  `json:"family"`
	Endpoint  string  `json:"endpoint"`
	LatencyMs float64 `json:"latency_ms"`
}

// NewIPCmd constructs the `saber ip` command with `pub` and `cidr` subcommands.
func NewIPCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		allFlag   bool
		v4Flag    bool
		v6Flag    bool
		shortFlag bool
	)

	cmd := &cobra.Command{
		Use:   "ip",
		Short: "Inspect local LAN interfaces, public egress IP, and CIDR subnets",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, primaryV4, primaryV6, err := collectLocalIPs(allFlag, v4Flag, v6Flag)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "failed to inspect network interfaces: %v", err)
			}

			primary := primaryV4
			if (v6Flag && !v4Flag) || primary == "" {
				if primaryV6 != "" && (v6Flag || primary == "") {
					primary = primaryV6
				}
			}
			if primary == "" && len(entries) > 0 {
				primary = entries[0].IP
			}

			out := cmd.OutOrStdout()
			if shortFlag {
				if primary == "" {
					return cli.NewExitErrorf(cli.ExitError, "no matching IP address found")
				}
				if opts.JSON {
					return cli.WriteJSON(out, struct {
						PrimaryIP string `json:"primary_ip"`
					}{PrimaryIP: primary})
				}
				_, err := fmt.Fprintln(out, primary)
				return err
			}

			if opts.JSON {
				if entries == nil {
					entries = []IPAddressEntry{}
				}
				return cli.WriteJSON(out, struct {
					PrimaryIP  string           `json:"primary_ip"`
					Interfaces []IPAddressEntry `json:"interfaces"`
				}{
					PrimaryIP:  primary,
					Interfaces: entries,
				})
			}

			if opts.Quiet {
				return nil
			}
			if len(entries) == 0 {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "No matching IP addresses found")
				return nil
			}

			tbl := cli.NewTable("INTERFACE", "KIND", "FAMILY", "CIDR", "MAC", "NOTE")
			for _, e := range entries {
				mac := e.MAC
				if mac == "" {
					mac = "-"
				}
				var notes []string
				if e.Primary {
					notes = append(notes, "primary")
				}
				if e.Tag != "" {
					notes = append(notes, e.Tag)
				}
				if !e.Up {
					notes = append(notes, "down")
				}
				noteStr := "-"
				if len(notes) > 0 {
					noteStr = strings.Join(notes, ",")
				}
				tbl.AddRow(e.Interface, e.Kind, e.Family, e.CIDR, mac, noteStr)
			}
			return tbl.Render(out)
		},
	}

	f := cmd.Flags()
	f.BoolVarP(&allFlag, "all", "a", false, "Include loopback, link-local, and inactive interfaces")
	f.BoolVarP(&v4Flag, "v4", "4", false, "Show IPv4 addresses only")
	f.BoolVarP(&v6Flag, "v6", "6", false, "Show IPv6 addresses only")
	f.BoolVarP(&shortFlag, "short", "s", false, "Print only the primary LAN IP address")

	cmd.AddCommand(newIPPubCmd(opts))
	cmd.AddCommand(newIPCIDRCmd(opts))
	return cmd
}

func newIPPubCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		timeout  time.Duration
		endpoint string
	)

	pubCmd := &cobra.Command{
		Use:   "pub",
		Short: "Query public egress IP address with multi-endpoint fallback",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if timeout <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be greater than 0")
			}

			var endpoints []string
			if strings.TrimSpace(endpoint) != "" {
				for _, part := range strings.Split(endpoint, ",") {
					u := strings.TrimSpace(part)
					if u != "" {
						endpoints = append(endpoints, u)
					}
				}
			} else {
				endpoints = defaultPubURLs
			}

			res, err := queryPublicIP(cmd.Context(), endpoints, timeout, opts, cmd.ErrOrStderr())
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "failed to resolve public IP: %v", err)
			}

			out := cmd.OutOrStdout()
			if opts.JSON {
				return cli.WriteJSON(out, res)
			}
			_, err = fmt.Fprintln(out, res.IP)
			return err
		},
	}

	f := pubCmd.Flags()
	f.DurationVarP(&timeout, "timeout", "t", 3*time.Second, "Per-endpoint HTTP timeout")
	f.StringVar(&endpoint, "endpoint", "", "Override public IP endpoint URL(s) (comma-separated)")
	return pubCmd
}

func newIPCIDRCmd(opts *cli.GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "cidr <ip/prefix>",
		Short: "Calculate IPv4 or IPv6 CIDR subnet range, masks, and usable host counts",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			info, err := calculateCIDR(args[0])
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if opts.JSON {
				return cli.WriteJSON(out, info)
			}
			if opts.Quiet {
				return nil
			}

			tbl := cli.NewTable("FIELD", "VALUE")
			tbl.AddRow("Input", info.Input)
			tbl.AddRow("Canonical CIDR", info.CIDR)
			tbl.AddRow("Family", info.Family)
			tbl.AddRow("Network", info.Network)
			if info.Broadcast != "" {
				tbl.AddRow("Broadcast", info.Broadcast)
			}
			if info.Netmask != "" {
				tbl.AddRow("Netmask", info.Netmask)
			}
			if info.Wildcard != "" {
				tbl.AddRow("Wildcard Mask", info.Wildcard)
			}
			tbl.AddRow("First Usable", info.FirstUsable)
			tbl.AddRow("Last Usable", info.LastUsable)
			tbl.AddRow("Usable Hosts", info.UsableHosts.String())
			tbl.AddRow("Scope", info.Scope)
			return tbl.Render(out)
		},
	}
}

// PrimaryPhysicalLANIPv4s returns active physical LAN IPv4 addresses sorted with primary route first.
func PrimaryPhysicalLANIPv4s() []string {
	entries, _, _, err := collectLocalIPs(false, true, false)
	if err != nil {
		return nil
	}
	var ips []string
	for _, e := range entries {
		if e.Kind == KindPhysical && e.Family == "ipv4" && e.Up {
			ips = append(ips, e.IP)
		}
	}
	if len(ips) == 0 {
		for _, e := range entries {
			if e.Family == "ipv4" && e.Up && e.Kind != KindLoopback {
				ips = append(ips, e.IP)
			}
		}
	}
	return ips
}

func collectLocalIPs(includeAll, onlyV4, onlyV6 bool) ([]IPAddressEntry, string, string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, "", "", err
	}

	routeV4 := detectOutboundRouteIP("udp4", "1.1.1.1:80")
	routeV6 := detectOutboundRouteIP("udp6", "[2606:4700:4700::1111]:80")

	var raw []IPAddressEntry
	for _, iface := range ifaces {
		up := iface.Flags&net.FlagUp != 0
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		macStr := iface.HardwareAddr.String()

		for _, a := range addrs {
			prefix, ok := netAddrToPrefix(a)
			if !ok {
				continue
			}
			addr := prefix.Addr().Unmap()
			if addr.Is4() && onlyV6 && !onlyV4 {
				continue
			}
			if addr.Is6() && onlyV4 && !onlyV6 {
				continue
			}

			kind, tag := classifyInterfaceAddress(iface.Name, iface.Flags, iface.HardwareAddr, addr)
			fam := "ipv4"
			bits := prefix.Bits()
			if addr.Is6() {
				fam = "ipv6"
			} else if prefix.Addr().Is4In6() && bits >= 96 {
				bits -= 96
			}
			cleanPrefix := netip.PrefixFrom(addr, bits)

			raw = append(raw, IPAddressEntry{
				Interface: iface.Name,
				Kind:      kind,
				Tag:       tag,
				Family:    fam,
				IP:        addr.String(),
				CIDR:      cleanPrefix.String(),
				PrefixLen: bits,
				MAC:       macStr,
				MTU:       iface.MTU,
				Up:        up,
			})
		}
	}

	primaryV4 := selectPrimaryIP(raw, "ipv4", routeV4)
	primaryV6 := selectPrimaryIP(raw, "ipv6", routeV6)

	markedV4 := false
	markedV6 := false
	for i := range raw {
		if raw[i].Family == "ipv4" && primaryV4 != "" && raw[i].IP == primaryV4 && raw[i].Up && !markedV4 {
			if primaryV4 == raw[i].IP && (raw[i].Kind == KindPhysical || !hasActiveKind(raw, "ipv4", KindPhysical)) {
				raw[i].Primary = true
				markedV4 = true
			}
		}
		if onlyV6 && !onlyV4 && raw[i].Family == "ipv6" && primaryV6 != "" && raw[i].IP == primaryV6 && raw[i].Up && !markedV6 {
			raw[i].Primary = true
			markedV6 = true
		}
	}

	var filtered []IPAddressEntry
	for _, e := range raw {
		if !includeAll {
			if !e.Up {
				continue
			}
			if e.Kind == KindLoopback {
				continue
			}
			addr, _ := netip.ParseAddr(e.IP)
			if addr.IsLinkLocalUnicast() {
				continue
			}
		}
		filtered = append(filtered, e)
	}

	// Fallback in isolated environments with only loopback interfaces
	if len(filtered) == 0 && !includeAll && len(raw) > 0 {
		filtered = append(filtered, raw...)
	}

	sortIPEntries(filtered)
	return filtered, primaryV4, primaryV6, nil
}

func hasActiveKind(entries []IPAddressEntry, family, kind string) bool {
	for _, e := range entries {
		if e.Up && e.Family == family && e.Kind == kind {
			if addr, err := netip.ParseAddr(e.IP); err == nil && !addr.IsLinkLocalUnicast() {
				return true
			}
		}
	}
	return false
}

func selectPrimaryIP(entries []IPAddressEntry, family string, routeIP netip.Addr) string {
	// 1. Prefer OS default-route IP if it belongs to an active physical interface.
	if routeIP.IsValid() {
		routeStr := routeIP.Unmap().String()
		for _, e := range entries {
			if e.Up && e.Family == family && e.Kind == KindPhysical && e.IP == routeStr {
				return e.IP
			}
		}
	}

	// 2. Best active physical non-link-local address (preferring RFC1918 LAN IPv4 / global IPv6).
	bestScore := -1
	bestIP := ""
	for _, e := range entries {
		if !e.Up || e.Family != family {
			continue
		}
		addr, err := netip.ParseAddr(e.IP)
		if err != nil {
			continue
		}
		score := scorePrimaryCandidate(e.Kind, addr, routeIP)
		if score > bestScore {
			bestScore = score
			bestIP = e.IP
		}
	}
	return bestIP
}

func scorePrimaryCandidate(kind string, addr netip.Addr, routeIP netip.Addr) int {
	if addr.IsLoopback() {
		return 1
	}
	if addr.IsLinkLocalUnicast() {
		return 5
	}
	score := 0
	switch kind {
	case KindPhysical:
		score = 100
	case KindProxyTun:
		score = 40
	case KindVirtual:
		score = 20
	default:
		score = 10
	}
	if routeIP.IsValid() && addr == routeIP.Unmap() {
		score += 15
	}
	if addr.Is4() && addr.IsPrivate() {
		score += 10
	} else if addr.IsGlobalUnicast() {
		score += 8
	}
	return score
}

func sortIPEntries(entries []IPAddressEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Primary != b.Primary {
			return a.Primary
		}
		if a.Up != b.Up {
			return a.Up
		}
		ra, rb := kindRank(a.Kind), kindRank(b.Kind)
		if ra != rb {
			return ra < rb
		}
		if a.Family != b.Family {
			return a.Family == "ipv4"
		}
		aa, _ := netip.ParseAddr(a.IP)
		ab, _ := netip.ParseAddr(b.IP)
		if aa.IsLinkLocalUnicast() != ab.IsLinkLocalUnicast() {
			return !aa.IsLinkLocalUnicast()
		}
		if a.Interface != b.Interface {
			return a.Interface < b.Interface
		}
		return a.IP < b.IP
	})
}

func kindRank(kind string) int {
	switch kind {
	case KindPhysical:
		return 0
	case KindProxyTun:
		return 1
	case KindVirtual:
		return 2
	case KindLoopback:
		return 3
	default:
		return 4
	}
}

func classifyInterfaceAddress(name string, flags net.Flags, mac net.HardwareAddr, addr netip.Addr) (string, string) {
	addr = addr.Unmap()
	if flags&net.FlagLoopback != 0 || addr.IsLoopback() {
		return KindLoopback, "loopback"
	}

	lower := strings.ToLower(strings.TrimSpace(name))

	// Check proxy/TUN IP ranges first (Fake-IP 198.18.0.0/15 and CGNAT/Tailscale 100.64.0.0/10).
	if addr.Is4() {
		if prefixFakeIP.Contains(addr) {
			if strings.Contains(lower, "mihomo") {
				return KindProxyTun, "mihomo,fake-ip"
			}
			if strings.Contains(lower, "clash") {
				return KindProxyTun, "clash,fake-ip"
			}
			return KindProxyTun, "fake-ip"
		}
		if prefixCGNAT.Contains(addr) {
			if strings.Contains(lower, "tailscale") {
				return KindProxyTun, "tailscale"
			}
			return KindProxyTun, "cgnat/tailscale"
		}
	}

	// Name-based proxy / VPN / TUN detection
	switch {
	case strings.Contains(lower, "tailscale"):
		return KindProxyTun, "tailscale"
	case strings.Contains(lower, "wireguard") || strings.Contains(lower, "wintun") || hasPrefixToken(lower, "wg"):
		return KindProxyTun, "wireguard"
	case strings.Contains(lower, "mihomo"):
		return KindProxyTun, "mihomo"
	case strings.Contains(lower, "clash") || lower == "meta" || strings.Contains(lower, "clash meta"):
		return KindProxyTun, "clash"
	case strings.Contains(lower, "sing-box") || strings.Contains(lower, "singbox") ||
		strings.Contains(lower, "surge") || strings.Contains(lower, "v2ray") ||
		strings.Contains(lower, "xray") || strings.Contains(lower, "nekobox"):
		return KindProxyTun, "proxy-tun"
	case strings.Contains(lower, "zerotier") || strings.HasPrefix(lower, "zt"):
		return KindProxyTun, "zerotier"
	case strings.HasPrefix(lower, "utun") || hasPrefixToken(lower, "tun") || hasPrefixToken(lower, "tap"):
		return KindProxyTun, "tun"
	}

	// Name-based virtual / hypervisor / container detection
	switch {
	case strings.Contains(lower, "wsl"):
		return KindVirtual, "wsl"
	case strings.Contains(lower, "hyper-v") || strings.Contains(lower, "vethernet"):
		return KindVirtual, "hyper-v"
	case strings.Contains(lower, "docker") || strings.HasPrefix(lower, "br-") ||
		strings.HasPrefix(lower, "veth") || strings.HasPrefix(lower, "podman") ||
		strings.HasPrefix(lower, "cni") || strings.HasPrefix(lower, "flannel") ||
		strings.HasPrefix(lower, "calico") || strings.HasPrefix(lower, "cilium"):
		return KindVirtual, "docker"
	case strings.Contains(lower, "vmware") || strings.Contains(lower, "vmnet"):
		return KindVirtual, "vmware"
	case strings.Contains(lower, "virtualbox") || strings.Contains(lower, "vbox"):
		return KindVirtual, "virtualbox"
	case strings.HasPrefix(lower, "virbr") || strings.Contains(lower, "multipass") ||
		strings.Contains(lower, "parallels") || strings.Contains(lower, "qemu") ||
		strings.HasPrefix(lower, "bridge"):
		return KindVirtual, "vm-bridge"
	case strings.Contains(lower, "npcap") || strings.Contains(lower, "teredo") ||
		strings.Contains(lower, "isatap") || strings.Contains(lower, "bluetooth"):
		return KindVirtual, "virtual"
	}

	// MAC OUI virtual vendor fallback
	if len(mac) >= 3 {
		oui := fmt.Sprintf("%02x:%02x:%02x", mac[0], mac[1], mac[2])
		switch oui {
		case "00:50:56", "00:0c:29", "00:05:69", "00:1c:14":
			return KindVirtual, "vmware"
		case "08:00:27", "0a:00:27":
			return KindVirtual, "virtualbox"
		case "00:15:5d":
			return KindVirtual, "hyper-v"
		case "02:42:ac":
			return KindVirtual, "docker"
		case "00:1c:42":
			return KindVirtual, "parallels"
		}
	}

	if flags&net.FlagPointToPoint != 0 {
		return KindProxyTun, "p2p"
	}

	return KindPhysical, ""
}

func hasPrefixToken(name, prefix string) bool {
	if name == prefix {
		return true
	}
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	next := name[len(prefix)]
	return (next >= '0' && next <= '9') || next == '-' || next == '_' || next == ' '
}

func netAddrToPrefix(a net.Addr) (netip.Prefix, bool) {
	switch v := a.(type) {
	case *net.IPNet:
		addr, ok := netip.AddrFromSlice(v.IP)
		if !ok {
			return netip.Prefix{}, false
		}
		ones, bits := v.Mask.Size()
		if bits == 0 {
			return netip.Prefix{}, false
		}
		if addr.Is4In6() && bits == 32 {
			addr = addr.Unmap()
		}
		return netip.PrefixFrom(addr, ones), true
	case *net.IPAddr:
		addr, ok := netip.AddrFromSlice(v.IP)
		if !ok {
			return netip.Prefix{}, false
		}
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), true
	default:
		p, err := netip.ParsePrefix(a.String())
		return p, err == nil
	}
}

func detectOutboundRouteIP(network, target string) netip.Addr {
	conn, err := net.DialTimeout(network, target, 100*time.Millisecond)
	if err != nil {
		return netip.Addr{}
	}
	defer conn.Close()
	udpAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return netip.Addr{}
	}
	addr, ok := netip.AddrFromSlice(udpAddr.IP)
	if !ok {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func queryPublicIP(ctx context.Context, endpoints []string, timeout time.Duration, opts *cli.GlobalOptions, errW io.Writer) (*PublicIPResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client := &http.Client{
		Timeout: timeout,
	}

	var errs []string
	for _, ep := range endpoints {
		start := time.Now()
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, ep, nil)
		if err != nil {
			cancel()
			errs = append(errs, fmt.Sprintf("%s: %v", ep, err))
			continue
		}
		req.Header.Set("User-Agent", "saber-cli/2.0")
		req.Header.Set("Accept", "text/plain")

		resp, err := client.Do(req)
		if err != nil {
			cancel()
			if opts != nil {
				opts.Debugf(errW, "public IP endpoint %s failed: %v", ep, err)
			}
			errs = append(errs, fmt.Sprintf("%s: %v", ep, err))
			continue
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		cancel()

		if readErr != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", ep, readErr))
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errs = append(errs, fmt.Sprintf("%s: HTTP %d", ep, resp.StatusCode))
			continue
		}

		candidate := strings.TrimSpace(string(bodyBytes))
		addr, parseErr := netip.ParseAddr(candidate)
		if parseErr != nil {
			if opts != nil {
				opts.Debugf(errW, "public IP endpoint %s returned invalid IP %q", ep, candidate)
			}
			errs = append(errs, fmt.Sprintf("%s: invalid IP payload", ep))
			continue
		}

		addr = addr.Unmap()
		fam := "ipv4"
		if addr.Is6() {
			fam = "ipv6"
		}
		return &PublicIPResult{
			IP:        addr.String(),
			Family:    fam,
			Endpoint:  ep,
			LatencyMs: float64(time.Since(start).Microseconds()) / 1000.0,
		}, nil
	}

	return nil, fmt.Errorf("all endpoints failed (%s)", strings.Join(errs, "; "))
}

func calculateCIDR(raw string) (*CIDRInfo, error) {
	trimmed := strings.TrimSpace(raw)
	p, err := netip.ParsePrefix(trimmed)
	if err != nil {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "invalid CIDR %q: %v", raw, err)
	}

	addr := p.Addr()
	if addr.Is4In6() {
		bits := p.Bits()
		if bits >= 96 {
			bits -= 96
		}
		addr = addr.Unmap()
		p = netip.PrefixFrom(addr, bits)
	}

	masked := p.Masked()
	netAddr := masked.Addr()
	bits := masked.Bits()

	if netAddr.Is4() {
		return calculateCIDRv4(trimmed, addr, masked, bits), nil
	}
	return calculateCIDRv6(trimmed, addr, masked, bits), nil
}

func calculateCIDRv4(input string, origAddr netip.Addr, masked netip.Prefix, bits int) *CIDRInfo {
	netBytes := masked.Addr().As4()
	netU32 := uint32(netBytes[0])<<24 | uint32(netBytes[1])<<16 | uint32(netBytes[2])<<8 | uint32(netBytes[3])

	var maskU32 uint32
	if bits > 0 {
		maskU32 = ^uint32(0) << (32 - bits)
	}
	wildU32 := ^maskU32
	bcastU32 := netU32 | wildU32

	var firstU32, lastU32 uint32
	usableBig := new(big.Int)

	switch {
	case bits == 32:
		firstU32 = netU32
		lastU32 = netU32
		usableBig.SetInt64(1)
	case bits == 31:
		// RFC 3021 point-to-point link
		firstU32 = netU32
		lastU32 = bcastU32
		usableBig.SetInt64(2)
	default:
		firstU32 = netU32 + 1
		lastU32 = bcastU32 - 1
		total := new(big.Int).Lsh(big.NewInt(1), uint(32-bits))
		usableBig.Sub(total, big.NewInt(2))
	}

	return &CIDRInfo{
		Input:       input,
		CIDR:        masked.String(),
		Family:      "ipv4",
		Address:     origAddr.String(),
		Network:     u32ToIPv4(netU32).String(),
		PrefixLen:   bits,
		Netmask:     u32ToIPv4(maskU32).String(),
		Wildcard:    u32ToIPv4(wildU32).String(),
		Broadcast:   u32ToIPv4(bcastU32).String(),
		FirstUsable: u32ToIPv4(firstU32).String(),
		LastUsable:  u32ToIPv4(lastU32).String(),
		UsableHosts: json.Number(usableBig.String()),
		Scope:       classifyAddressScope(origAddr),
	}
}

func calculateCIDRv6(input string, origAddr netip.Addr, masked netip.Prefix, bits int) *CIDRInfo {
	netBytes := masked.Addr().As16()
	var lastBytes [16]byte
	copy(lastBytes[:], netBytes[:])

	hostBits := 128 - bits
	for b := 0; b < hostBits; b++ {
		byteIdx := 15 - (b / 8)
		bitIdx := uint(b % 8)
		lastBytes[byteIdx] |= 1 << bitIdx
	}

	lastAddr := netip.AddrFrom16(lastBytes)
	usableBig := new(big.Int).Lsh(big.NewInt(1), uint(hostBits))

	return &CIDRInfo{
		Input:       input,
		CIDR:        masked.String(),
		Family:      "ipv6",
		Address:     origAddr.String(),
		Network:     masked.Addr().String(),
		PrefixLen:   bits,
		FirstUsable: masked.Addr().String(),
		LastUsable:  lastAddr.String(),
		UsableHosts: json.Number(usableBig.String()),
		Scope:       classifyAddressScope(origAddr),
	}
}

func u32ToIPv4(v uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{
		byte(v >> 24),
		byte(v >> 16),
		byte(v >> 8),
		byte(v),
	})
}

func classifyAddressScope(addr netip.Addr) string {
	addr = addr.Unmap()
	switch {
	case addr.IsUnspecified():
		return "unspecified"
	case addr.IsLoopback():
		return "loopback"
	case addr.IsMulticast():
		return "multicast"
	case addr.IsLinkLocalUnicast():
		return "link-local"
	case addr.Is4() && prefixCGNAT.Contains(addr):
		return "shared-address-space / CGNAT (RFC 6598)"
	case addr.Is4() && prefixFakeIP.Contains(addr):
		return "benchmark / proxy-fake-ip (RFC 2544)"
	case addr.Is4() && (prefixDocV4A.Contains(addr) || prefixDocV4B.Contains(addr) || prefixDocV4C.Contains(addr)):
		return "documentation (RFC 5737)"
	case addr.Is6() && prefixDocV6.Contains(addr):
		return "documentation (RFC 3849)"
	case addr.Is4() && addr.IsPrivate():
		return "private LAN (RFC 1918)"
	case addr.Is6() && addr.IsPrivate():
		return "unique-local / ULA (RFC 4193)"
	case addr.IsGlobalUnicast():
		return "global / public"
	default:
		return "reserved"
	}
}
