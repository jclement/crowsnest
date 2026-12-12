package connect

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"time"
)

// Only a short-lived verifier crosses a graceful service restart. Never
// persist the invitation or the client's random session key.
type resumeRecord struct {
	Hash  [32]byte
	Until time.Time
	Name  string
}

func (b *Broker) save(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.current == nil {
		return
	}
	data, err := json.Marshal(resumeRecord{Hash: sha256.Sum256([]byte(b.current.key)), Until: time.Now().Add(5 * time.Minute), Name: b.current.name})
	if err == nil {
		_ = os.WriteFile(path, data, 0600)
	}
}

func (b *Broker) restore(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, err := os.ReadFile(path) //nolint:gosec // file in the private instance directory
	if err != nil || os.Remove(path) != nil {
		return
	}
	var saved resumeRecord
	if json.Unmarshal(data, &saved) == nil && time.Now().Before(saved.Until) {
		b.resume = saved
	}
}
