// Wiring for talk mode (M11). The voice service always exists, so a key set in Settings → Voice
// turns talk mode on without a restart (DESIGN.md 13.6); while it has no key every /voice route
// but /voice/key answers 404, `say` is published as a plain event that nothing plays, and the
// orchestrator's SAY lines are not spoken.
//
// The key comes from the configuration (ELEVENLABS_API_KEY, --elevenlabs-api-key-file, …), which
// wins and is read-only in the app, or else from the key file Settings writes.

package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strings"

	"github.com/jclement/crowsnest/internal/agentapi"
	"github.com/jclement/crowsnest/internal/config"
	"github.com/jclement/crowsnest/internal/hub"
	"github.com/jclement/crowsnest/internal/voice"
)

// startVoice builds the voice service, with a client when a key is configured or kept.
func startVoice(cfg config.Config, settings voice.SettingsStore, events *hub.Hub, logger *slog.Logger) (*voice.Service, error) {
	connect := func(apiKey string) (*voice.Client, error) {
		return voice.NewClient(voice.ClientOptions{BaseURL: cfg.ElevenLabsURL, APIKey: apiKey, VoiceID: cfg.ElevenLabsVoice})
	}
	keys := voice.KeyOptions{File: cfg.ElevenLabsKeyFile(), Connect: connect, Locked: voiceKeyLock(cfg)}
	key, source := cfg.ElevenLabsAPIKey, cfg.ElevenLabsAPIKeySource
	if key != "" && source == "" {
		source = "configuration"
	}
	if key == "" && keys.Locked == "" {
		stored, err := voice.ReadKeyFile(keys.File)
		if err != nil {
			// A bad key file must not stop crowsnest: talk mode stays off and Settings can set
			// the key again. The error names the path and the fix, never the content.
			logger.Warn("talk mode off: the ElevenLabs key set in Settings cannot be used", "err", err)
		}
		key = stored
		if key != "" {
			source = voice.KeySourceSettings
		}
	}
	var client *voice.Client
	if key != "" {
		var err error
		if client, err = connect(key); err != nil {
			return nil, fmt.Errorf("setting up talk mode: %w", err)
		}
	}
	keys.Source = source
	service := voice.NewService(voice.Options{
		Client: client, DefaultVoice: cfg.ElevenLabsVoice, Keys: keys, Settings: settings,
		DefaultVoiceSource: cfg.ElevenLabsVoiceSource, Hub: events, Logger: logger,
	})
	if client == nil {
		logger.Info("talk mode off: no ElevenLabs key (set one in Settings → Voice)")
		return service, nil
	}
	chosen := service.Settings(context.Background())
	logger.Info("talk mode on", "key_from", source, "elevenlabs_url", cfg.ElevenLabsURL, "voice", chosen.VoiceID, "voice_chosen_in_app", chosen.VoiceStored,
		"speed", chosen.Speed, "tts_model", voice.TTSModels[chosen.Model], "stt_model", voice.STTModel)
	return service, nil
}

// voiceKeyLock is why the app may not set a key on this instance, or "". A --demo instance is a
// throwaway that anyone who can reach it drives without a login, so it takes a key from the app
// only while it talks to a local fake ElevenLabs (the browser suite's), never the real one.
func voiceKeyLock(cfg config.Config) string {
	if cfg.Demo && !loopbackURL(cfg.ElevenLabsURL) {
		return "A demo instance does not take an ElevenLabs key."
	}
	return ""
}

// loopbackURL reports whether raw names this machine (localhost or a loopback address).
func loopbackURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

// speakerOf hands the agent socket the service as its Speaker, or a nil interface when there is
// no service (a nil *voice.Service inside an interface would not compare equal to nil).
func speakerOf(service *voice.Service) agentapi.Speaker {
	if service == nil {
		return nil
	}
	return service
}
