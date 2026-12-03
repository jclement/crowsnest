// The ElevenLabs key set in the app (DESIGN.md 13.6): Settings → Voice pastes a key, it is checked
// against ElevenLabs, written to a file only this user can read, and the service starts using it
// at once; Remove deletes the file and talk mode goes off. A key given by the configuration
// (ELEVENLABS_API_KEY, --elevenlabs-api-key, --elevenlabs-api-key-file or the config file) wins
// and cannot be changed from the app.
//
// The key is write-only: no method here returns it, it is never logged, and the file sits beside
// the database rather than in it, so a backup (which copies the database) never carries it.

package voice

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/hub"
)

// KeySourceSettings is the key source when the key was set in the app.
const KeySourceSettings = "settings"

// Errors of SetKey and RemoveKey. Use errors.Is.
var (
	// ErrKeyFromConfig: the configuration gave the key, so the app may not change it.
	ErrKeyFromConfig = errors.New("voice: the ElevenLabs key is set by the configuration")
	// ErrKeyLocked: this instance does not take a key from the app (KeyOptions.Locked says why).
	ErrKeyLocked = errors.New("voice: the ElevenLabs key cannot be set here")
	// ErrKeyFormat: what was pasted cannot be a key.
	ErrKeyFormat = errors.New("voice: that is not an ElevenLabs API key")
	// ErrOff: talk mode has no key (it was removed while a request was on its way).
	ErrOff = errors.New("voice: talk mode is off")
)

// maxKeyLength bounds a pasted key. ElevenLabs' keys are "sk_" and 48 hex digits.
const maxKeyLength = 256

// ValidKey reports whether key can be an API key: 16 to 256 printable ASCII characters, no spaces.
// It goes into a header, so anything else is refused before it is sent.
func ValidKey(key string) bool {
	if len(key) < 16 || len(key) > maxKeyLength {
		return false
	}
	for _, r := range key {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return true
}

// KeyOptions say where talk mode's key comes from and whether the app may set one.
type KeyOptions struct {
	// Source is where the key in force at start came from: the configuration's name for it
	// ("ELEVENLABS_API_KEY", "--elevenlabs-api-key-file", "config.yaml"), KeySourceSettings for
	// the key file, or "" for no key.
	Source string
	// File is the key file's path. Empty: the app cannot set a key.
	File string
	// Connect builds a client for a key set in the app (the configured base URL and voice).
	// Nil: the app cannot set a key.
	Connect func(apiKey string) (*Client, error)
	// Locked, when not empty, is why the app may not set a key on this instance (demo mode
	// against the real ElevenLabs).
	Locked string
}

// KeyStatus is what Settings shows about the key. It never holds the key.
type KeyStatus struct {
	Set bool `json:"set"`
	// Source is where the key comes from: KeySourceSettings, the configuration's name, or "".
	Source string `json:"source"`
	// Editable is true when Settings may set, replace or remove the key.
	Editable bool `json:"editable"`
	// Locked is why it may not, when that is not the configuration.
	Locked string `json:"locked,omitempty"`
	// File is where a key set in the app is kept (shown, so the human knows what to protect).
	File string `json:"file,omitempty"`
}

// ReadKeyFile returns the key in path, "" when there is no file. A file others may read or write
// is refused, like --elevenlabs-api-key-file.
func ReadKeyFile(path string) (string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the ElevenLabs key file: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("the ElevenLabs key file %s can be read or written by other users (mode %s); run `chmod 600 %s` or remove the key in Settings and set it again",
			path, info.Mode().Perm(), path)
	}
	data, err := os.ReadFile(path) //nolint:gosec // the path is crowsnest's own
	if err != nil {
		return "", fmt.Errorf("reading the ElevenLabs key file: %w", err)
	}
	key, _, _ := strings.Cut(string(data), "\n")
	key = strings.TrimSpace(key)
	if !ValidKey(key) {
		return "", fmt.Errorf("the ElevenLabs key file %s does not hold a key; remove it in Settings and set it again", path)
	}
	return key, nil
}

// writeKeyFile replaces path with key, mode 0600 from the moment it exists (a temporary file in
// the same directory, renamed over), in a directory only this user can enter if crowsnest made it.
func writeKeyFile(path, key string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("making the directory for the ElevenLabs key: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".elevenlabs-key-*")
	if err != nil {
		return fmt.Errorf("writing the ElevenLabs key: %w", err)
	}
	defer func() { _ = os.Remove(temp.Name()) }() // a no-op after the rename
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("writing the ElevenLabs key: %w", err)
	}
	if _, err := temp.WriteString(key + "\n"); err != nil {
		_ = temp.Close()
		return fmt.Errorf("writing the ElevenLabs key: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("writing the ElevenLabs key: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("writing the ElevenLabs key: %w", err)
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("writing the ElevenLabs key: %w", err)
	}
	return nil
}

// Enabled reports whether talk mode has a key now.
func (s *Service) Enabled() bool { return s.client.Load() != nil }

// KeyStatus says whether a key is set, where it came from, and whether Settings may change it.
func (s *Service) KeyStatus() KeyStatus {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	status := KeyStatus{Set: s.client.Load() != nil, Source: s.keySource}
	switch {
	case s.keyFromConfig():
	case s.keys.Locked != "":
		status.Locked = s.keys.Locked
	case s.keys.File == "" || s.keys.Connect == nil:
		status.Locked = "This instance cannot keep a key set in the app."
	default:
		status.Editable, status.File = true, s.keys.File
	}
	return status
}

// keyFromConfig: the key in force came from the configuration. Call with keyMu held.
func (s *Service) keyFromConfig() bool {
	return s.keySource != "" && s.keySource != KeySourceSettings
}

// keyChangeAllowed returns why the app may not change the key, or nil. Call with keyMu held.
func (s *Service) keyChangeAllowed() error {
	switch {
	case s.keyFromConfig():
		return fmt.Errorf("%w (%s)", ErrKeyFromConfig, s.keySource)
	case s.keys.Locked != "":
		return fmt.Errorf("%w: %s", ErrKeyLocked, s.keys.Locked)
	case s.keys.File == "" || s.keys.Connect == nil:
		return ErrKeyLocked
	}
	return nil
}

// keyCheckTimeout bounds testing a pasted key against ElevenLabs; keyTestsPerMinute is how many
// keys one browser session may test in a minute.
const (
	keyCheckTimeout   = 15 * time.Second
	keyTestsPerMinute = 6
)

// SetKey tests key against ElevenLabs and, when it is accepted, keeps it in the key file and
// speaks with it from the next request on. The key is never logged or returned; a failure is an
// APIError class (ErrUnauthorized when ElevenLabs refused the key) or one of the errors above.
//
// Each attempt is charged to session (keyTestsPerMinute), so a stolen cookie cannot use the server
// to try keys against ElevenLabs at speed.
func (s *Service) SetKey(ctx context.Context, session, key string) error {
	key = strings.TrimSpace(key)
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if err := s.keyChangeAllowed(); err != nil {
		return err
	}
	if !ValidKey(key) {
		return ErrKeyFormat
	}
	if !s.allow("key", session, keyTestsPerMinute) {
		return ErrLimited
	}
	client, err := s.keys.Connect(key)
	if err != nil {
		return fmt.Errorf("setting up the ElevenLabs client: %w", err)
	}
	checkCtx, cancel := context.WithTimeout(ctx, keyCheckTimeout)
	defer cancel()
	if err := client.Check(checkCtx); err != nil {
		return err
	}
	if err := writeKeyFile(s.keys.File, key); err != nil {
		return err
	}
	replaced := s.client.Load() != nil
	s.useClient(client, KeySourceSettings)
	s.logger.Info("talk mode on: ElevenLabs key set in Settings", "replaced", replaced)
	return nil
}

// RemoveKey deletes the key set in the app and turns talk mode off.
func (s *Service) RemoveKey() error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if err := s.keyChangeAllowed(); err != nil {
		return err
	}
	if err := os.Remove(s.keys.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the ElevenLabs key: %w", err)
	}
	s.useClient(nil, "")
	s.logger.Info("talk mode off: ElevenLabs key removed in Settings")
	return nil
}

// useClient switches to client (nil: talk mode off), forgets the old account's voice list and
// tells the browsers. Call with keyMu held.
func (s *Service) useClient(client *Client, source string) {
	s.client.Store(client)
	s.keySource = source
	s.voicesMu.Lock()
	s.voices, s.voicesErr, s.voicesAt = nil, nil, time.Time{}
	s.voicesMu.Unlock()
	if s.hub != nil {
		s.hub.Publish(hub.Event{Type: "voice", Data: map[string]bool{"enabled": client != nil}})
	}
}
