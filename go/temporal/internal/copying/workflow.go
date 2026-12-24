package copying

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/longrun"
)

const maxCopies = 4

// CopyInput names the folders to copy. A run that continues as new passes on how far each one got.
type CopyInput struct {
	Folders         []Folder
	CheckpointEvery time.Duration
}

type CopyOutput struct {
	Folders []Folder
}

var copyOptions = workflow.ActivityOptions{
	StartToCloseTimeout: 2 * defaultTurnTime,
	HeartbeatTimeout:    2 * time.Minute,
	RetryPolicy: &temporal.RetryPolicy{
		InitialInterval:    5 * time.Second,
		BackoffCoefficient: 2,
		MaximumInterval:    5 * time.Minute,
		MaximumAttempts:    5,
	},
}

// CopyWorkflow copies every folder. One that fails says so in the output and doesn't stop the others.
func CopyWorkflow(ctx workflow.Context, input CopyInput) (CopyOutput, error) {
	opts := longrun.Options{Limit: maxCopies, CheckpointEvery: input.CheckpointEvery}
	folders, err := longrun.Run(workflow.WithActivityOptions(ctx, copyOptions), input.Folders, opts, copyFiles)
	if err != nil {
		return CopyOutput{}, err
	}
	if longrun.Unfinished(folders) {
		input.Folders = folders
		return CopyOutput{}, workflow.NewContinueAsNewError(ctx, CopyWorkflow, input)
	}
	return CopyOutput{Folders: folders}, nil
}

func copyFiles(ctx workflow.Context, folder Folder) workflow.Future {
	var a *Activities
	return workflow.ExecuteActivity(ctx, a.CopyFiles, CopyFilesInput{Folder: folder.Name, After: folder.Progress})
}
