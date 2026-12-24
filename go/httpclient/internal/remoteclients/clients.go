package remoteclients

import (
	"errors"
	"net/http"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/retrypolicy"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/sessionresolver"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/sharedpacer"
)

const (
	defaultReplicas = 1
	resolveTimeout  = 30 * time.Second
)

var (
	ErrReconnect  = errors.New("user has to connect again")
	ErrNotAllowed = errors.New("user may not do this")
)

// Options describes our side: where the API is, how many of our processes share its limit,
// and whether a request is worth repeating. Leave Retry out when something above already repeats the work.
type Options struct {
	BaseURL  string
	Replicas int
	Retry    retrypolicy.Policy
	Now      func() time.Time
}

// Clients hands out one client per user, all of them on the same pacer.
type Clients struct {
	store CredentialsStore
	paced *sharedpacer.Transport
	opts  Options
}

func NewClients(store CredentialsStore, opts Options) *Clients {
	if opts.Replicas <= 0 {
		opts.Replicas = defaultReplicas
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	interval := time.Second * time.Duration(opts.Replicas) / remoteapi.RequestsPerSecondForAllCallers
	pacer := sharedpacer.NewPacer(sharedpacer.Options{Interval: interval})
	return &Clients{
		store: store,
		paced: sharedpacer.NewTransport(nil, pacer, remoteapi.Throttled),
		opts:  opts,
	}
}

func (c *Clients) ForUser(userID string) *remoteapi.Client {
	user := &userSession{
		userID: userID,
		store:  c.store,
		remote: remoteapi.NewClient(remoteapi.Options{BaseURL: c.opts.BaseURL, Transport: c.paced}),
		now:    c.opts.Now,
	}
	session := sessionresolver.NewTransport(
		retrypolicy.NewTransport(c.paced, c.opts.Retry),
		sessionresolver.Share(user, resolveTimeout),
		sessionresolver.Options{Refused: remoteapi.Refused},
	)
	return remoteapi.NewClient(remoteapi.Options{
		BaseURL:   c.opts.BaseURL,
		Transport: session,
		Classify:  meaningForUs,
	})
}

func meaningForUs(refusal *apierror.Error) error {
	switch {
	case refusal.Code == "access_withdrawn":
		// WHY: the token still works, but only connecting again brings back what the user took away.
		return ErrReconnect
	case refusal.Status == http.StatusForbidden:
		return ErrNotAllowed
	}
	return nil
}
