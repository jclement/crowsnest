// Tests for Settings → Voice's key routes (DESIGN.md 13.6) against the fake ElevenLabs: a key is
// tested, kept and used at once, removed, refused when ElevenLabs refuses it, read-only when the
// configuration gives it, and never returned or logged.

package httpd

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/voice"
	"github.com/jclement/crowsnest/internal/voice/voicetest"
)

// keyHarness: auth on, a voice service with no key that may take one from the app.
func keyHarness(t *testing.T) (*harness, *voicetest.Server, *http.Cookie) {
	t.Helper()
	fake := voicetest.New(t, "ship the release")
	connect := func(key string) (*voice.Client, error) {
		return voice.NewClient(voice.ClientOptions{BaseURL: fake.URL, APIKey: key, VoiceID: "voice123"})
	}
	service := voice.NewService(voice.Options{DefaultVoice: "voice123", Keys: voice.KeyOptions{File: filepath.Join(t.TempDir(), "x.elevenlabs-key"), Connect: connect}})
	h := newHarness(t, harnessOptions{voice: service})
	return h, fake, h.login()
}

func keyBody(key string) string { return `{"key":"` + key + `"}` }

func TestVoiceKeyTurnsTalkModeOnAndOffWithoutARestart(t *testing.T) {
	h, fake, cookie := keyHarness(t)
	var seen []string
	do := func(r *http.Request) (int, string) {
		response := h.do(withCookie(r, cookie))
		seen = append(seen, response.Body.String())
		return response.Code, response.Body.String()
	}

	if code, _ := do(request(http.MethodGet, "/api/v1/voice/settings", "")); code != http.StatusNotFound {
		t.Fatalf("settings before a key: %d", code)
	}
	if got := decodeData[MeResponse](t, h.do(withCookie(request(http.MethodGet, "/api/v1/auth/me", ""), cookie)).Body.Bytes()); got.Features.Voice {
		t.Fatal("features.voice before a key")
	}
	code, body := do(request(http.MethodGet, "/api/v1/voice/key", ""))
	if status := decodeData[voice.KeyStatus](t, []byte(body)); code != http.StatusOK || status.Set || !status.Editable {
		t.Fatalf("status before: %d %s", code, body)
	}

	code, body = do(request(http.MethodPut, "/api/v1/voice/key", keyBody(voicetest.Key)))
	if status := decodeData[voice.KeyStatus](t, []byte(body)); code != http.StatusOK || !status.Set || status.Source != voice.KeySourceSettings {
		t.Fatalf("set: %d %s", code, body)
	}
	if code, body := do(request(http.MethodGet, "/api/v1/voice/settings", "")); code != http.StatusOK {
		t.Fatalf("settings after the key: %d %s", code, body)
	}
	if got := decodeData[MeResponse](t, h.do(withCookie(request(http.MethodGet, "/api/v1/auth/me", ""), cookie)).Body.Bytes()); !got.Features.Voice {
		t.Fatal("features.voice off after the key was set")
	}
	if code, body := do(audioRequest("audio/webm", []byte("a"))); code != http.StatusOK || !strings.Contains(body, "ship the release") {
		t.Fatalf("stt with the new key: %d %s", code, body)
	}
	last := fake.Requests()[len(fake.Requests())-1]
	if last.APIKey != voicetest.Key {
		t.Fatal("ElevenLabs was not called with the key set in Settings")
	}

	if code, body := do(request(http.MethodDelete, "/api/v1/voice/key", "")); code != http.StatusOK || decodeData[voice.KeyStatus](t, []byte(body)).Set {
		t.Fatalf("remove: %d %s", code, body)
	}
	if code, _ := do(request(http.MethodGet, "/api/v1/voice/settings", "")); code != http.StatusNotFound {
		t.Fatalf("settings after remove: %d", code)
	}
	assertNoKey(t, h, seen...)
}

func TestVoiceKeyRefusedByElevenLabsIsNotKept(t *testing.T) {
	h, _, cookie := keyHarness(t)
	wrong := "sk_wrong_key_0123456789abcdef"
	response := h.do(withCookie(request(http.MethodPut, "/api/v1/voice/key", keyBody(wrong)), cookie))
	if response.Code != http.StatusUnprocessableEntity || decodeError(t, response).Code != codeVoiceUpstream {
		t.Fatalf("refused key: %d %s", response.Code, response.Body)
	}
	if strings.Contains(response.Body.String(), wrong) || strings.Contains(h.logs.String(), wrong) {
		t.Fatal("the refused key was echoed or logged")
	}
	assertNoKey(t, h, response.Body.String()) // nor ElevenLabs' error body, which quotes a key
	if status := decodeData[voice.KeyStatus](t, h.do(withCookie(request(http.MethodGet, "/api/v1/voice/key", ""), cookie)).Body.Bytes()); status.Set {
		t.Fatal("a refused key turned talk mode on")
	}
	bad := h.do(withCookie(request(http.MethodPut, "/api/v1/voice/key", keyBody("nope")), cookie))
	if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), "nope") {
		t.Fatalf("malformed key: %d %s", bad.Code, bad.Body)
	}
}

func TestVoiceKeyNeedsASessionAndSameOrigin(t *testing.T) {
	h, fake, cookie := keyHarness(t)
	if response := h.do(request(http.MethodPut, "/api/v1/voice/key", keyBody(voicetest.Key))); response.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d", response.Code)
	}
	if response := h.do(request(http.MethodGet, "/api/v1/voice/key", "")); response.Code != http.StatusUnauthorized {
		t.Errorf("status without a session: %d", response.Code)
	}
	cross := withCookie(request(http.MethodPut, "/api/v1/voice/key", keyBody(voicetest.Key)), cookie)
	cross.Header.Set("Origin", "http://evil.example")
	if response := h.do(cross); response.Code != http.StatusForbidden {
		t.Errorf("cross-site set: %d", response.Code)
	}
	noHeader := withCookie(request(http.MethodDelete, "/api/v1/voice/key", ""), cookie)
	noHeader.Header.Del("X-Crowsnest")
	if response := h.do(noHeader); response.Code != http.StatusForbidden {
		t.Errorf("remove without X-Crowsnest: %d", response.Code)
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("a refused request tested a key")
	}
}

func TestAConfiguredVoiceKeyIsReadOnlyInSettings(t *testing.T) {
	h, _, _, cookie := voiceHarness(t) // a key given by the configuration
	status := decodeData[voice.KeyStatus](t, h.do(withCookie(request(http.MethodGet, "/api/v1/voice/key", ""), cookie)).Body.Bytes())
	if !status.Set || status.Editable || status.Source == voice.KeySourceSettings {
		t.Fatalf("status %+v", status)
	}
	for _, r := range []*http.Request{
		request(http.MethodPut, "/api/v1/voice/key", keyBody(voicetest.Key)),
		request(http.MethodDelete, "/api/v1/voice/key", ""),
	} {
		if response := h.do(withCookie(r, cookie)); response.Code != http.StatusConflict {
			t.Errorf("%s over a configured key: %d %s", r.Method, response.Code, response.Body)
		}
	}
}

func TestVoiceKeyRoutesWithoutAVoiceService(t *testing.T) {
	h := newHarness(t, harnessOptions{noAuth: true})
	if response := h.do(request(http.MethodGet, "/api/v1/voice/key", "")); response.Code != http.StatusNotFound {
		t.Fatalf("no service: %d", response.Code)
	}
}
