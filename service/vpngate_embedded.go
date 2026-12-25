package service

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	minivpnconfig "github.com/ooni/minivpn/pkg/config"
	minivpntunnel "github.com/ooni/minivpn/pkg/tunnel"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"os/exec"
)

const embeddedVPNGateNICID = tcpip.NICID(1)

var (
	embeddedVPNGateMu      sync.RWMutex
	embeddedVPNGateDialers = map[string]func(ctx context.Context, network, addr string) (net.Conn, error){}
	embeddedVPNGateClosers = map[string]func(){}
	embeddedVPNGateSeq     atomic.Uint64
)

type capturingMiniVPNLogger struct {
	mu          sync.Mutex
	lastWarn    string
	cancelFatal context.CancelFunc
}

func (l *capturingMiniVPNLogger) record(msg string) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return
	}
	lower := strings.ToLower(trimmed)
	l.mu.Lock()
	// Do not overwrite an earlier root-cause warning with a generic cancel notice.
	if l.lastWarn == "" || !strings.Contains(lower, "context canceled") {
		l.lastWarn = trimmed
	}
	cancelFn := l.cancelFatal
	l.mu.Unlock()
	if cancelFn != nil && (strings.Contains(lower, "handshake failure") ||
		strings.Contains(lower, "bad keypair") ||
		strings.Contains(lower, "bad ca") ||
		strings.Contains(lower, "bad auth") ||
		strings.Contains(lower, "unsupported cipher")) {
		cancelFn()
	}
}

func (l *capturingMiniVPNLogger) LastWarning() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastWarn
}

func (l *capturingMiniVPNLogger) Debug(string)                     {}
func (l *capturingMiniVPNLogger) Debugf(string, ...interface{})    {}
func (l *capturingMiniVPNLogger) Info(string)                      {}
func (l *capturingMiniVPNLogger) Infof(string, ...interface{})     {}
func (l *capturingMiniVPNLogger) Warn(s string)                    { l.record(s) }
func (l *capturingMiniVPNLogger) Warnf(f string, a ...interface{}) { l.record(fmt.Sprintf(f, a...)) }

// RegisterEmbeddedVPNGateDialer binds a synthetic vpngate:// URI to an in-memory dialer.
func RegisterEmbeddedVPNGateDialer(proxyURL string, dialFn func(ctx context.Context, network, addr string) (net.Conn, error)) {
	embeddedVPNGateMu.Lock()
	embeddedVPNGateDialers[proxyURL] = dialFn
	embeddedVPNGateMu.Unlock()
}

// GetEmbeddedVPNGateDialer retrieves the live in-memory dialer for a vpngate:// URI.
func GetEmbeddedVPNGateDialer(proxyURL string) (func(ctx context.Context, network, addr string) (net.Conn, error), bool) {
	embeddedVPNGateMu.RLock()
	fn, ok := embeddedVPNGateDialers[proxyURL]
	embeddedVPNGateMu.RUnlock()
	return fn, ok
}

// UnregisterEmbeddedVPNGateDialer detaches a synthetic vpngate:// URI.
func UnregisterEmbeddedVPNGateDialer(proxyURL string) {
	if proxyURL == "" {
		return
	}
	embeddedVPNGateMu.Lock()
	delete(embeddedVPNGateDialers, proxyURL)
	embeddedVPNGateMu.Unlock()
}

// ParseVPNGateOVPNOptions parses a raw VPNGate .ovpn text blob directly in memory
// without touching disk or requiring any external OpenVPN binary.
func ParseVPNGateOVPNOptions(ovpnText string) (*minivpnconfig.OpenVPNOptions, error) {
	opts := &minivpnconfig.OpenVPNOptions{
		Proto:  minivpnconfig.ProtoTCP,
		Cipher: "AES-128-CBC",
		Auth:   "SHA1",
		// Leave Compress empty unless the .ovpn explicitly enables comp-lzo/compress;
		// minivpn's CompressionEmpty ("empty") emits ",compress" which breaks SoftEther VPNGate servers.
		Compress: "",
	}

	var blockTag string
	var blockBuf strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(ovpnText))
	scanner.Buffer(make([]byte, 0, 16*1024), 2*1024*1024)

	for scanner.Scan() {
		rawLine := strings.TrimRight(scanner.Text(), "\r\n")
		trimmed := strings.TrimSpace(rawLine)
		if blockTag != "" {
			if strings.EqualFold(trimmed, "</"+blockTag+">") {
				data := []byte(strings.TrimSpace(blockBuf.String()) + "\n")
				switch blockTag {
				case "ca":
					opts.CA = data
				case "cert":
					opts.Cert = data
				case "key":
					opts.Key = data
				}
				blockTag = ""
				blockBuf.Reset()
				continue
			}
			blockBuf.WriteString(rawLine)
			blockBuf.WriteByte('\n')
			continue
		}

		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		lower := strings.ToLower(trimmed)
		switch lower {
		case "<ca>":
			blockTag = "ca"
			blockBuf.Reset()
			continue
		case "<cert>":
			blockTag = "cert"
			blockBuf.Reset()
			continue
		case "<key>":
			blockTag = "key"
			blockBuf.Reset()
			continue
		}

		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "remote":
			if len(fields) >= 3 && opts.Remote == "" {
				opts.Remote = fields[1]
				opts.Port = fields[2]
			} else if len(fields) == 2 && opts.Remote == "" {
				opts.Remote = fields[1]
				if opts.Port == "" {
					opts.Port = "1194"
				}
			}
		case "port":
			if len(fields) >= 2 && opts.Port == "" {
				opts.Port = fields[1]
			}
		case "proto":
			if len(fields) >= 2 {
				p := strings.ToLower(fields[1])
				if strings.HasPrefix(p, "udp") {
					opts.Proto = minivpnconfig.ProtoUDP
				} else {
					opts.Proto = minivpnconfig.ProtoTCP
				}
			}
		case "cipher", "data-ciphers":
			if len(fields) >= 2 {
				first := strings.Split(fields[1], ":")[0]
				if isMiniVPNSupportedCipher(first) {
					opts.Cipher = strings.ToUpper(first)
				}
			}
		case "auth":
			if len(fields) >= 2 {
				a := strings.ToUpper(fields[1])
				if isMiniVPNSupportedAuth(a) {
					opts.Auth = a
				}
			}
		case "comp-lzo":
			if len(fields) >= 2 && strings.EqualFold(fields[1], "no") {
				opts.Compress = minivpnconfig.CompressionLZONo
			} else {
				opts.Compress = minivpnconfig.CompressionStub
			}
		case "compress":
			if len(fields) >= 2 && strings.Contains(strings.ToLower(fields[1]), "stub") {
				opts.Compress = minivpnconfig.CompressionStub
			}
		}
	}

	if opts.Remote == "" || opts.Port == "" {
		return nil, errors.New("ovpn config missing remote host or port")
	}
	if len(opts.CA) == 0 {
		return nil, errors.New("ovpn config missing inline <ca> block")
	}
	return opts, nil
}

func isMiniVPNSupportedCipher(c string) bool {
	upper := strings.ToUpper(strings.TrimSpace(c))
	for _, s := range minivpnconfig.SupportedCiphers {
		if s == upper {
			return true
		}
	}
	return false
}

func isMiniVPNSupportedAuth(a string) bool {
	upper := strings.ToUpper(strings.TrimSpace(a))
	for _, s := range minivpnconfig.SupportedAuth {
		if s == upper {
			return true
		}
	}
	return false
}

// EmbeddedVPNGateTunnel runs a pure-Go OpenVPN session coupled to an in-memory
// gVisor userspace TCP/IP stack: zero TUN devices, zero root, zero host ports.
type EmbeddedVPNGateTunnel struct {
	tun       *minivpntunnel.TUN
	netstack  *stack.Stack
	endpoint  *channel.Endpoint
	cancel    context.CancelFunc
	closeOnce sync.Once
	dnsMu     sync.Mutex
	dnsCache  map[string][4]byte
}

func StartEmbeddedVPNGateTunnel(parentCtx context.Context, ovpnText string) (*EmbeddedVPNGateTunnel, error) {
	opts, err := ParseVPNGateOVPNOptions(ovpnText)
	if err != nil {
		return nil, err
	}

	targetAddr := net.JoinHostPort(opts.Remote, opts.Port)
	if opts.Proto == minivpnconfig.ProtoTCP {
		// The public VPNGate feed publishes nodes from all over the world; a
		// 3.5s probe used to reject healthy but distant relays (and any node
		// behind a slow link) as unreachable. Allow a little more slack so the
		// slot launcher keeps the node instead of needlessly rotating again.
		probeCtx, probeCancel := context.WithTimeout(parentCtx, 4*time.Second)
		probeDialer := &net.Dialer{Timeout: 4 * time.Second}
		probeConn, probeErr := probeDialer.DialContext(probeCtx, "tcp", targetAddr)
		probeCancel()
		if probeErr != nil {
			return nil, fmt.Errorf("embedded openvpn unreachable (%s): %w", targetAddr, probeErr)
		}
		_ = probeConn.Close()
	}

	dialCtx, dialCancel := context.WithTimeout(parentCtx, 14*time.Second)
	defer dialCancel()

	captureLog := &capturingMiniVPNLogger{cancelFatal: dialCancel}
	vpnCfg := minivpnconfig.NewConfig(
		minivpnconfig.WithOpenVPNOptions(opts),
		minivpnconfig.WithLogger(captureLog),
	)

	underlyingDialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 20 * time.Second,
	}
	tun, err := minivpntunnel.Start(dialCtx, underlyingDialer, vpnCfg)
	if err != nil {
		if warn := captureLog.LastWarning(); warn != "" {
			return nil, fmt.Errorf("embedded openvpn handshake failed (%s:%s): %s (%w)", opts.Remote, opts.Port, warn, err)
		}
		return nil, fmt.Errorf("embedded openvpn handshake failed (%s:%s): %w", opts.Remote, opts.Port, err)
	}

	localIPStr := ""
	if tun.LocalAddr() != nil {
		localIPStr = strings.TrimSpace(tun.LocalAddr().String())
	}
	localAddr, parseErr := netip.ParseAddr(localIPStr)
	if parseErr != nil || !localAddr.Is4() {
		localAddr = netip.MustParseAddr("10.211.1.2")
	}

	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	ep := channel.New(512, 1400, "")
	if tcpipErr := s.CreateNIC(embeddedVPNGateNICID, ep); tcpipErr != nil {
		_ = tun.Close()
		s.Close()
		return nil, fmt.Errorf("gvisor create NIC failed: %v", tcpipErr)
	}

	ip4Bytes := localAddr.As4()
	protoAddr := tcpip.ProtocolAddress{
		Protocol:          ipv4.ProtocolNumber,
		AddressWithPrefix: tcpip.AddrFrom4(ip4Bytes).WithPrefix(),
	}
	if tcpipErr := s.AddProtocolAddress(embeddedVPNGateNICID, protoAddr, stack.AddressProperties{}); tcpipErr != nil {
		_ = tun.Close()
		s.Close()
		return nil, fmt.Errorf("gvisor add address failed: %v", tcpipErr)
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         embeddedVPNGateNICID,
		},
	})

	runCtx, cancel := context.WithCancel(parentCtx)
	t := &EmbeddedVPNGateTunnel{
		tun:      tun,
		netstack: s,
		endpoint: ep,
		cancel:   cancel,
		dnsCache: map[string][4]byte{},
	}

	// Pump 1: VPN TUN -> gVisor netstack
	go func() {
		buf := make([]byte, 65536)
		for {
			n, rErr := tun.Read(buf)
			if rErr != nil {
				t.Close()
				return
			}
			if n <= 0 {
				continue
			}
			// Only inject IPv4 packets (version nibble == 4)
			if buf[0]>>4 != 4 {
				continue
			}
			pktBytes := make([]byte, n)
			copy(pktBytes, buf[:n])
			pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
				Payload: buffer.MakeWithData(pktBytes),
			})
			ep.InjectInbound(header.IPv4ProtocolNumber, pkt)
			pkt.DecRef()
		}
	}()

	// Pump 2: gVisor netstack -> VPN TUN
	go func() {
		for {
			pkt := ep.ReadContext(runCtx)
			if pkt == nil {
				return
			}
			view := pkt.ToView()
			raw := view.AsSlice()
			_, wErr := tun.Write(raw)
			view.Release()
			pkt.DecRef()
			if wErr != nil {
				t.Close()
				return
			}
		}
	}()

	return t, nil
}

func (t *EmbeddedVPNGateTunnel) Close() {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		if t.cancel != nil {
			t.cancel()
		}
		if t.endpoint != nil {
			t.endpoint.Close()
		}
		if t.tun != nil {
			_ = t.tun.Close()
		}
		if t.netstack != nil {
			t.netstack.Close()
		}
	})
}

func (t *EmbeddedVPNGateTunnel) resolveIPv4(ctx context.Context, host string) ([4]byte, error) {
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return [4]byte{ip4[0], ip4[1], ip4[2], ip4[3]}, nil
		}
	}
	if t.dnsCache != nil {
		t.dnsMu.Lock()
		cached, ok := t.dnsCache[host]
		t.dnsMu.Unlock()
		if ok {
			return cached, nil
		}
	}
	// Resolve through the host resolver first. Most VPNGate relays block or
	// throttle port 53, and the old order (1.1.1.1 then 8.8.8.8 over the
	// tunnel, 3s each) added up to 6s to every new host, which made healthy
	// slots fail their first traffic probe. Fall back to in-tunnel DNS only
	// when the host resolver has no answer.
	if ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host); err == nil && len(ips) > 0 {
		if ip4 := ips[0].To4(); ip4 != nil {
			out := [4]byte{ip4[0], ip4[1], ip4[2], ip4[3]}
			if t.dnsCache != nil {
				t.dnsMu.Lock()
				t.dnsCache[host] = out
				t.dnsMu.Unlock()
			}
			return out, nil
		}
	}
	if ip4, err := t.lookupAOverTunnel(ctx, host, [4]byte{1, 1, 1, 1}); err == nil {
		return ip4, nil
	}
	if ip4, err := t.lookupAOverTunnel(ctx, host, [4]byte{8, 8, 8, 8}); err == nil {
		return ip4, nil
	}
	return [4]byte{}, fmt.Errorf("no IPv4 address for %s", host)
}

func (t *EmbeddedVPNGateTunnel) lookupAOverTunnel(ctx context.Context, host string, dnsServer [4]byte) ([4]byte, error) {
	conn, err := gonet.DialUDP(t.netstack, nil, &tcpip.FullAddress{
		NIC:  embeddedVPNGateNICID,
		Addr: tcpip.AddrFrom4(dnsServer),
		Port: 53,
	}, ipv4.ProtocolNumber)
	if err != nil {
		return [4]byte{}, err
	}
	defer conn.Close()

	deadline := time.Now().Add(1500 * time.Millisecond)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)

	query := buildSimpleDNSAQuery(host)
	if _, err := conn.Write(query); err != nil {
		return [4]byte{}, err
	}
	resp := make([]byte, 512)
	n, err := conn.Read(resp)
	if err != nil || n < 12 {
		return [4]byte{}, errors.New("dns read failed")
	}
	return parseSimpleDNSAResponse(resp[:n])
}

func buildSimpleDNSAQuery(host string) []byte {
	var msg []byte
	msg = append(msg, 0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00)
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 {
			continue
		}
		msg = append(msg, byte(len(label)))
		msg = append(msg, label...)
	}
	msg = append(msg, 0x00, 0x00, 0x01, 0x00, 0x01) // QTYPE=A, QCLASS=IN
	return msg
}

func parseSimpleDNSAResponse(pkt []byte) ([4]byte, error) {
	if len(pkt) < 12 {
		return [4]byte{}, errors.New("short dns packet")
	}
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	if anCount == 0 {
		return [4]byte{}, errors.New("no dns answers")
	}
	pos := 12
	skipName := func() bool {
		for pos < len(pkt) {
			l := int(pkt[pos])
			if l == 0 {
				pos++
				return true
			}
			if l&0xC0 == 0xC0 {
				pos += 2
				return pos <= len(pkt)
			}
			pos += 1 + l
		}
		return false
	}
	for i := 0; i < qdCount; i++ {
		if !skipName() || pos+4 > len(pkt) {
			return [4]byte{}, errors.New("malformed question")
		}
		pos += 4
	}
	for i := 0; i < anCount; i++ {
		if !skipName() || pos+10 > len(pkt) {
			break
		}
		rrType := binary.BigEndian.Uint16(pkt[pos : pos+2])
		rdLen := int(binary.BigEndian.Uint16(pkt[pos+8 : pos+10]))
		pos += 10
		if pos+rdLen > len(pkt) {
			break
		}
		if rrType == 1 && rdLen == 4 {
			return [4]byte{pkt[pos], pkt[pos+1], pkt[pos+2], pkt[pos+3]}, nil
		}
		pos += rdLen
	}
	return [4]byte{}, errors.New("no A record found")
}

// DialContext opens a TCP stream directly through the pure-Go OpenVPN + gVisor stack.
func (t *EmbeddedVPNGateTunnel) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid target port %q", portStr)
	}
	ip4, err := t.resolveIPv4(ctx, host)
	if err != nil {
		return nil, err
	}
	fullAddr := tcpip.FullAddress{
		NIC:  embeddedVPNGateNICID,
		Addr: tcpip.AddrFrom4(ip4),
		Port: uint16(port),
	}
	// A VPNGate relay can be intercontinental: the userspace OpenVPN stack
	// adds noticeable latency to the first TCP stream on a fresh tunnel, so a
	// 6-second dial budget kept every distant relay permanently "connected but
	// unusable". The caller's context still bounds the overall attempt.
	dialCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return gonet.DialContextTCP(dialCtx, t.netstack, fullAddr, ipv4.ProtocolNumber)
}

// CloseEmbeddedVPNGateSlot closes and unregisters an in-process VPNGate tunnel by proxyURL.
func CloseEmbeddedVPNGateSlot(proxyURL string) {
	if proxyURL == "" {
		return
	}
	embeddedVPNGateMu.Lock()
	closer := embeddedVPNGateClosers[proxyURL]
	delete(embeddedVPNGateClosers, proxyURL)
	delete(embeddedVPNGateDialers, proxyURL)
	embeddedVPNGateMu.Unlock()
	if closer != nil {
		closer()
	}
}

// launchEmbeddedVPNGateSlotCompat matches vpngateSlotLauncher and boots an in-process
// pure-Go OpenVPN + gVisor tunnel with zero external binaries and zero extra host ports.
func launchEmbeddedVPNGateSlotCompat(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
	tun, err := StartEmbeddedVPNGateTunnel(ctx, srv.OVPNConfig)
	if err != nil {
		return "", 0, nil, err
	}
	gen := embeddedVPNGateSeq.Add(1)
	proxyURL := fmt.Sprintf("vpngate://slot-%d-%d", slotIdx, gen)
	closeFn := func() {
		InvalidateProxyClient(proxyURL)
		tun.Close()
	}
	embeddedVPNGateMu.Lock()
	embeddedVPNGateDialers[proxyURL] = tun.DialContext
	embeddedVPNGateClosers[proxyURL] = closeFn
	embeddedVPNGateMu.Unlock()
	return proxyURL, 0, nil, nil
}
