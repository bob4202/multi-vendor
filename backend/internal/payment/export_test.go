package payment

import "context"

// ClaimJobs runs one round of the job worker, so tests don't wait for its
// ticker.
func (s *Service) ClaimJobs(ctx context.Context) error { return s.claimJobs(ctx) }
