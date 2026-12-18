package payment

import "context"

// ClaimJobs runs one round of the job worker, so tests don't wait for its
// ticker.
func (s *Service) ClaimJobs(ctx context.Context) error { return s.claimJobs(ctx) }

// ReconcileOnce runs one round of the reconcile loop.
func (s *Service) ReconcileOnce(ctx context.Context) error { return s.reconcileOnce(ctx) }

// ApplyConnectEvent applies one event about one shop account, as the
// Connect webhook does after checking the signature.
func (s *Service) ApplyConnectEvent(ctx context.Context, provider string, ce ConnectEvent) error {
	return s.applyConnectEvent(ctx, provider, ce)
}
