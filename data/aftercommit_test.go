package data

import (
	"context"
	"testing"
)

type nameDialect struct{ Dialect }

func (nameDialect) Name() string { return "sqlite" }

func TestAfterCommitWithoutTx(t *testing.T) {
	db := New(nil, nameDialect{})
	ran := 0
	db.AfterCommit(context.Background(), func() { ran++ })
	if ran != 1 {
		t.Errorf("ran %d times, want 1 at once", ran)
	}
}
