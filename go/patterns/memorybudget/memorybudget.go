package memorybudget

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"golang.org/x/sync/semaphore"
)

var ErrOverShare = errors.New("job needs more memory than its share")

// Budget is the memory that all jobs of one kind may take together.
type Budget struct {
	share  int64
	shares *semaphore.Weighted
}

// New divides total bytes into shares; a share is the most that one job may take.
// Count bytes as they are in memory, where decoded data is often several times larger than what was sent.
func New(total, share int64) (*Budget, error) {
	if share <= 0 || share > total {
		return nil, fmt.Errorf("share must be between 1 and the total of %d bytes, got %d", total, share)
	}
	return &Budget{share: share, shares: semaphore.NewWeighted(total)}, nil
}

// Do waits until a whole share is free, then runs the job with it.
// Nothing the job read may be kept after it returns, or the budget no longer counts it.
func (b *Budget) Do(ctx context.Context, job func(context.Context, *Share) error) error {
	if err := b.shares.Acquire(ctx, b.share); err != nil {
		return fmt.Errorf("wait for %d bytes of memory: %w", b.share, err)
	}
	defer b.shares.Release(b.share)
	return job(ctx, &Share{size: b.share})
}

// Share is what one job may take.
type Share struct {
	size int64
	used atomic.Int64
}

// Take counts bytes the job is about to hold, and fails once they are more than its share.
func (s *Share) Take(bytes int64) error {
	if used := s.used.Add(bytes); used > s.size {
		return fmt.Errorf("%w: %d of %d bytes", ErrOverShare, used, s.size)
	}
	return nil
}
