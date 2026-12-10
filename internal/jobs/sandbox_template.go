package jobs

import "context"

// preparedTemplate is the project's prepared toolchain template, or "" (step 9 fills it in).
func (s *Service) preparedTemplate(_ context.Context, _ int64, _ sandboxSettings) string { return "" }
