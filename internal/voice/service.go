// The talk-mode service: what the HTTP handlers, the agent socket's `say` and the reply watcher
// call. It owns the ElevenLabs client, the speakable texts, the voice settings and the
// per-session rate limits, and publishes `say` events for the browsers to play.
//
// Nothing here knows which browsers are listening. A `say` event costs nothing: speech is
// synthesised only when a browser with speak mode on (or a Play button) fetches the text's
// audio, and a finished synthesis is cached, so nobody listening means no ElevenLabs spend.

package voice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/jclement/crowsnest/internal/agentnames"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jclement/crowsnest/internal/hub"
)

// Caps on what one browser session can spend. A recording is one request however long it is, so
// these only bite on a stuck client or someone scripting the API with a stolen cookie.
const (
	// MaxRecordingSeconds is the length the web app stops recording at (Jeff: "max time = 5
	// minutes for voice input"). The web app's MAX_RECORDING_MS must match.
	MaxRecordingSeconds = 300
	// RecordingBitsPerSecond is the bit rate the web app asks MediaRecorder for.
	RecordingBitsPerSecond = 64_000
	// MaxRecordingBytes caps an upload: five minutes at up to 192 kbit/s, three times the rate
	// asked for, plus 1 MiB for the container. Chrome's Opus in WebM keeps to the asked rate;
	// Safari's AAC in MP4 may not (it has been seen to record at 128 kbit/s or more whatever it
	// is asked), so the cap is sized for that rather than for Chrome. Five minutes at 64 kbit/s is
	// 2.4 MB; at 192 it is 7.2 MB.
	MaxRecordingBytes = MaxRecordingSeconds*192_000/8 + 1<<20
	// sttPerMinute and ttsPerMinute are per browser session.
	sttPerMinute = 12
	ttsPerMinute = 30
	rateWindow   = time.Minute
)

// ErrLimited is returned when a session has used its quota for the window.
var ErrLimited = errors.New("voice: rate limited")

// ErrUnknownText is returned for a text id that does not exist or has expired.
var ErrUnknownText = errors.New("voice: unknown or expired text id")

// AcceptedAudio are the recording types /voice/stt takes: what MediaRecorder produces in Chrome
// and Firefox (WebM or Ogg with Opus) and Safari (MP4 with AAC), all of which ElevenLabs lists as
// supported input, so nothing is transcoded.
var AcceptedAudio = map[string]bool{
	"audio/webm": true, "audio/ogg": true, "audio/mp4": true, "audio/x-m4a": true, "audio/aac": true,
	"audio/mpeg": true, "audio/wav": true,
}

// Event sources and kinds of a `say` event.
const (
	SourceSay   = "say"   // an agent called `say` / `crowsnest say`
	SourceReply = "reply" // the orchestrator's final reply of a turn
	KindSpeak   = "speak" // fetch /voice/tts?text_id= and play it
	KindChime   = "chime" // a reply with no SAY line: play the short local chime
)

// SayEvent is the data of a `say` hub event.
type SayEvent struct {
	Kind   string `json:"kind,omitempty"`    // speak or chime; empty while talk mode is off
	Source string `json:"source"`            // say or reply
	TextID string `json:"text_id,omitempty"` // speak only
	Text   string `json:"text,omitempty"`    // speak only: shown as a caption
	PaneID string `json:"pane_id,omitempty"` // who said it
	// Agent is the standing agent that said it ("orchestrator", "lead-<slug>"), so a browser
	// speaks only the agents it opted into and queues them (DESIGN.md 13.5); "" when unknown.
	Agent string `json:"agent,omitempty"`
	// Echoes are the agents that report what this line is about themselves: a browser speaking
	// all of them does not speak it again (DESIGN.md 13.5).
	Echoes []string  `json:"echoes,omitempty"`
	At     time.Time `json:"at"`
}

// Service is talk mode. Build it with NewService. It exists whether or not a key is set, so a key
// set in Settings takes effect without a restart: Enabled says whether talk mode is on now.
type Service struct {
	// client is the ElevenLabs client for the key in force; nil while talk mode is off.
	client       atomic.Pointer[Client]
	defaultVoice string
	texts        *Texts
	settings     SettingsStore
	// voiceSource names where the default voice came from (config's source), for the sheet.
	voiceSource string
	hub         *hub.Hub
	logger      *slog.Logger
	now         func() time.Time

	mu    sync.Mutex
	usage map[string][]time.Time // "<kind>:<session key>" → request times in the window

	voicesMu  sync.Mutex
	voices    []VoiceInfo
	voicesAt  time.Time
	voicesErr error

	// keyMu serialises setting and removing the key (key.go); keySource is where it came from.
	keyMu     sync.Mutex
	keySource string
	keys      KeyOptions
}

// Options configure a Service.
type Options struct {
	// Client is the client for the key given at start; nil starts with talk mode off.
	Client *Client
	// DefaultVoice is the configured voice id (--elevenlabs-voice); empty: Client's.
	DefaultVoice string
	// Keys say where the key came from and whether Settings may set one (key.go).
	Keys     KeyOptions
	Settings SettingsStore // nil: settings cannot be changed; the defaults are used
	// DefaultVoiceSource names where --elevenlabs-voice's value came from ("default", the flag,
	// the environment variable or the config file), shown by the settings sheet.
	DefaultVoiceSource string
	Hub                *hub.Hub // nil: say events are dropped
	Logger             *slog.Logger
	Now                func() time.Time
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.DefaultVoice == "" && opts.Client != nil {
		opts.DefaultVoice = opts.Client.DefaultVoice()
	}
	if opts.Client != nil && opts.Keys.Source == "" {
		opts.Keys.Source = "configuration"
	}
	if opts.Client == nil {
		opts.Keys.Source = ""
	}
	service := &Service{
		defaultVoice: opts.DefaultVoice, texts: NewTexts(opts.Now), settings: opts.Settings, voiceSource: opts.DefaultVoiceSource, hub: opts.Hub,
		logger: opts.Logger, now: opts.Now, usage: map[string][]time.Time{}, keys: opts.Keys, keySource: opts.Keys.Source,
	}
	service.client.Store(opts.Client)
	return service
}

// ---- Speaking ------------------------------------------------------------------------

// Say makes sentence speakable and tells the browsers. It is the agent socket's `say` and the
// target of a parsed SAY line; it returns the text id.
func (s *Service) Say(sentence, source, paneID string) string {
	return s.SayAs(sentence, source, paneID, "")
}

// SayAs is Say for a standing agent's words: spoken in that agent's voice, and labelled with it
// so each browser can choose whom it hears.
func (s *Service) SayAs(sentence, source, paneID, agent string) string {
	return s.sayAs(sentence, source, paneID, agent, nil)
}

func (s *Service) sayAs(sentence, source, paneID, agent string, echoes []string) string {
	sentence = cleanForSpeech(sentence)
	if sentence == "" {
		return ""
	}
	sentence = s.introduce(agent, sentence)
	if !s.Enabled() {
		// Talk mode off: the plain event the agent socket publishes without talk mode, which
		// shows an agent said something and that nothing plays.
		s.publish(SayEvent{Source: source, Text: sentence, PaneID: paneID, Agent: agent, At: s.now().UTC()})
		return ""
	}
	id := s.texts.AddFor(sentence, agent)
	s.publish(SayEvent{Kind: KindSpeak, Source: source, TextID: id, Text: sentence, PaneID: paneID, Agent: agent, Echoes: echoes, At: s.now().UTC()})
	return id
}

// Chime tells the browsers a reply arrived with nothing to say aloud.
func (s *Service) Chime(paneID string) { s.ChimeAs(paneID, "") }

// ChimeAs is Chime for a standing agent's reply.
func (s *Service) ChimeAs(paneID, agent string) {
	if !s.Enabled() {
		return
	}
	s.publish(SayEvent{Kind: KindChime, Source: SourceReply, PaneID: paneID, Agent: agent, At: s.now().UTC()})
}

// Speakable stores text for one browser to fetch (the Inbox's "Read aloud") without announcing
// it to every browser, and returns its id.
func (s *Service) Speakable(text string) string {
	return s.texts.Add(strings.TrimSpace(text))
}

func (s *Service) publish(event SayEvent) {
	if s.hub != nil {
		s.hub.Publish(hub.Event{Type: "say", Data: event})
	}
}

// Audio is a text's speech, streaming or from the cache. The caller must Close it.
type Audio struct {
	io.Reader
	ContentType string
	// PlaybackRate is the speed the browser should play it at, beyond what ElevenLabs was asked.
	PlaybackRate float64
	close        func() error
}

// Close releases the upstream stream, if any.
func (a *Audio) Close() error { return a.close() }

// Speech returns the audio for textID, charged to session, in the voice, model and speed in
// force (or the text's own override, for a preview). A text fetched before in the same variant
// comes from the cache; otherwise ElevenLabs streams it, and a stream read to the end is kept for
// replays. PlaybackRate is what the browser should play it at (settings.go).
func (s *Service) Speech(ctx context.Context, session, textID string) (*Audio, error) {
	text, ok := s.texts.Get(textID)
	if !ok {
		return nil, ErrUnknownText
	}
	how := s.Settings(ctx)
	if voice := s.AgentVoices(ctx)[text.Agent]; voice != "" && text.Agent != "" {
		how.VoiceID = voice // the agent's own voice, so the human can tell who is talking
	}
	if text.Override != nil {
		how = *text.Override
	}
	options := how.SpeakOptions()
	variant := fmt.Sprintf("%s|%s|%.2f", options.VoiceID, options.ModelID, options.Speed)
	if audio, contentType, ok := s.texts.cachedAudio(textID, variant); ok {
		return &Audio{Reader: bytes.NewReader(audio), ContentType: contentType, PlaybackRate: how.PlaybackRate(), close: func() error { return nil }}, nil
	}
	client := s.client.Load()
	if client == nil {
		return nil, ErrOff
	}
	if !s.allow("tts", session, ttsPerMinute) {
		return nil, ErrLimited
	}
	speech, err := client.Speak(ctx, text.Text, options)
	if err != nil {
		return nil, err
	}
	recorder := &cappedRecorder{limit: maxCachedAudio}
	reader := &teeUntilEOF{source: speech.Body, copy: recorder, done: func() {
		if !recorder.overflow {
			s.texts.storeAudio(textID, variant, recorder.buf.Bytes(), speech.ContentType)
		}
	}}
	return &Audio{Reader: reader, ContentType: speech.ContentType, PlaybackRate: how.PlaybackRate(), close: speech.Close}, nil
}

// DefaultVoice is the configured voice id, used when no voice is stored.
func (s *Service) DefaultVoice() string { return s.defaultVoice }

// DefaultVoiceSource names where the default voice was configured.
func (s *Service) DefaultVoiceSource() string {
	if s.voiceSource == "" {
		return "default"
	}
	return s.voiceSource
}

// PreviewSentence is what a voice preview says.
const PreviewSentence = "This is how crowsnest will sound. Tests pass, and I opened the pull request."

// Preview makes a speakable text that plays the sample sentence the way how says, for the
// settings sheet's Preview button, and returns its id.
func (s *Service) Preview(how Effective) string {
	return s.texts.AddWithOverride(PreviewSentence, how)
}

// ReplySay makes an assistant reply's SAY line speakable on demand (Chat's play button) and
// returns its id and sentence, or ok false when the reply has nothing to say aloud.
func (s *Service) ReplySay(reply string) (id, sentence string, ok bool) {
	return s.ReplySayFor(reply, "")
}

// ReplySayFor is ReplySay for a standing agent's reply, spoken in its voice.
func (s *Service) ReplySayFor(reply, agent string) (id, sentence string, ok bool) {
	result := ParseSay(reply)
	if result.Kind != SaySpeak {
		return "", "", false
	}
	sentence = s.introduce(agent, result.Sentence)
	return s.texts.AddFor(sentence, agent), sentence, true
}

// introduce opens a named agent's line with its name ("Bob here, …", DESIGN.md 12.13).
func (s *Service) introduce(agent, sentence string) string {
	if agent == "" || s.settings == nil {
		return sentence
	}
	return agentnames.Introduce(agentnames.Of(context.Background(), s.settings, agent), sentence)
}

// ---- Voices --------------------------------------------------------------------------

// voicesTTL is how long the account's voice list is reused: it changes when someone adds a voice
// on ElevenLabs' site, which is rare, and the sheet is opened often.
const voicesTTL = 5 * time.Minute

// Voices lists the account's voices, from a cache of at most voicesTTL. A failure is cached for
// a few seconds only, so a retry soon after works.
func (s *Service) Voices(ctx context.Context) ([]VoiceInfo, error) {
	s.voicesMu.Lock()
	defer s.voicesMu.Unlock()
	age := s.now().Sub(s.voicesAt)
	if s.voicesErr == nil && s.voices != nil && age < voicesTTL {
		return s.voices, nil
	}
	if s.voicesErr != nil && age < 5*time.Second {
		return nil, s.voicesErr
	}
	client := s.client.Load()
	if client == nil {
		return nil, ErrOff
	}
	voices, err := client.Voices(ctx)
	s.voices, s.voicesErr, s.voicesAt = voices, err, s.now()
	if voices == nil && err == nil {
		s.voices = []VoiceInfo{}
	}
	return s.voices, err
}

// ---- Listening -----------------------------------------------------------------------

// Transcribe turns one recording into text, charged to session. keyterms are hint words
// (keyterms.go). If ElevenLabs refuses a request that has them, it is sent once more without:
// dictation must not depend on the hints.
func (s *Service) Transcribe(ctx context.Context, session string, audio []byte, contentType string, keyterms []string) (string, error) {
	client := s.client.Load()
	if client == nil {
		return "", ErrOff
	}
	if !s.allow("stt", session, sttPerMinute) {
		return "", ErrLimited
	}
	text, err := client.Transcribe(ctx, audio, contentType, keyterms)
	var refused *APIError
	if len(keyterms) > 0 && errors.As(err, &refused) && retryWithoutKeyterms(refused.Status) {
		// The status and a count only: the words come from the human's conversations.
		s.logger.Warn("transcription with keyterms refused; retrying without", "status", refused.Status, "keyterms", len(keyterms))
		return client.Transcribe(ctx, audio, contentType, nil)
	}
	return text, err
}

// retryWithoutKeyterms reports whether status is a refusal the hints could have caused: any
// client error but a bad key and a rate limit, which a second request cannot change.
func retryWithoutKeyterms(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusTooManyRequests
}

// ---- Rate limit ----------------------------------------------------------------------

// allow counts one request of kind for session and reports whether it is within perMinute.
func (s *Service) allow(kind, session string, perMinute int) bool {
	key := kind + ":" + session
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	recent := s.usage[key][:0]
	for _, at := range s.usage[key] {
		if now.Sub(at) < rateWindow {
			recent = append(recent, at)
		}
	}
	if len(recent) >= perMinute {
		s.usage[key] = recent
		return false
	}
	s.usage[key] = append(recent, now)
	// Forget idle sessions so the map does not grow with every login.
	if len(s.usage) > 256 {
		for other, times := range s.usage {
			if len(times) == 0 || now.Sub(times[len(times)-1]) >= rateWindow {
				delete(s.usage, other)
			}
		}
	}
	return true
}

// RetryAfter is how long a limited session should wait, for the Retry-After header.
func RetryAfter() time.Duration { return rateWindow }

// ---- Stream helpers ------------------------------------------------------------------

// cappedRecorder keeps up to limit bytes and notes when more were offered.
type cappedRecorder struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (c *cappedRecorder) Write(p []byte) (int, error) {
	if c.overflow || c.buf.Len()+len(p) > c.limit {
		c.overflow = true
		return len(p), nil
	}
	return c.buf.Write(p)
}

// teeUntilEOF copies what is read into copy, and calls done once the source ends cleanly.
type teeUntilEOF struct {
	source io.Reader
	copy   io.Writer
	done   func()
	ended  bool
}

func (t *teeUntilEOF) Read(p []byte) (int, error) {
	n, err := t.source.Read(p)
	if n > 0 {
		_, _ = t.copy.Write(p[:n])
	}
	if errors.Is(err, io.EOF) && !t.ended {
		t.ended = true
		t.done()
	}
	return n, err
}
