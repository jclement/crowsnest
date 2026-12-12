package jobs

import (
	"context"
	"fmt"
	"net"
	"time"
)

// PublishPreview only accepts an existing job in an instance-owned VM. Bind a
// distinct loopback port so cleanup never removes a user's independent mapping.
func (s *Service) PublishPreview(ctx context.Context, id string, port int) (int, func(), error) {
	job, err := s.Get(ctx, id)
	if err != nil {
		return 0, nil, err
	}
	cfg := s.opts.Sandbox
	if cfg == nil || !job.Sandbox || job.SandboxName == "" || job.SandboxName != cfg.Names.Project(job.ProjectID) || port < 1024 || port > 65535 {
		return 0, nil, invalid("wait for the project VM to start")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, nil, err
	}
	host := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	spec := fmt.Sprintf("127.0.0.1:%d:%d/tcp4", host, port)
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err = cfg.Run(call, "port", "publish", job.SandboxName, spec); err != nil {
		return 0, nil, fmt.Errorf("publishing VM port: %w", err)
	}
	return host, func() {
		remove, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := cfg.Run(remove, "port", "unpublish", job.SandboxName, spec); err != nil {
			s.opts.Logger.Warn("removing preview", "vm", job.SandboxName, "error", err)
		}
	}, nil
}
