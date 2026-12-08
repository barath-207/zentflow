package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/protocol"
)

const (
	beaconMagic   = "ZENTFLOW2"
	mdnsIPv4Group = "224.0.0.251"
	mdnsPort      = 5353
)

// Status summarizes active discovery health and network diagnostics.
type Status struct {
	Running         bool     `json:"running"`
	MulticastActive bool     `json:"multicast_active"`
	BroadcastActive bool     `json:"broadcast_active"`
	MDNSActive      bool     `json:"mdns_active"`
	DiscoveryPort   int      `json:"discovery_port"`
	ServiceType     string   `json:"service_type"`
	LocalAddresses  []string `json:"local_addresses"`
	LastError       string   `json:"last_error,omitempty"`
}

// Service announces this node and discovers LAN peers via UDP multicast, subnet broadcast, and mDNS/DNS-SD.
type Service struct {
	cfg      *config.Config
	registry *devices.Registry

	mu     sync.RWMutex
	status Status
	cancel context.CancelFunc
}

// NewService creates a LAN discovery service.
func NewService(cfg *config.Config, reg *devices.Registry) *Service {
	return &Service{
		cfg:      cfg,
		registry: reg,
		status: Status{
			DiscoveryPort:  cfg.DiscoveryPort,
			ServiceType:    protocol.ServiceType,
			LocalAddresses: LocalIPv4Addresses(),
		},
	}
}

// Start begins periodic beacon announcements, UDP + mDNS listening, and stale peer pruning.
func (s *Service) Start(parentCtx context.Context) error {
	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.cancel = cancel
	s.status.Running = true
	s.status.LocalAddresses = LocalIPv4Addresses()
	s.mu.Unlock()

	go s.listenLoop(ctx)
	go s.listenMDNSLoop(ctx)
	go s.announceLoop(ctx)
	go s.pruneLoop(ctx)
	return nil
}

// Stop halts discovery background workers.
func (s *Service) Stop() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.status.Running = false
	s.mu.Unlock()
}

// GetStatus returns current discovery diagnostics.
func (s *Service) GetStatus() Status {
	s.mu.RLock()
	st := s.status
	s.mu.RUnlock()
	st.LocalAddresses = LocalIPv4Addresses()
	return st
}

// LocalIPv4Addresses enumerates active non-loopback IPv4 addresses across all interfaces.
func LocalIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var addrs []string
	seen := make(map[string]struct{})
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		ifAddrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range ifAddrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			v4 := ip.To4()
			if v4 != nil {
				str := v4.String()
				if _, ok := seen[str]; !ok {
					seen[str] = struct{}{}
					addrs = append(addrs, str)
				}
			}
		}
	}
	// Android may not expose its Wi-Fi interface through net.Interfaces.
	if nativeIP := net.ParseIP(os.Getenv("ZENTFLOW_LOCAL_IPV4")).To4(); nativeIP != nil {
		str := nativeIP.String()
		if _, ok := seen[str]; !ok {
			addrs = append(addrs, str)
		}
	}
	return addrs
}

func (s *Service) listenLoop(ctx context.Context) {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: s.cfg.DiscoveryPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		s.mu.Lock()
		s.status.LastError = fmt.Sprintf("udp listen failed: %v", err)
		s.mu.Unlock()
		return
	}
	defer conn.Close()

	s.mu.Lock()
	s.status.BroadcastActive = true
	s.mu.Unlock()

	mcastGroup := &net.UDPAddr{IP: net.ParseIP(protocol.MulticastGroup), Port: s.cfg.DiscoveryPort}
	ifaces, _ := net.Interfaces()
	joinedAny := false
	for i := range ifaces {
		if ifaces[i].Flags&net.FlagUp == 0 || ifaces[i].Flags&net.FlagMulticast == 0 {
			continue
		}
		if mcConn, mErr := net.ListenMulticastUDP("udp4", &ifaces[i], mcastGroup); mErr == nil {
			joinedAny = true
			go s.readBeaconPackets(ctx, mcConn)
		}
	}

	s.mu.Lock()
	s.status.MulticastActive = joinedAny
	s.mu.Unlock()

	s.readBeaconPackets(ctx, conn)
}

func (s *Service) listenMDNSLoop(ctx context.Context) {
	group := &net.UDPAddr{IP: net.ParseIP(mdnsIPv4Group), Port: mdnsPort}
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	anyActive := false
	for i := range ifaces {
		if ifaces[i].Flags&net.FlagUp == 0 || ifaces[i].Flags&net.FlagMulticast == 0 {
			continue
		}
		conn, mErr := net.ListenMulticastUDP("udp4", &ifaces[i], group)
		if mErr == nil {
			anyActive = true
			go s.readBeaconPackets(ctx, conn)
		}
	}
	s.mu.Lock()
	s.status.MDNSActive = anyActive
	s.mu.Unlock()
}

func (s *Service) readBeaconPackets(ctx context.Context, conn *net.UDPConn) {
	defer conn.Close()
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	buf := make([]byte, 2048)
	for {
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		var beacon protocol.DiscoveryBeacon
		if json.Unmarshal(buf[:n], &beacon) != nil {
			continue
		}
		if beacon.Magic != beaconMagic || beacon.DeviceID == "" || beacon.DeviceID == s.cfg.DeviceID {
			continue
		}

		senderIP := ""
		if remoteAddr != nil && remoteAddr.IP != nil {
			senderIP = remoteAddr.IP.String()
		}
		addrs := beacon.Addresses
		if senderIP != "" {
			addrs = append([]string{senderIP}, addrs...)
		}

		s.registry.UpsertDiscovered(protocol.DeviceInfo{
			DeviceID:        beacon.DeviceID,
			DeviceName:      beacon.DeviceName,
			Platform:        beacon.Platform,
			Addresses:       addrs,
			PrimaryIP:       senderIP,
			Port:            beacon.Port,
			ProtocolVersion: beacon.ProtocolVersion,
			Online:          true,
		})
	}
}

func (s *Service) announceLoop(ctx context.Context) {
	s.broadcastOnce()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.broadcastOnce()
		}
	}
}

func (s *Service) broadcastOnce() {
	addrs := LocalIPv4Addresses()
	beacon := protocol.DiscoveryBeacon{
		Magic:           beaconMagic,
		ProtocolVersion: protocol.ProtocolVersion,
		DeviceID:        s.cfg.DeviceID,
		DeviceName:      s.cfg.DeviceName,
		Platform:        s.cfg.Platform,
		Port:            s.cfg.Port,
		Addresses:       addrs,
		TimestampUnix:   time.Now().UTC().Unix(),
	}
	payload, err := json.Marshal(beacon)
	if err != nil {
		return
	}

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return
	}
	defer conn.Close()

	// 1. ZentFlow multicast group
	_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: net.ParseIP(protocol.MulticastGroup), Port: s.cfg.DiscoveryPort})

	// 2. mDNS local link multicast group (224.0.0.251:5353)
	_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: net.ParseIP(mdnsIPv4Group), Port: mdnsPort})

	// 3. Global and subnet-directed IPv4 broadcast addresses
	_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: net.IPv4bcast, Port: s.cfg.DiscoveryPort})
	for _, bcast := range subnetBroadcasts() {
		_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: bcast, Port: s.cfg.DiscoveryPort})
	}
}

func (s *Service) pruneLoop(ctx context.Context) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.registry.PruneStale(12 * time.Second)
		}
	}
}

func subnetBroadcasts() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || len(ipNet.Mask) < 4 {
				continue
			}
			bcast := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				bcast[i] = v4[i] | ^ipNet.Mask[len(ipNet.Mask)-4+i]
			}
			out = append(out, bcast)
		}
	}
	return out
}
