package memorybudget

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	tt := []struct {
		name          string
		total         int64
		share         int64
		expectedError error
	}{
		{
			name:  "share as large as the total - should run one job at a time",
			total: 10,
			share: 10,
		},
		{
			name:          "share larger than the total - should fail instead of waiting forever",
			total:         10,
			share:         11,
			expectedError: errors.New("share must be between 1 and the total of 10 bytes, got 11"),
		},
		{
			name:          "no share - should fail instead of running without a limit",
			total:         10,
			expectedError: errors.New("share must be between 1 and the total of 10 bytes, got 0"),
		},
		{
			name:          "nothing set - should fail instead of running without a limit",
			expectedError: errors.New("share must be between 1 and the total of 0 bytes, got 0"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			b, err := New(tc.total, tc.share)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedError == nil, b != nil)
		})
	}
}

func TestBudget_Do(t *testing.T) {
	errFailed := errors.New("job failed")

	tt := []struct {
		name          string
		takes         []int64
		jobError      error
		expectedError error
	}{
		{
			name:  "exactly its share - should run",
			takes: []int64{4, 6},
		},
		{
			name:          "one byte more - should fail and say how much it needed",
			takes:         []int64{4, 7},
			expectedError: fmt.Errorf("%w: 11 of 10 bytes", ErrOverShare),
		},
		{
			name:          "job fails - should return its error",
			jobError:      errFailed,
			expectedError: errFailed,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			b, err := New(10, 10)
			require.NoError(t, err)

			err = b.Do(context.Background(), func(_ context.Context, share *Share) error {
				for _, bytes := range tc.takes {
					if err := share.Take(bytes); err != nil {
						return err
					}
				}
				return tc.jobError
			})
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.True(t, b.shares.TryAcquire(10))
		})
	}
}

func TestBudget_Do_JobPanics(t *testing.T) {
	b, err := New(10, 10)
	require.NoError(t, err)
	assert.Panics(t, func() {
		_ = b.Do(context.Background(), func(context.Context, *Share) error { panic("bug") })
	})
	assert.True(t, b.shares.TryAcquire(10))
}

func TestBudget_Do_ManyAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, err := New(25, 10)
		require.NoError(t, err)

		start := time.Now()
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				assert.NoError(t, b.Do(t.Context(), func(context.Context, *Share) error {
					time.Sleep(time.Second)
					return nil
				}))
			})
		}
		wg.Wait()
		assert.Equal(t, 3*time.Second, time.Since(start))
	})
}

func TestBudget_Do_CallerLeavesWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, err := New(10, 10)
		require.NoError(t, err)
		require.True(t, b.shares.TryAcquire(10))
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		err = b.Do(ctx, func(context.Context, *Share) error {
			t.Error("job ran without its share")
			return nil
		})
		assert.EqualError(t, err, "wait for 10 bytes of memory: context deadline exceeded")
		b.shares.Release(10)
		assert.True(t, b.shares.TryAcquire(10))
	})
}
