package mgmt

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// N2N6Edge extends node info with lucktu/n2n6-specific fields parsed from UDP 5646.
type N2N6Edge struct {
	Community string  `json:"community"`
	IP4Addr   string  `json:"ip4addr"`
	MACAddr   string  `json:"macaddr"`
	SockAddr  string  `json:"sockaddr"`
	Version   string  `json:"version"`
	OS        string  `json:"os"`
	NATType   string  `json:"nat_type"`
	IsRelay   bool    `json:"is_relay"`
	CommKBps  float64 `json:"comm_kbps"`
	Comm24hGB float64 `json:"comm_24h_gb"`
	Comm30dGB float64 `json:"comm_30d_gb"`
}

type N2N6Snapshot struct {
	Nodes       []N2N6Edge     `json:"nodes"`
	CommCount   int            `json:"comm_count"`
	TotalKBps   float64        `json:"total_kbps"`
	Total24hGB  float64        `json:"total_24h_gb"`
	Total30dGB  float64        `json:"total_30d_gb"`
	Errors      uint64         `json:"errors"`
	RegSuperNak uint64         `json:"reg_super_nak"`
	NATCounts   map[string]int `json:"nat_counts"`
}

const N2N6DefaultMgmtPort = 5646

// QueryN2N6 sends a status query to n2n6 supernode's localhost UDP management port
// and parses the multi-datagram table response.
func QueryN2N6(port int) (N2N6Snapshot, error) {
	if port <= 0 {
		port = N2N6DefaultMgmtPort
	}
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", port), 600*time.Millisecond)
	if err != nil {
		return N2N6Snapshot{}, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(700 * time.Millisecond))
	if _, err := conn.Write([]byte("\n")); err != nil {
		return N2N6Snapshot{}, err
	}

	var raw strings.Builder
	buf := make([]byte, 4096)
	gotAny := false
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if gotAny {
				break
			}
			return N2N6Snapshot{}, err
		}
		gotAny = true
		chunk := string(buf[:n])
		raw.WriteString(chunk)
		// Footer contains "------v2.3---" followed by summary & IP mode lines
		if strings.Contains(chunk, "cmnts ") || strings.Contains(chunk, "IPv4") || strings.Contains(chunk, "IPv6") {
			_ = conn.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
		}
	}

	return parseN2N6Output(raw.String()), nil
}

func parseN2N6Output(text string) N2N6Snapshot {
	snap := N2N6Snapshot{
		Nodes:     make([]N2N6Edge, 0),
		NATCounts: make(map[string]int),
	}

	curComm := ""
	var curKBps, cur24h, cur30d float64
	commSet := make(map[string]struct{})
	inFooter := false

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "id  mac") || strings.HasPrefix(trimmed, "----") {
			if strings.Contains(trimmed, "v2.3") {
				inFooter = true
			}
			continue
		}

		// Summary footer line: "2026-... up 0d_0h_1m | cmnts 1 | edges 2 | reg_nak 0 | errs 0 | ..."
		if inFooter || strings.Contains(trimmed, "| cmnts ") {
			inFooter = true
			for _, part := range strings.Split(trimmed, "|") {
				f := strings.Fields(part)
				if len(f) == 2 {
					switch f[0] {
					case "reg_nak":
						snap.RegSuperNak, _ = strconv.ParseUint(f[1], 10, 64)
					case "errs":
						snap.Errors, _ = strconv.ParseUint(f[1], 10, 64)
					}
				}
			}
			continue
		}

		// Total_traffic line
		if strings.HasPrefix(trimmed, "Total_traffic") {
			fields := strings.Fields(trimmed)
			// Total_traffic [--->] kbps gb24h gb30d
			if len(fields) >= 4 {
				n := len(fields)
				snap.TotalKBps, _ = strconv.ParseFloat(fields[n-3], 64)
				snap.Total24hGB, _ = strconv.ParseFloat(fields[n-2], 64)
				snap.Total30dGB, _ = strconv.ParseFloat(fields[n-1], 64)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "Offline_over_24h") {
			continue
		}

		// Edge row starts with 2+ leading spaces
		if strings.HasPrefix(line, "  ") {
			fields := strings.Fields(line)
			// seq mac virt_ip wan_ip version os nat
			if len(fields) >= 7 {
				isRelay := fields[0] == "*"
				nat := strings.Join(fields[6:], " ")
				wan := strings.TrimSpace(fields[3])
				if wan == "0.0.0.0:0" || wan == "0.0.0.0" {
					wan = "-"
				} else if strings.HasPrefix(wan, "0.0.0.0:0/") {
					wan = strings.TrimPrefix(wan, "0.0.0.0:0/")
				}
				e := N2N6Edge{
					Community: curComm,
					MACAddr:   fields[1],
					IP4Addr:   fields[2],
					SockAddr:  wan,
					Version:   fields[4],
					OS:        fields[5],
					NATType:   nat,
					IsRelay:   isRelay,
					CommKBps:  curKBps,
					Comm24hGB: cur24h,
					Comm30dGB: cur30d,
				}
				snap.Nodes = append(snap.Nodes, e)
				if curComm != "" {
					commSet[curComm] = struct{}{}
				}
				if nat != "" && nat != "-" {
					snap.NATCounts[nat]++
				}
			}
			continue
		}

		// Community header line (no leading spaces)
		fields := strings.Fields(trimmed)
		if len(fields) >= 1 {
			curComm = fields[0]
			curKBps, cur24h, cur30d = 0, 0, 0
			if len(fields) >= 4 {
				n := len(fields)
				curKBps, _ = strconv.ParseFloat(fields[n-3], 64)
				cur24h, _ = strconv.ParseFloat(fields[n-2], 64)
				cur30d, _ = strconv.ParseFloat(fields[n-1], 64)
			}
		}
	}

	snap.CommCount = len(commSet)
	return snap
}
