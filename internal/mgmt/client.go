package mgmt

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

// Edge represents a single connected n2n edge node returned by `r <tag> edges`.
type Edge struct {
	Community string `json:"community"`
	IP4Addr   string `json:"ip4addr"`
	Purgeable int    `json:"purgeable"`
	MACAddr   string `json:"macaddr"`
	SockAddr  string `json:"sockaddr"`
	Proto     string `json:"proto"`
	Desc      string `json:"desc"`
	LastSeen  int64  `json:"last_seen"`
	LastAgo   int64  `json:"last_ago"`
}

// PacketStats summarizes packet counters from `r <tag> packetstats`.
type PacketStats struct {
	ForwardPkt   uint64 `json:"forward_pkt"`
	BroadcastPkt uint64 `json:"broadcast_pkt"`
	RegSuperPkt  uint64 `json:"reg_super_pkt"`
	RegSuperNak  uint64 `json:"reg_super_nak"`
	Errors       uint64 `json:"errors"`
}

// Timestamps summarizes timestamps from `r <tag> timestamps`.
type Timestamps struct {
	StartTime    int64 `json:"start_time"`
	LastFwd      int64 `json:"last_fwd"`
	LastRegSuper int64 `json:"last_reg_super"`
}

type Client struct {
	port     int
	password string
	tagSeq   atomic.Uint64
}

func NewClient(port int, password string) *Client {
	return &Client{
		port:     port,
		password: password,
	}
}

func (c *Client) query(cmd string, write bool, timeout time.Duration) ([]json.RawMessage, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", c.port)
	conn, err := net.DialTimeout("udp4", addr, timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	tag := fmt.Sprintf("%d", c.tagSeq.Add(1))
	var req string
	if write {
		if c.password != "" {
			req = fmt.Sprintf("w %s:1:%s %s\n", tag, c.password, cmd)
		} else {
			req = fmt.Sprintf("w %s %s\n", tag, cmd)
		}
	} else {
		req = fmt.Sprintf("r %s %s\n", tag, cmd)
	}

	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write([]byte(req)); err != nil {
		return nil, err
	}

	var rows []json.RawMessage
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if len(rows) > 0 {
				return rows, nil
			}
			return nil, err
		}
		line := strings.TrimSpace(string(buf[:n]))
		if line == "" {
			continue
		}
		var env struct {
			Tag   string `json:"_tag"`
			Type  string `json:"_type"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}
		if env.Tag != tag {
			continue
		}
		switch env.Type {
		case "begin":
			continue
		case "row":
			cp := make([]byte, len(line))
			copy(cp, line)
			rows = append(rows, json.RawMessage(cp))
		case "end":
			return rows, nil
		case "error":
			return nil, fmt.Errorf("mgmt error: %s", env.Error)
		}
	}
}

func (c *Client) QueryEdges() ([]Edge, error) {
	rows, err := c.query("edges", false, 800*time.Millisecond)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	edges := make([]Edge, 0, len(rows))
	for _, raw := range rows {
		var e Edge
		if err := json.Unmarshal(raw, &e); err != nil {
			continue
		}
		if e.LastSeen > 0 && now >= e.LastSeen {
			e.LastAgo = now - e.LastSeen
		}
		edges = append(edges, e)
	}
	return edges, nil
}

func (c *Client) QueryPacketStats() (PacketStats, error) {
	rows, err := c.query("packetstats", false, 800*time.Millisecond)
	if err != nil {
		return PacketStats{}, err
	}
	var st PacketStats
	for _, raw := range rows {
		var r struct {
			Type  string `json:"type"`
			TxPkt uint64 `json:"tx_pkt"`
			RxPkt uint64 `json:"rx_pkt"`
			Nak   uint64 `json:"nak"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			continue
		}
		switch r.Type {
		case "forward":
			st.ForwardPkt = r.TxPkt
		case "broadcast":
			st.BroadcastPkt = r.TxPkt
		case "reg_super":
			st.RegSuperPkt = r.RxPkt
			st.RegSuperNak = r.Nak
		case "errors":
			st.Errors = r.TxPkt
		}
	}
	return st, nil
}

func (c *Client) QueryTimestamps() (Timestamps, error) {
	rows, err := c.query("timestamps", false, 800*time.Millisecond)
	if err != nil {
		return Timestamps{}, err
	}
	var ts Timestamps
	if len(rows) > 0 {
		_ = json.Unmarshal(rows[0], &ts)
	}
	return ts, nil
}

// Stop sends a graceful shutdown command to supernode via its management port.
func (c *Client) Stop() error {
	_, err := c.query("stop", true, 1200*time.Millisecond)
	return err
}
