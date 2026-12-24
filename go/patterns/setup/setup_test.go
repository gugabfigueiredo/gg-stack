package setup

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

var errDenied = errors.New("access denied")

func TestUp(t *testing.T) {
	tt := []struct {
		name          string
		run           string
		place         *PlaceFake
		expectedLive  map[string]string
		expectedError string
	}{
		{
			name:         "nothing there yet - should create everything under the run",
			run:          "run-2",
			place:        &PlaceFake{Live: map[string]string{}},
			expectedLive: map[string]string{"db": "run-2", "queue": "run-2", "app": "run-2"},
		},
		{
			name:          "one exists already - should leave it and remove what this run created",
			run:           "run-2",
			place:         &PlaceFake{Live: map[string]string{"app": "run-1"}},
			expectedLive:  map[string]string{"app": "run-1"},
			expectedError: "create app: already exists",
		},
		{
			name:          "one exists without a mark - should leave it too",
			run:           "run-2",
			place:         &PlaceFake{Live: map[string]string{"queue": ""}},
			expectedLive:  map[string]string{"queue": ""},
			expectedError: "create queue: already exists",
		},
		{
			name:          "one can't be created - should remove what this run created",
			run:           "run-2",
			place:         &PlaceFake{Live: map[string]string{}, CreateErrors: map[string]error{"queue": errDenied}},
			expectedLive:  map[string]string{},
			expectedError: "create queue: access denied",
		},
		{
			name:          "created but the answer got lost - should remove that one too",
			run:           "run-2",
			place:         &PlaceFake{Live: map[string]string{}, LostAnswers: map[string]error{"queue": errDenied}},
			expectedLive:  map[string]string{},
			expectedError: "create queue: access denied",
		},
		{
			name: "undoing fails too - should return both and undo the rest",
			run:  "run-2",
			place: &PlaceFake{
				Live:         map[string]string{},
				CreateErrors: map[string]error{"app": errDenied},
				DeleteErrors: map[string]error{"queue": errDenied},
			},
			expectedLive:  map[string]string{"queue": "run-2"},
			expectedError: "create app: access denied\nundo: remove queue: access denied",
		},
		{
			name:          "no run id - should create nothing, because nobody could tell whose it is",
			place:         &PlaceFake{Live: map[string]string{}},
			expectedLive:  map[string]string{},
			expectedError: "run id is required",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			err := Up(context.Background(), tc.place, tc.run, []string{"db", "queue", "app"})
			assert.Equal(t, tc.expectedError, text(err))
			assert.Equal(t, tc.expectedLive, tc.place.Live)
		})
	}
}

func TestUp_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	place := &PlaceFake{Live: map[string]string{}, OnCreate: map[string]func(){"queue": cancel}}
	err := Up(ctx, place, "run-2", []string{"db", "queue", "app"})
	assert.EqualError(t, err, "create app: context canceled")
	assert.Empty(t, place.Live)
}

func TestDown(t *testing.T) {
	tt := []struct {
		name            string
		run             string
		place           *PlaceFake
		expectedLive    map[string]string
		expectedDeleted []string
		expectedError   string
	}{
		{
			name:            "all from this run - should remove the last one first",
			run:             "run-2",
			place:           &PlaceFake{Live: map[string]string{"db": "run-2", "queue": "run-2", "app": "run-2"}},
			expectedLive:    map[string]string{},
			expectedDeleted: []string{"app", "queue", "db"},
		},
		{
			name:            "some gone already - should remove the rest",
			run:             "run-2",
			place:           &PlaceFake{Live: map[string]string{"db": "run-2"}},
			expectedLive:    map[string]string{},
			expectedDeleted: []string{"db"},
		},
		{
			name:            "gone between looking and removing - should count as removed",
			run:             "run-2",
			place:           &PlaceFake{Live: map[string]string{"db": "run-2"}, DeleteErrors: map[string]error{"db": ErrNotFound}},
			expectedLive:    map[string]string{"db": "run-2"},
			expectedDeleted: []string{"db"},
		},
		{
			name:            "another run's and an unmarked one - should leave both, say so and remove its own",
			run:             "run-2",
			place:           &PlaceFake{Live: map[string]string{"db": "run-2", "queue": "run-1", "app": ""}},
			expectedLive:    map[string]string{"queue": "run-1", "app": ""},
			expectedDeleted: []string{"db"},
			expectedError:   "remove app: belongs to someone else\nremove queue: belongs to someone else",
		},
		{
			name:            "one can't be removed - should go on with the others",
			run:             "run-2",
			place:           &PlaceFake{Live: map[string]string{"db": "run-2", "app": "run-2"}, DeleteErrors: map[string]error{"app": errDenied}},
			expectedLive:    map[string]string{"app": "run-2"},
			expectedDeleted: []string{"app", "db"},
			expectedError:   "remove app: access denied",
		},
		{
			name:          "nobody can say whose it is - should leave it",
			run:           "run-2",
			place:         &PlaceFake{Live: map[string]string{"db": "run-2"}, CreatedByErrors: map[string]error{"db": errDenied}},
			expectedLive:  map[string]string{"db": "run-2"},
			expectedError: "find out who created db: access denied",
		},
		{
			name:          "no run id - should not take what is unmarked for its own",
			place:         &PlaceFake{Live: map[string]string{"db": ""}},
			expectedLive:  map[string]string{"db": ""},
			expectedError: "run id is required",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			err := Down(context.Background(), tc.place, tc.run, []string{"db", "queue", "app"})
			assert.Equal(t, tc.expectedError, text(err))
			assert.Equal(t, tc.expectedLive, tc.place.Live)
			assert.Equal(t, tc.expectedDeleted, tc.place.DeleteCalledWith)
		})
	}
}

type PlaceFake struct {
	Live             map[string]string
	OnCreate         map[string]func()
	CreateErrors     map[string]error
	LostAnswers      map[string]error
	CreatedByErrors  map[string]error
	DeleteErrors     map[string]error
	DeleteCalledWith []string
}

func (f *PlaceFake) Create(ctx context.Context, name, run string) error {
	if err := errors.Join(ctx.Err(), f.CreateErrors[name]); err != nil {
		return err
	}
	if _, ok := f.Live[name]; ok {
		return ErrExists
	}
	f.Live[name] = run
	if after := f.OnCreate[name]; after != nil {
		after()
	}
	return f.LostAnswers[name]
}

func (f *PlaceFake) CreatedBy(ctx context.Context, name string) (string, error) {
	if err := errors.Join(ctx.Err(), f.CreatedByErrors[name]); err != nil {
		return "", err
	}
	run, ok := f.Live[name]
	if !ok {
		return "", ErrNotFound
	}
	return run, nil
}

func (f *PlaceFake) Delete(ctx context.Context, name string) error {
	f.DeleteCalledWith = append(f.DeleteCalledWith, name)
	if err := errors.Join(ctx.Err(), f.DeleteErrors[name]); err != nil {
		return err
	}
	delete(f.Live, name)
	return nil
}
