package brokerauth

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
)

// KickSubject carries "drop this client" requests between core-api replicas:
// the replica that let a client in knows its connection, any replica may
// decide it must go (a sensor disabled, a user's access withdrawn).
const KickSubject = "nsp.internal.broker.kick"

// SensorKey and UserKey name a client in kick requests.
func SensorKey(id string) string { return "sensor:" + id }
func UserKey(id string) string   { return "user:" + id }

type connRef struct {
	server  string
	cid     uint64
	expires time.Time
}

// sessions remembers which broker connections this replica let in.
type sessions struct {
	mu    sync.Mutex
	conns map[string][]connRef
}

func (s *sessions) add(key, server string, cid uint64, expires time.Time) {
	if key == "" || server == "" || cid == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		s.conns = map[string][]connRef{}
	}
	now := time.Now()
	kept := s.conns[key][:0]
	for _, c := range s.conns[key] {
		if c.expires.After(now) && !(c.server == server && c.cid == cid) {
			kept = append(kept, c)
		}
	}
	s.conns[key] = append(kept, connRef{server: server, cid: cid, expires: expires})
}

func (s *sessions) take(key string) []connRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	refs := s.conns[key]
	delete(s.conns, key)
	return refs
}

// Kick asks every replica to drop the client's broker connections. The
// client may reconnect, and the callout then checks it afresh.
func (s *Service) Kick(nc *nats.Conn, key string) {
	if nc == nil {
		return
	}
	if err := nc.Publish(KickSubject, []byte(key)); err != nil {
		log.Printf("⚠️ Broker kick for %s not sent: %v", key, err)
	}
}

// ListenForKicks drops the connections this replica let in when any replica
// asks. sys is a connection in the system account, which may disconnect
// clients ($SYS.REQ.SERVER.<id>.KICK).
func (s *Service) ListenForKicks(core, sys *nats.Conn) error {
	_, err := core.Subscribe(KickSubject, func(m *nats.Msg) {
		key := string(m.Data)
		for _, ref := range s.live.take(key) {
			if err := KickConnection(sys, ref.server, ref.cid); err != nil {
				log.Printf("⚠️ Could not drop %s (connection %d): %v", key, ref.cid, err)
			} else {
				kicksTotal.Inc()
				log.Printf("🔒 Dropped broker connection of %s", key)
			}
		}
	})
	return err
}

// KickConnection disconnects one client from one NATS server.
func KickConnection(sys *nats.Conn, server string, cid uint64) error {
	if sys == nil {
		return fmt.Errorf("no system-account connection (NATS_SYS_URL)")
	}
	body, _ := json.Marshal(map[string]uint64{"cid": cid})
	resp, err := sys.Request(fmt.Sprintf("$SYS.REQ.SERVER.%s.KICK", server), body, 3*time.Second)
	if err != nil {
		return err
	}
	var out struct {
		Error *struct {
			Code        int    `json:"code"`
			Description string `json:"description"`
		} `json:"error"`
	}
	if json.Unmarshal(resp.Data, &out) == nil && out.Error != nil {
		return fmt.Errorf("server refused: %s", out.Error.Description)
	}
	return nil
}
