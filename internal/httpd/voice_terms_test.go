// POST /voice/stt's hint words (voice_terms.go), end to end against the fake ElevenLabs: they are
// gathered from the names and the target's conversation, sent as `keyterms`, never logged, and
// dropped for one retry when ElevenLabs refuses them.

package httpd

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/orch"
	"github.com/jclement/crowsnest/internal/projects"
	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/voice"
	"github.com/jclement/crowsnest/internal/voice/voicetest"
)

// termsHarness: the conversation harness with talk mode on, whose orchestrator talked about
// Barreleye, and an agent the human named.
func termsHarness(t *testing.T) (*conversationHarness, *voicetest.Server) {
	t.Helper()
	c := newConversationHarness(t)
	lines := `{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"The Barreleye build is green; autotun forwards it."}]}}
{"type":"user","uuid":"u8","message":{"role":"user","content":"[crowsnest answer q_3] yes, use the Barrelhouse one"}}
{"type":"user","uuid":"u9","message":{"role":"user","content":"[crowsnest voice: transcribed speech, may contain mis-hearings]\nis the Barrel Eye build ok"}}
`
	file, err := os.OpenFile(c.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(lines); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SetKV(context.Background(), "agents.names", `{"orchestrator":"Marvin"}`); err != nil {
		t.Fatal(err)
	}
	fake := voicetest.New(t, "ship the release")
	client, err := voice.NewClient(voice.ClientOptions{BaseURL: fake.URL, APIKey: voicetest.Key, VoiceID: "voice123"})
	if err != nil {
		t.Fatal(err)
	}
	c.server.deps.Voice = voice.NewService(voice.Options{Client: client, Logger: c.server.deps.Logger})
	c.server.deps.AgentNames = db
	return c, fake
}

func (c *conversationHarness) dictate(t *testing.T, query string) {
	t.Helper()
	r := audioRequest("audio/webm", []byte("fake-opus"))
	r.URL.RawQuery = query
	response := c.do(r)
	if response.Code != http.StatusOK {
		t.Fatalf("stt: %d %s", response.Code, response.Body)
	}
	if got := decodeData[STTResponse](t, response.Body.Bytes()); got.Text != "ship the release" {
		t.Fatalf("text %q", got.Text)
	}
}

func TestSTTSendsKeytermsFromTheConversation(t *testing.T) {
	c, fake := termsHarness(t)
	c.dictate(t, "target="+orch.Name)
	sent := fake.Requests()[0]
	t.Logf("request body:\n%s", sent.Body)
	for _, want := range []string{"crowsnest", "Marvin", "Barreleye"} {
		if !slices.Contains(sent.Keyterms, want) {
			t.Errorf("%q is not among the keyterms %q", want, sent.Keyterms)
		}
	}
	if slices.Contains(sent.Keyterms, "Barrel") || slices.Contains(sent.Keyterms, "Barrelhouse") {
		t.Errorf("a dictated message or answer became a hint: %q", sent.Keyterms)
	}
	if logs := c.logs.String(); strings.Contains(logs, "Barrel") || strings.Contains(logs, "Marvin") {
		t.Errorf("the log holds keyterms or transcript text: %s", logs)
	}
}

func TestSTTWithoutAKnownTargetStillSendsNames(t *testing.T) {
	c, fake := termsHarness(t)
	for _, query := range []string{"", "target=nobody", "target=%20bad%20"} {
		c.dictate(t, query)
	}
	for _, sent := range fake.Requests() {
		if !slices.Contains(sent.Keyterms, "Marvin") || slices.Contains(sent.Keyterms, "Barreleye") {
			t.Errorf("keyterms %q", sent.Keyterms)
		}
	}
}

func TestSTTKeytermsIncludeProjectNamesAndJobTitles(t *testing.T) {
	c, fake := termsHarness(t)
	db, err := store.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projectService := projects.New(projects.Options{Store: db, Home: t.TempDir()})
	if _, err := db.InsertProject(context.Background(), store.ProjectRecord{Slug: "meat-prompt", Name: "Meat Prompt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertJob(context.Background(), store.JobRecord{Title: "Wire the Earshot relay", State: "done"}); err != nil {
		t.Fatal(err)
	}
	c.server.deps.Projects = projectService
	c.server.deps.Jobs = jobs.New(jobs.Options{Store: db, Herdr: c.fake, Synchronous: true})
	c.dictate(t, "")
	sent := fake.Requests()[0].Keyterms
	for _, want := range []string{"Meat Prompt", "meat-prompt", "Earshot"} {
		if !slices.Contains(sent, want) {
			t.Errorf("%q is not among the keyterms %q", want, sent)
		}
	}
}

func TestSTTKeytermsLeaveOutAPanesScreen(t *testing.T) {
	c, fake := termsHarness(t)
	_ = c.fake.SetScreen(c.codex, "codex> deploying Zanzibar now\n", "")
	c.dictate(t, "target=linter")
	if sent := fake.Requests()[0].Keyterms; slices.Contains(sent, "Zanzibar") {
		t.Errorf("screen text became a hint: %q", sent)
	}
}

func TestSTTRetriesWithoutRefusedKeyterms(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusForbidden} {
		c, fake := termsHarness(t)
		fake.RefuseKeyterms(status)
		c.dictate(t, "target="+orch.Name)
		sent := fake.Requests()
		if len(sent) != 2 || len(sent[0].Keyterms) == 0 || len(sent[1].Keyterms) != 0 || sent[1].FileBytes == 0 {
			t.Fatalf("%d: requests %+v", status, sent)
		}
		if logs := c.logs.String(); strings.Contains(logs, "Barrel") || strings.Contains(logs, "Marvin") {
			t.Errorf("%d: the log holds keyterms: %s", status, logs)
		}
	}
}

func TestSTTDoesNotRetryWhatKeytermsCannotCause(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusUnauthorized, http.StatusInternalServerError} {
		c, fake := termsHarness(t)
		fake.FailWith(status)
		if response := c.do(audioRequest("audio/webm", []byte("fake-opus"))); response.Code == http.StatusOK {
			t.Fatalf("%d: %d", status, response.Code)
		}
		if sent := len(fake.Requests()); sent != 1 {
			t.Errorf("%d: %d requests", status, sent)
		}
	}
}
