// One job per browser request (R11, Opus N-B4): the New job form sends an Idempotency-Key with
// each create, the same key for a retry of the same submit. A double tap, a retry after a
// timeout, or a request the browser sent while the reply was lost all name the key the first one
// did, and get the first one's job back instead of a second paid job. A request that arrives
// while the first is still creating waits for it.

package httpd

import (
	"context"
	"sync"

	"github.com/jclement/crowsnest/internal/jobs"
)

// maxCreateKeys is how many create keys are remembered (an in-process memory: a restart
// forgets them, which a person cannot retry across in practice).
const maxCreateKeys = 256

// maxCreateKeyLen bounds a key; a longer one is refused, not trimmed into another's.
const maxCreateKeyLen = 128

// jobCreates remembers creates by key.
type jobCreates struct {
	mu    sync.Mutex
	order []string
	byKey map[string]*createCall
}

// createCall is one create in flight or done: done closes when it ends; job is set when it
// succeeded.
type createCall struct {
	done chan struct{}
	job  *jobs.Job
}

// claim returns the call for key and whether the caller owns it (must create, then finish).
func (m *jobCreates) claim(key string) (*createCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if call, ok := m.byKey[key]; ok {
		return call, false
	}
	if m.byKey == nil {
		m.byKey = map[string]*createCall{}
	}
	call := &createCall{done: make(chan struct{})}
	m.byKey[key] = call
	m.order = append(m.order, key)
	for len(m.order) > maxCreateKeys {
		delete(m.byKey, m.order[0])
		m.order = m.order[1:]
	}
	return call, true
}

// finish ends an owned call: with a job, later requests with its key get that job; without one
// (the create failed), the key is forgotten so a retry tries again.
func (m *jobCreates) finish(key string, call *createCall, job *jobs.Job) {
	m.mu.Lock()
	call.job = job
	if job == nil && m.byKey[key] == call {
		delete(m.byKey, key)
		for i, k := range m.order {
			if k == key {
				m.order = append(m.order[:i], m.order[i+1:]...)
				break
			}
		}
	}
	m.mu.Unlock()
	close(call.done)
}

// once runs create at most once per key while it succeeds. It returns the job and whether it
// was created by this call (false: an earlier request with the key made it). An empty key always
// creates.
func (m *jobCreates) once(ctx context.Context, key string, create func() (jobs.Job, error)) (jobs.Job, bool, error) {
	if key == "" {
		job, err := create()
		return job, err == nil, err
	}
	for {
		call, owner := m.claim(key)
		if owner {
			job, err := create()
			if err != nil {
				m.finish(key, call, nil)
				return jobs.Job{}, false, err
			}
			m.finish(key, call, &job)
			return job, true, nil
		}
		select {
		case <-call.done:
		case <-ctx.Done():
			return jobs.Job{}, false, ctx.Err()
		}
		m.mu.Lock()
		job := call.job
		m.mu.Unlock()
		if job != nil {
			return *job, false, nil
		}
		// The first attempt failed and was forgotten: this request tries in its place.
	}
}
