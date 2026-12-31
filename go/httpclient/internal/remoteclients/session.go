package remoteclients

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/sessionresolver"
)

const expiryWindow = 5 * time.Minute

var errNoTokens = &apierror.Error{
	Kind: apierror.ErrUnknown, Cause: errors.New("API returned an incomplete token pair"),
}

type Credentials struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// CredentialsStore runs change on a user's credentials and saves what it returns.
// It keeps the row locked meanwhile, so no other process can change them.
type CredentialsStore interface {
	Update(
		ctx context.Context,
		userID string,
		change func(context.Context, Credentials) (Credentials, error),
	) (Credentials, error)
}

type Exchanger interface {
	Exchange(ctx context.Context, refreshToken string) (remoteapi.Token, error)
}

type userSession struct {
	userID string
	store  CredentialsStore
	remote Exchanger
	now    func() time.Time
}

func (u *userSession) Resolve(ctx context.Context, rejected string) (sessionresolver.Session, error) {
	kept, err := u.store.Update(ctx, u.userID, func(ctx context.Context, stored Credentials) (Credentials, error) {
		if stored.AccessToken != rejected && u.now().Before(stored.ExpiresAt.Add(-expiryWindow)) {
			return stored, nil
		}
		return u.exchange(ctx, stored.RefreshToken)
	})
	if err != nil {
		return sessionresolver.Session{}, fmt.Errorf("session of user %s: %w", u.userID, err)
	}
	return sessionresolver.Session{Token: kept.AccessToken, ExpiresAt: kept.ExpiresAt}, nil
}

func (u *userSession) exchange(ctx context.Context, refreshToken string) (Credentials, error) {
	token, err := u.remote.Exchange(ctx, refreshToken)
	if err != nil {
		return Credentials{}, err
	}
	if token.AccessToken == "" || token.RefreshToken == "" {
		return Credentials{}, errNoTokens
	}
	return Credentials{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		ExpiresAt:    u.now().UTC().Add(time.Duration(token.ExpiresIn) * time.Second),
	}, nil
}
