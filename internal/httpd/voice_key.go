// The ElevenLabs key in Settings → Voice (DESIGN.md 13.6). These routes answer whether talk mode
// is on or off, because they are how it is turned on:
//
//	GET    /voice/key   {set, source, editable, locked?, file?}: never the key itself
//	PUT    /voice/key   {key} → tests it against ElevenLabs, keeps it, talk mode on; the same body
//	DELETE /voice/key   removes the key set here, talk mode off; the same body
//
// They need a session like every route, and PUT and DELETE pass the origin and X-Crowsnest checks
// every state-changing request does (middleware.go). The key travels only in PUT's body; it is
// never written to a log, echoed in an error, or returned.

package httpd

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/jclement/crowsnest/internal/voice"
)

// VoiceKeyRequest is the body of PUT /voice/key.
type VoiceKeyRequest struct {
	Key string `json:"key"`
}

func (s *Server) registerVoiceKeyRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/voice/key", s.requireAuth(s.requireVoiceService(s.handleVoiceKey)))
	mux.Handle("PUT /api/v1/voice/key", s.requireAuth(s.requireVoiceService(s.handleSetVoiceKey)))
	mux.Handle("DELETE /api/v1/voice/key", s.requireAuth(s.requireVoiceService(s.handleRemoveVoiceKey)))
}

// requireVoiceService answers 404 when the server was built without a voice service (tests).
func (s *Server) requireVoiceService(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Voice == nil {
			writeError(w, http.StatusNotFound, codeNotFound, "Talk mode is not available on this server.")
			return
		}
		next(w, r)
	})
}

func (s *Server) handleVoiceKey(w http.ResponseWriter, _ *http.Request) {
	writeData(w, http.StatusOK, s.deps.Voice.KeyStatus())
}

func (s *Server) handleSetVoiceKey(w http.ResponseWriter, r *http.Request) {
	var body VoiceKeyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, `Send JSON like {"key":"sk_…"}.`)
		return
	}
	if err := s.deps.Voice.SetKey(r.Context(), voiceSession(r), body.Key); err != nil {
		s.voiceKeyError(w, r, err)
		return
	}
	s.deps.Logger.Info("ElevenLabs key set in Settings", "client", clientIP(r))
	writeData(w, http.StatusOK, s.deps.Voice.KeyStatus())
}

func (s *Server) handleRemoveVoiceKey(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Voice.RemoveKey(); err != nil {
		s.voiceKeyError(w, r, err)
		return
	}
	s.deps.Logger.Info("ElevenLabs key removed in Settings", "client", clientIP(r))
	writeData(w, http.StatusOK, s.deps.Voice.KeyStatus())
}

// voiceKeyError says what to do about a key that was not taken. ElevenLabs' answer is reduced to
// its class, as everywhere in talk mode.
func (s *Server) voiceKeyError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, voice.ErrKeyFromConfig):
		writeError(w, http.StatusConflict, codeConflict, "The key is set by the server's configuration ("+s.deps.Voice.KeyStatus().Source+"); change it there.")
	case errors.Is(err, voice.ErrKeyLocked):
		message := s.deps.Voice.KeyStatus().Locked
		if message == "" {
			message = "This instance does not take an ElevenLabs key from the app."
		}
		writeError(w, http.StatusForbidden, codeForbidden, message)
	case errors.Is(err, voice.ErrKeyFormat):
		writeError(w, http.StatusBadRequest, codeValidation, "That does not look like an ElevenLabs API key; copy it again from elevenlabs.io (Developers → API keys).")
	case errors.Is(err, voice.ErrLimited):
		w.Header().Set("Retry-After", strconv.Itoa(int(voice.RetryAfter().Seconds())))
		writeError(w, http.StatusTooManyRequests, codeRateLimited, "Too many keys tried in the last minute; wait a moment and try again.")
	case errors.Is(err, voice.ErrUnauthorized):
		writeError(w, http.StatusUnprocessableEntity, codeVoiceUpstream, "ElevenLabs refused that key; nothing was saved. Check it, and that it may read voices, speak and transcribe.")
	case errors.Is(err, voice.ErrRateLimited):
		w.Header().Set("Retry-After", "30")
		writeError(w, http.StatusServiceUnavailable, codeVoiceUpstream, "ElevenLabs is rate limiting this account; nothing was saved. Try again in a minute.")
	case errors.Is(err, voice.ErrRejected), errors.Is(err, voice.ErrUnreachable):
		s.deps.Logger.Warn("testing an ElevenLabs key failed", "err", err) // APIError: status only
		writeError(w, http.StatusBadGateway, codeVoiceUpstream, "Could not check the key with ElevenLabs; nothing was saved. Try again shortly.")
	default:
		s.internalError(w, r, "changing the ElevenLabs key", err)
	}
}
