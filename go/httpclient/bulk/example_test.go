package bulk_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/bulk"
)

func mailPostcards(postcards map[string]string, waiting []string, write bulk.Write[string]) error {
	result, err := bulk.Send(context.Background(), waiting, 2, write)
	for _, name := range result.Accepted {
		postcards[name] = "sent"
	}
	for _, rejection := range result.Rejected {
		postcards[rejection.Item] = "refused: " + rejection.Reason.Error()
	}
	for _, name := range result.Unknown {
		postcards[name] = "check before sending twice"
	}
	return err
}

func TestSend_InUse(t *testing.T) {
	answers := map[string]bulk.Result[string]{
		"ana": {
			Accepted: []string{"ana"},
			Rejected: []bulk.Rejection[string]{{Item: "ben", Reason: errors.New("no such address")}},
		},
		"cleo": {Accepted: []string{"cleo"}, Unprocessed: []string{"dan"}},
	}
	write := func(_ context.Context, batch []string) (bulk.Result[string], error) {
		answer, ok := answers[batch[0]]
		if !ok {
			return bulk.Result[string]{}, errors.New("no answer")
		}
		return answer, nil
	}
	waiting := []string{"ana", "ben", "cleo", "dan", "eve", "finn", "gus"}
	postcards := map[string]string{}
	for _, name := range waiting {
		postcards[name] = "waiting"
	}

	err := mailPostcards(postcards, waiting, write)

	assert.EqualError(t, err, "write batch: no answer")
	assert.Equal(t, map[string]string{
		"ana":  "sent",
		"ben":  "refused: no such address",
		"cleo": "sent",
		"dan":  "waiting",
		"eve":  "check before sending twice",
		"finn": "check before sending twice",
		"gus":  "waiting",
	}, postcards)
}
