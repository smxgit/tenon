package jobs

import (
	"errors"
	"testing"

	"github.com/smxgit/tenon/internal/devhook"
)

func TestDevErrorKeepsItsText(t *testing.T) {
	err := devError(devhook.ErrConflict, errors.New("jobs: job 1 is done, not queued"))
	if !errors.Is(err, devhook.ErrConflict) || err.Error() != "jobs: job 1 is done, not queued" {
		t.Errorf("%v", err)
	}
}
