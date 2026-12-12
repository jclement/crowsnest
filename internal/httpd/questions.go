// The Inbox's questions (DESIGN.md sections 8 and 10): list, read, answer and cancel from the
// browser, plus the badge count. Every route needs a session; the answer and the cancel are
// non-GET, so the origin check and the X-Crowsnest header (middleware.go) guard them against
// cross-site requests like every other state change.

package httpd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jclement/crowsnest/internal/attach"
	"github.com/jclement/crowsnest/internal/journal"
	"github.com/jclement/crowsnest/internal/questions"
)

// maxAnswerBody caps an answer: a few keys and a note.
const maxAnswerBody = 16 << 10

func (s *Server) registerQuestionRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/questions", s.requireAuth(http.HandlerFunc(s.handleQuestionList)))
	mux.Handle("GET /api/v1/questions/{id}", s.requireAuth(http.HandlerFunc(s.handleQuestionGet)))
	mux.Handle("POST /api/v1/questions/{id}/answer", s.requireAuth(http.HandlerFunc(s.handleQuestionAnswer)))
	mux.Handle("DELETE /api/v1/questions/{id}", s.requireAuth(http.HandlerFunc(s.handleQuestionCancel)))
	mux.Handle("GET /api/v1/inbox/summary", s.requireAuth(http.HandlerFunc(s.handleInboxSummary)))
}

// questionService returns the service, or answers 503 when this server has none.
func (s *Server) questionService(w http.ResponseWriter) *questions.Service {
	if s.deps.Questions == nil {
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "Questions are not available on this server.")
	}
	return s.deps.Questions
}

func (s *Server) handleQuestionList(w http.ResponseWriter, r *http.Request) {
	service := s.questionService(w)
	if service == nil {
		return
	}
	list, err := service.List(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		s.writeQuestionError(w, r, err)
		return
	}
	writeList(w, list, ListMeta{Total: len(list)})
}

func (s *Server) handleQuestionGet(w http.ResponseWriter, r *http.Request) {
	service := s.questionService(w)
	if service == nil {
		return
	}
	question, err := service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeQuestionError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, question)
}

func (s *Server) handleQuestionAnswer(w http.ResponseWriter, r *http.Request) {
	service := s.questionService(w)
	if service == nil {
		return
	}
	var answer questions.AnswerInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAnswerBody)).Decode(&answer); err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, "Send JSON with answer_value and answer_note.")
		return
	}
	delivered, ok := s.answerAttachments(w, r, service, answer.Attachments)
	if !ok {
		return
	}
	question, err := service.Answer(r.Context(), r.PathValue("id"), answer)
	if err != nil {
		if s.deps.Attachments != nil {
			s.deps.Attachments.Undeliver(context.WithoutCancel(r.Context()), delivered)
		}
		s.writeQuestionError(w, r, err)
		return
	}
	s.deps.Journal.Add(r.Context(), journal.KindAnswer, "You answered "+question.ID+": "+question.Title,
		map[string]any{"question": question.ID, "answer_value": answer.Value, "has_note": answer.Note != ""})
	writeData(w, http.StatusOK, question)
}

// answerAttachments copies the files sent with an answer into the asker's inbox (its job's, the
// orchestrator's, or its pane's), before the answer settles, so the line typed back can name
// them. ok is false when a response was written.
func (s *Server) answerAttachments(w http.ResponseWriter, r *http.Request, service *questions.Service, ids []string) ([]attach.Attachment, bool) {
	if len(ids) == 0 {
		return nil, true
	}
	question, err := service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeQuestionError(w, r, err)
		return nil, false
	}
	if question.Status != questions.StatusOpen {
		s.writeQuestionError(w, r, questions.ErrNotOpen)
		return nil, false
	}
	inbox := s.inboxForPane(r.Context(), question.SourcePane)
	if question.JobID != "" {
		if s.deps.Jobs != nil {
			job, err := s.deps.Jobs.Get(r.Context(), question.JobID)
			if err != nil {
				s.writeJobError(w, r, err)
				return nil, false
			}
			if job.Sandbox {
				writeError(w, http.StatusBadRequest, codeValidation, "The VM cannot read attached files. Paste the relevant text.")
				return nil, false
			}
		}
		inbox = s.inboxForJob(r.Context(), question.JobID)
	}
	return s.deliverAttachments(w, r, ids, inbox, attach.RoleAnswer, question.ID)
}

func (s *Server) handleQuestionCancel(w http.ResponseWriter, r *http.Request) {
	service := s.questionService(w)
	if service == nil {
		return
	}
	question, err := service.Cancel(r.Context(), r.PathValue("id"), false)
	if err != nil {
		s.writeQuestionError(w, r, err)
		return
	}
	s.deps.Journal.Add(r.Context(), journal.KindAnswer, "You cancelled "+question.ID+": "+question.Title, map[string]any{"question": question.ID, "cancelled": true})
	writeData(w, http.StatusOK, question)
}

func (s *Server) handleInboxSummary(w http.ResponseWriter, r *http.Request) {
	service := s.questionService(w)
	if service == nil {
		return
	}
	summary, err := service.Summary(r.Context())
	if err != nil {
		s.internalError(w, r, "counting open questions", err)
		return
	}
	writeData(w, http.StatusOK, summary)
}

func (s *Server) writeQuestionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case questions.IsValidation(err):
		writeError(w, http.StatusBadRequest, codeValidation, err.Error())
	case errors.Is(err, questions.ErrNotFound):
		writeError(w, http.StatusNotFound, codeNotFound, "No such question.")
	case errors.Is(err, questions.ErrNotOpen):
		writeError(w, http.StatusConflict, codeConflict, "This question was already answered, expired or cancelled.")
	default:
		s.internalError(w, r, "handling a question", err)
	}
}
