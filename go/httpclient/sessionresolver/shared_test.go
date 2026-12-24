package sessionresolver

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestShared_Resolve(t *testing.T) {
	type result struct {
		session Session
		err     error
	}

	tt := []struct {
		name                      string
		resolver                  *ResolverStub
		rejected                  []string
		expectedOutput            []result
		expectedResolveCalledWith []string
	}{
		{
			name:                      "same token refused for everyone - should refresh once for all",
			resolver:                  &ResolverStub{ResolveOutputs: []Session{{Token: "two"}}},
			rejected:                  []string{"one", "one", "one"},
			expectedOutput:            []result{{session: Session{Token: "two"}}, {session: Session{Token: "two"}}, {session: Session{Token: "two"}}},
			expectedResolveCalledWith: []string{"one"},
		},
		{
			name:                      "refresh fails - should give everyone the reason",
			resolver:                  &ResolverStub{ResolveError: errDisconnected},
			rejected:                  []string{"one", "one"},
			expectedOutput:            []result{{err: errDisconnected}, {err: errDisconnected}},
			expectedResolveCalledWith: []string{"one"},
		},
		{
			name:                      "the shared answer is the token a caller had refused - should refresh again for that caller",
			resolver:                  &ResolverStub{ResolveOutputs: []Session{{Token: "one"}, {Token: "two"}}},
			rejected:                  []string{"", "one"},
			expectedOutput:            []result{{session: Session{Token: "one"}}, {session: Session{Token: "two"}}},
			expectedResolveCalledWith: []string{"", "one"},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				shared := Share(SlowResolver{Resolver: tc.resolver, delay: time.Second}, 0)
				output := make([]result, len(tc.rejected))
				for i, rejected := range tc.rejected {
					go func() {
						session, err := shared.Resolve(t.Context(), rejected)
						output[i] = result{session: session, err: err}
					}()
					synctest.Wait()
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				assert.Equal(t, tc.expectedOutput, output)
				assert.Equal(t, tc.expectedResolveCalledWith, tc.resolver.ResolveCalledWith)
			})
		})
	}
}

func TestShared_Resolve_FirstCallerGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resolver := &ResolverStub{ResolveOutputs: []Session{{Token: "two"}}}
		shared := Share(SlowResolver{Resolver: resolver, delay: time.Second}, 0)

		impatient, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		_, err := shared.Resolve(impatient, "one")
		assert.Equal(t, context.DeadlineExceeded, err)

		output, err := shared.Resolve(t.Context(), "one")
		assert.NoError(t, err)
		assert.Equal(t, Session{Token: "two"}, output)
		assert.Equal(t, []string{"one"}, resolver.ResolveCalledWith)
	})
}

func TestShared_Resolve_ResolverHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shared := Share(SlowResolver{Resolver: &ResolverStub{}, delay: time.Hour}, time.Second)
		_, err := shared.Resolve(t.Context(), "one")
		assert.Equal(t, context.DeadlineExceeded, err)
	})
}

type SlowResolver struct {
	Resolver

	delay time.Duration
}

func (s SlowResolver) Resolve(ctx context.Context, rejected string) (Session, error) {
	select {
	case <-ctx.Done():
		return Session{}, ctx.Err()
	case <-time.After(s.delay):
		return s.Resolver.Resolve(ctx, rejected)
	}
}
