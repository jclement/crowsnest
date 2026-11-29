// Answer receipt (DESIGN.md 6.19): an answer typed into an agent is not the same as an answer
// the agent took in. Claude Code writes what it is given into its transcript (as a user message,
// or as an attachment when it joins a turn under way: takenMidTurn), so crowsnest looks there for the answer line (`[crowsnest answer q_7] …`): found, the
// question is received. This is also how an uncertain delivery is reconciled, without typing it
// twice: if the line is in the transcript, it arrived.

package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jclement/crowsnest/internal/store"
	"github.com/jclement/crowsnest/internal/transcript"
)

const (
	// receiptEvery is how often one job's transcript is searched for its answers.
	receiptEvery = 15 * time.Second
	// receiptReadBytes is how much of the transcript's end is searched.
	receiptReadBytes = 2 << 20
	// settledReceiptWindow is how long after its delivery an answer to a job that has finished is
	// still looked for in its transcript.
	settledReceiptWindow = time.Hour
)

// reconcileReceipts marks answers received when their line is in the asker's transcript.
func (s *Service) reconcileReceipts(ctx context.Context, r store.JobRecord) {
	if r.Engine != EngineClaude || r.ClaudeSessionID == "" || s.opts.Launch.ClaudeConfigDir == "" {
		return
	}
	id := FormatID(r.ID)
	watch := s.watchOf(id)
	now := s.opts.Now()
	if !watch.receiptAt.IsZero() && now.Sub(watch.receiptAt) < receiptEvery {
		return
	}
	watch.receiptAt = now
	pending, err := s.opts.Store.DeliveredUnreceived(ctx, id, 20)
	if err != nil || len(pending) == 0 {
		return
	}
	path, err := transcript.Locate(s.opts.Launch.ClaudeConfigDir, workDirOf(r), r.ClaudeSessionID)
	if err != nil {
		return
	}
	s.markReceived(ctx, id, pending, readTail(path, receiptReadBytes))
}

// reconcileSettledReceipts looks for the answers of jobs that left the live pass before their
// transcript was read: an agent that takes its answer, does the work and calls done inside one
// receipt interval (seen with haiku in e2e:claude: answered, done 10 s later, and the answer
// stayed "delivered" for good). Live jobs are the live pass's.
func (s *Service) reconcileSettledReceipts(ctx context.Context) {
	ids, err := s.opts.Store.JobsWithUnreceivedAnswers(ctx, s.opts.Now().Add(-settledReceiptWindow), superviseBatch)
	if err != nil {
		return
	}
	for _, id := range ids {
		numeric, err := ParseID(id)
		if err != nil {
			continue
		}
		r, err := s.opts.Store.GetJob(ctx, numeric)
		if err != nil || slices.Contains(liveStates, State(r.State)) {
			continue
		}
		s.reconcileReceipts(ctx, r)
	}
}

// markReceived marks each pending question received whose answer line is in body as the answer
// itself (R6-C12): an incoming user message (what crowsnest typed, as Claude Code records it,
// never the agent's own text or a tool's output) that starts with the question's header and was
// recorded no earlier than the question settled. Mentioning the marker anywhere else proves
// nothing.
func (s *Service) markReceived(ctx context.Context, jobID string, pending []int64, body []byte) {
	answers := answerLines(body)
	for _, questionID := range pending {
		question, err := s.opts.Store.GetQuestion(ctx, questionID)
		if err != nil || question.SettledAt.IsZero() {
			continue
		}
		if !answerSeen(answers, questionID, question.SettledAt) {
			continue
		}
		if fresh, err := s.opts.Store.MarkQuestionReceived(ctx, questionID, s.opts.Now()); err == nil && fresh {
			_ = s.Journal(ctx, jobID, EventQuestion, fmt.Sprintf("q_%d's answer was received: it is in the agent's conversation", questionID), map[string]any{"question": fmt.Sprintf("q_%d", questionID)})
			if s.opts.OnReceived != nil {
				s.opts.OnReceived(questionID)
			}
		}
	}
}

// answerLines are the incoming user messages of a transcript that carry crowsnest's answer
// header.
func answerLines(body []byte) []transcript.Message {
	normaliser := transcript.NewNormaliser()
	var out []transcript.Message
	for _, line := range bytes.Split(body, []byte("\n")) {
		for _, message := range normaliser.Line(line) {
			if message.Kind == transcript.KindUser && message.Tag == transcript.TagAnswer {
				out = append(out, message)
			}
		}
		if message, ok := takenMidTurn(line); ok {
			out = append(out, message)
		}
	}
	return out
}

// takenMidTurn reads an answer the agent took in during a turn. What is typed into a working agent
// waits in Claude Code's queue and joins the turn under way: the transcript records it then as an
// attachment of type queued_command, never as a user message (Claude Code 2.1.332), so its answer
// stayed "delivered" for good. The queue-operation lines before it are not proof: they say it is
// waiting, or was taken out again.
func takenMidTurn(line []byte) (transcript.Message, bool) {
	if !bytes.Contains(line, []byte(`"queued_command"`)) {
		return transcript.Message{}, false
	}
	var entry struct {
		Type       string    `json:"type"`
		Timestamp  time.Time `json:"timestamp"`
		Attachment struct {
			Type      string          `json:"type"`
			Prompt    json.RawMessage `json:"prompt"`
			Timestamp time.Time       `json:"timestamp"`
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Type != "attachment" || entry.Attachment.Type != "queued_command" {
		return transcript.Message{}, false
	}
	var text string
	if json.Unmarshal(entry.Attachment.Prompt, &text) != nil || !strings.HasPrefix(strings.TrimSpace(text), "[crowsnest answer ") {
		return transcript.Message{}, false // not text (a pasted image), or not an answer
	}
	at := entry.Timestamp
	if at.IsZero() {
		at = entry.Attachment.Timestamp
	}
	return transcript.Message{Kind: transcript.KindUser, Tag: transcript.TagAnswer, Text: text, At: at}, true
}

// answerSeen reports whether one of answers is question id's own line, recorded after it settled
// (settled times are whole seconds, so a second's slack).
func answerSeen(answers []transcript.Message, id int64, settled time.Time) bool {
	header := fmt.Sprintf("[crowsnest answer q_%d]", id)
	for _, message := range answers {
		if strings.HasPrefix(strings.TrimSpace(message.Text), header) && !message.At.Before(settled.Add(-time.Second)) {
			return true
		}
	}
	return false
}

// ReconcileAnswer looks for one question's answer in its asker's transcript now (the Inbox's
// "Check whether it arrived" for an uncertain delivery). It reports whether it is received.
func (s *Service) ReconcileAnswer(ctx context.Context, jobID string, questionID int64) (bool, error) {
	numeric, err := ParseID(jobID)
	if err != nil {
		return false, ErrNotFound
	}
	r, err := s.opts.Store.GetJob(ctx, numeric)
	if err != nil {
		return false, err
	}
	if r.Engine != EngineClaude || r.ClaudeSessionID == "" || s.opts.Launch.ClaudeConfigDir == "" {
		return false, invalid("crowsnest cannot read job %s's conversation, so it cannot tell; look in its terminal", jobID)
	}
	path, err := transcript.Locate(s.opts.Launch.ClaudeConfigDir, workDirOf(r), r.ClaudeSessionID)
	if err != nil {
		return false, invalid("job %s's conversation file was not found; look in its terminal", jobID)
	}
	s.markReceived(ctx, jobID, []int64{questionID}, readTail(path, receiptReadBytes))
	receipt, err := s.opts.Store.GetQuestionReceipt(ctx, questionID)
	return err == nil && !receipt.ReceivedAt.IsZero(), err
}
