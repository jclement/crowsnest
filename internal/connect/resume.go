package connect

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"
)

// The computer keeps its random key in memory. The host can verify that key
// across restarts without keeping a usable credential or a pairing invitation.
type resumeRecord struct {
	Hash  [32]byte
	Until time.Time
	Name  string
}

func writeConfig(path string, value any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".connect-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	err = json.NewEncoder(f).Encode(value)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Caller holds b.mu. On replacement never leave the previous verifier behind.
func (b *Broker) checkpoint() {
	if b.resumeFile == "" || b.current == nil {
		return
	}
	record := resumeRecord{Hash: sha256.Sum256([]byte(b.current.key)), Until: time.Now().Add(24 * time.Hour), Name: b.current.name}
	if err := writeConfig(b.resumeFile, record); err != nil {
		b.revoke()
		log.Printf("Connect cannot save resume verifier: %v", err)
	}
}

func (b *Broker) revoke() {
	if b.resumeFile != "" {
		if err := os.Remove(b.resumeFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("Connect cannot remove resume verifier: %v", err)
		}
	}
}

func (b *Broker) save(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resumeFile = path
	b.checkpoint()
	// Shutdown tears down the sockets like Disconnect but retains the verifier.
	b.resumeFile = ""
}

func (b *Broker) restore(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resumeFile = path
	data, err := os.ReadFile(path) //nolint:gosec // private instance configuration
	if err != nil {
		return
	}
	var saved resumeRecord
	if json.Unmarshal(data, &saved) == nil && time.Now().Before(saved.Until) && safeName.MatchString(saved.Name) {
		b.resume = saved
	} else {
		b.revoke()
	}
}
