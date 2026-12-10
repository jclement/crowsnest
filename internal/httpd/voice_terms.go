// What POST /voice/stt hints to the speech-to-text service (voice.Keyterms): the names crowsnest
// knows and the recent words of the conversation the dictation goes into. Everything here is
// best effort: a source that cannot be read is left out, and nothing read here is logged.

package httpd

import (
	"context"
	"time"

	"github.com/jclement/crowsnest/internal/agentnames"
	"github.com/jclement/crowsnest/internal/transcript"
	"github.com/jclement/crowsnest/internal/voice"
)

const (
	// keytermsTimeout bounds gathering the hints, so a slow herdr cannot hold up dictation.
	keytermsTimeout = 2 * time.Second
	// keytermMessages is how many of the conversation's latest messages are read for words, and
	// keytermPage how far back to look for them past tool calls and thinking.
	keytermMessages = 10
	keytermPage     = 200
	// keytermJobs is how many of the newest jobs' titles are read.
	keytermJobs = 20
	// keytermPaneBytes is how much of a pane's text is read when there is no transcript.
	keytermPaneBytes = 4 << 10
)

// voiceKeyterms are the hint words for a recording that goes to target ("" when unknown).
func (s *Server) voiceKeyterms(ctx context.Context, target string) []string {
	ctx, cancel := context.WithTimeout(ctx, keytermsTimeout)
	defer cancel()
	sources := voice.KeytermSources{Names: []string{"crowsnest"}, Messages: s.recentMessages(ctx, target)}
	for _, name := range agentnames.All(ctx, s.deps.AgentNames) {
		sources.Names = append(sources.Names, name)
	}
	if s.deps.Projects != nil {
		if projects, err := s.deps.Projects.List(ctx, false); err == nil {
			for _, project := range projects {
				sources.Names = append(sources.Names, project.Name, project.Slug)
			}
		}
	}
	if s.deps.Jobs != nil {
		if jobs, err := s.deps.Jobs.List(ctx, nil); err == nil {
			for _, job := range jobs[:min(len(jobs), keytermJobs)] {
				sources.Titles = append(sources.Titles, job.Title)
			}
		}
	}
	return voice.Keyterms(sources)
}

// recentMessages is the text of the latest messages of target's conversation, oldest first: what
// the human typed and what the agent said. Dictated messages are left out, so a mis-hearing does
// not become a hint for the next one; so are pokes and slash commands, which are boilerplate.
func (s *Server) recentMessages(ctx context.Context, target string) []string {
	if target == "" || s.deps.Conversations == nil {
		return nil
	}
	page, err := s.deps.Conversations.Messages(ctx, target, "", keytermPage)
	if err != nil {
		return nil
	}
	var texts []string
	for i := len(page.Messages) - 1; i >= 0 && len(texts) < keytermMessages; i-- {
		switch message := page.Messages[i]; message.Kind {
		case transcript.KindAssistant:
			texts = append([]string{message.Text}, texts...)
		case transcript.KindUser:
			if message.Tag == "" || message.Tag == transcript.TagAnswer {
				texts = append([]string{message.Text}, texts...)
			}
		case transcript.KindPane:
			texts = append([]string{message.Text[max(0, len(message.Text)-keytermPaneBytes):]}, texts...)
		}
	}
	return texts
}
