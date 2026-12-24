package copying

import (
	"context"
	"fmt"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/longrun"
)

// BusyError means the storage takes nothing more until Wait has passed.
type BusyError struct {
	Wait time.Duration
}

func (e *BusyError) Error() string {
	return fmt.Sprintf("storage busy, wait %s", e.Wait)
}

// Storage copies the file that follows after, and returns its name, or none past the last file.
// Copying a file again replaces the copy.
type Storage interface {
	CopyNext(ctx context.Context, folder, after string) (file string, err error)
}

// Folder is how far a folder got: its Progress is the last file copied.
type Folder = longrun.Task[string]

// WorkflowID allows one running copy per library.
func WorkflowID(library string) string {
	return fmt.Sprintf("library:%s:copy", library)
}
