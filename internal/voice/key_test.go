package voice_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/voice"
	"github.com/jclement/crowsnest/internal/voice/voicetest"
)

// keyService is a service with no key at start that may take one from the app, against fake,
// logging into logs and publishing on events.
func keyService(t *testing.T, fake *voicetest.Server) (*voice.Service, string, *bytes.Buffer, *hub.Hub) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "data", "crowsnest.elevenlabs-key")
	logs := &bytes.Buffer{}
	events := hub.New()
	t.Cleanup(events.Close)
	connect := func(key string) (*voice.Client, error) {
		return voice.NewClient(voice.ClientOptions{BaseURL: fake.URL, APIKey: key, VoiceID: "voice123"})
	}
	service := voice.NewService(voice.Options{
		DefaultVoice: "voice123", Keys: voice.KeyOptions{File: file, Connect: connect}, Hub: events,
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	return service, file, logs, events
}

func TestServiceWithoutAKeyIsOff(t *testing.T) {
	fake := voicetest.New(t, "hi")
	service, _, _, _ := keyService(t, fake)
	if service.Enabled() {
		t.Fatal("on without a key")
	}
	if _, err := service.Transcribe(context.Background(), "s", []byte("a"), "audio/webm", nil); !errors.Is(err, voice.ErrOff) {
		t.Fatalf("transcribe while off: %v", err)
	}
	if _, err := service.Voices(context.Background()); !errors.Is(err, voice.ErrOff) {
		t.Fatalf("voices while off: %v", err)
	}
	if got := service.Settings(context.Background()).VoiceID; got != "voice123" {
		t.Fatalf("default voice while off: %q", got)
	}
	status := service.KeyStatus()
	if status.Set || !status.Editable || status.Source != "" {
		t.Fatalf("status %+v", status)
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("an off service called ElevenLabs")
	}
}

func TestSetKeyTestsKeepsAndUsesItWithoutARestart(t *testing.T) {
	fake := voicetest.New(t, "ship it")
	service, file, logs, events := keyService(t, fake)
	sub := events.Subscribe(16)
	defer sub.Close()
	ch := sub.Events()

	if err := service.SetKey(context.Background(), "s", voicetest.Key); err != nil {
		t.Fatal(err)
	}
	if !service.Enabled() {
		t.Fatal("still off after the key was set")
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", info, err)
	}
	if dir, _ := os.Stat(filepath.Dir(file)); dir.Mode().Perm() != 0o700 {
		t.Fatalf("key directory mode %v", dir.Mode().Perm())
	}
	if got, err := voice.ReadKeyFile(file); err != nil || got != voicetest.Key {
		t.Fatalf("read back: %v", err) // the key itself is not printed
	}
	text, err := service.Transcribe(context.Background(), "s", []byte("a"), "audio/webm", nil)
	if err != nil || text != "ship it" {
		t.Fatalf("transcribe with the new key: %q %v", text, err)
	}
	status := service.KeyStatus()
	if !status.Set || status.Source != voice.KeySourceSettings || !status.Editable || status.File != file {
		t.Fatalf("status %+v", status)
	}
	raw, _ := json.Marshal(status)
	if strings.Contains(string(raw), voicetest.Key) || strings.Contains(logs.String(), voicetest.Key) {
		t.Fatal("the key leaked into the status or the log")
	}
	select {
	case event := <-ch:
		raw, _ := json.Marshal(event)
		if event.Type != "voice" || strings.Contains(string(raw), voicetest.Key) {
			t.Fatalf("event %s", raw)
		}
	case <-time.After(time.Second):
		t.Fatal("no voice event")
	}
	// Replacing it tests the new one too.
	if err := service.SetKey(context.Background(), "s", voicetest.Key); err != nil {
		t.Fatalf("replace: %v", err)
	}
}

func TestSetKeyRefusesAKeyElevenLabsRefusesAndKeepsNothing(t *testing.T) {
	fake := voicetest.New(t, "")
	service, file, logs, _ := keyService(t, fake)
	wrong := "sk_wrong_key_0123456789abcdef"
	if err := service.SetKey(context.Background(), "s", wrong); !errors.Is(err, voice.ErrUnauthorized) {
		t.Fatalf("wrong key: %v", err)
	}
	if service.Enabled() {
		t.Fatal("on with a refused key")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused key was written: %v", err)
	}
	if strings.Contains(logs.String(), wrong) {
		t.Fatal("the refused key was logged")
	}
	requests := fake.Requests()
	if len(requests) != 1 || requests[0].Path != "/v2/voices" || requests[0].APIKey != wrong {
		t.Fatalf("check request %+v", requests)
	}
	// A key ElevenLabs refuses while a good one is in force leaves the good one.
	if err := service.SetKey(context.Background(), "s", voicetest.Key); err != nil {
		t.Fatal(err)
	}
	_ = service.SetKey(context.Background(), "s", wrong)
	if got, _ := voice.ReadKeyFile(file); got != voicetest.Key || !service.Enabled() {
		t.Fatal("a refused replacement changed the key in force")
	}
}

func TestSetKeyRefusesWhatIsNotAKeyBeforeCallingElevenLabs(t *testing.T) {
	fake := voicetest.New(t, "")
	service, _, _, _ := keyService(t, fake)
	for _, bad := range []string{"", "short", "sk with spaces in the middle", "sk_\nnewline_0123456789", strings.Repeat("k", 300), "sk_ünïcode_0123456789"} {
		if err := service.SetKey(context.Background(), "s", bad); !errors.Is(err, voice.ErrKeyFormat) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("a malformed key reached ElevenLabs")
	}
}

func TestSetKeyIsRateLimitedPerSession(t *testing.T) {
	fake := voicetest.New(t, "")
	service, _, _, _ := keyService(t, fake)
	var limited bool
	for range 10 {
		if err := service.SetKey(context.Background(), "s", "sk_wrong_key_0123456789abcdef"); errors.Is(err, voice.ErrLimited) {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("ten key tests in a minute were not limited")
	}
}

func TestRemoveKeyTurnsTalkModeOff(t *testing.T) {
	fake := voicetest.New(t, "")
	service, file, _, _ := keyService(t, fake)
	if err := service.SetKey(context.Background(), "s", voicetest.Key); err != nil {
		t.Fatal(err)
	}
	if err := service.RemoveKey(); err != nil {
		t.Fatal(err)
	}
	if service.Enabled() || service.KeyStatus().Set {
		t.Fatal("still on after Remove")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("key file still there: %v", err)
	}
	if err := service.RemoveKey(); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
}

func TestAConfiguredKeyWinsAndIsReadOnly(t *testing.T) {
	fake := voicetest.New(t, "")
	client := newClient(t, fake, voicetest.Key)
	file := filepath.Join(t.TempDir(), "k")
	service := voice.NewService(voice.Options{Client: client, Keys: voice.KeyOptions{Source: "ELEVENLABS_API_KEY", File: file, Connect: func(string) (*voice.Client, error) { return client, nil }}})
	status := service.KeyStatus()
	if !status.Set || status.Editable || status.Source != "ELEVENLABS_API_KEY" || status.File != "" {
		t.Fatalf("status %+v", status)
	}
	if err := service.SetKey(context.Background(), "s", voicetest.Key); !errors.Is(err, voice.ErrKeyFromConfig) {
		t.Fatalf("set over a configured key: %v", err)
	}
	if err := service.RemoveKey(); !errors.Is(err, voice.ErrKeyFromConfig) {
		t.Fatalf("remove a configured key: %v", err)
	}
	if !service.Enabled() {
		t.Fatal("the configured key was dropped")
	}
}

func TestALockedInstanceTakesNoKey(t *testing.T) {
	fake := voicetest.New(t, "")
	service := voice.NewService(voice.Options{DefaultVoice: "voice123", Keys: voice.KeyOptions{
		File: filepath.Join(t.TempDir(), "k"), Locked: "A demo instance does not take an ElevenLabs key.",
		Connect: func(key string) (*voice.Client, error) { return newClient(t, fake, key), nil },
	}})
	if status := service.KeyStatus(); status.Editable || status.Locked == "" {
		t.Fatalf("status %+v", status)
	}
	if err := service.SetKey(context.Background(), "s", voicetest.Key); !errors.Is(err, voice.ErrKeyLocked) {
		t.Fatalf("set on a locked instance: %v", err)
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("a locked instance tested a key")
	}
}

func TestReadKeyFile(t *testing.T) {
	dir := t.TempDir()
	if key, err := voice.ReadKeyFile(filepath.Join(dir, "missing")); key != "" || err != nil {
		t.Fatalf("missing: %q %v", key, err)
	}
	open := filepath.Join(dir, "open")
	if err := os.WriteFile(open, []byte(voicetest.Key+"\n"), 0o644); err != nil { //nolint:gosec // the test's point
		t.Fatal(err)
	}
	if _, err := voice.ReadKeyFile(open); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("world-readable file: %v", err)
	}
	garbage := filepath.Join(dir, "garbage")
	if err := os.WriteFile(garbage, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := voice.ReadKeyFile(garbage); err == nil || strings.Contains(err.Error(), "not a key") {
		t.Fatalf("garbage: %v (the content must not be quoted)", err)
	}
}

func TestSayWhileOffPublishesAPlainEvent(t *testing.T) {
	fake := voicetest.New(t, "")
	service, _, _, events := keyService(t, fake)
	sub := events.Subscribe(16)
	defer sub.Close()
	ch := sub.Events()
	if id := service.Say("Tests pass.", voice.SourceSay, "p1"); id != "" {
		t.Fatalf("a text id while off: %q", id)
	}
	service.Chime("p1")
	select {
	case event := <-ch:
		say, ok := event.Data.(voice.SayEvent)
		if event.Type != "say" || !ok || say.Kind != "" || say.TextID != "" || say.Text != "Tests pass." {
			t.Fatalf("event %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("no say event")
	}
	select {
	case event := <-ch:
		t.Fatalf("a chime while off: %+v", event)
	case <-time.After(50 * time.Millisecond):
	}
}
