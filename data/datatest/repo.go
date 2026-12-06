package datatest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/data/datatest/internal/repotest"
)

var errRollback = errors.New("roll back")

// runRepositories runs the repositories tenon generate wrote for
// repotest: CRUD, derived queries, hand-written queries.
func runRepositories(t *testing.T, db *data.DB) {
	ctx := t.Context()
	for _, s := range repotest.Tables(db.Dialect().Name()) {
		//tenon:allow sql-concat constant CREATE TABLE statements of the test schema
		if _, err := db.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	items := repotest.NewItemRepo(db)
	note := "a note"
	due := time.Date(2026, 3, 1, 10, 0, 0, 123456000, time.UTC)
	all := []repotest.Item{
		{Owner: "ann", Title: "Buy 50% off_milk", Status: "open", Priority: 2, Score: 1.5, Note: &note, Due: &due, Payload: []byte{0, 1, 255}},
		{Owner: "ann", Title: "Call Bob", Status: "done", Priority: 5, Score: 3, Done: true},
		{Owner: "bob", Title: "buy bread", Status: "open", Priority: 1, Score: 2.25},
		{Owner: "cat", Title: "Read", Status: "late", Priority: 3, Score: 0.5},
	}
	for i := range all {
		if err := items.Save(ctx, &all[i]); err != nil {
			t.Fatal(err)
		}
		if all[i].ID == (uuid.UUID{}) || all[i].Version != 1 || all[i].CreatedAt.IsZero() || !all[i].CreatedAt.Equal(all[i].UpdatedAt) {
			t.Fatalf("after insert: %+v", all[i])
		}
	}

	got, err := items.FindByID(ctx, all[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != all[0].Title || got.Status != "open" || got.Priority != 2 || got.Score != 1.5 || got.Note == nil || *got.Note != note ||
		got.Due == nil || !got.Due.Equal(due) || !bytes.Equal(got.Payload, all[0].Payload) || !got.CreatedAt.Equal(all[0].CreatedAt) || got.Version != 1 {
		t.Errorf("FindByID = %+v, want %+v", got, all[0])
	}
	if got.CreatedAt.Location() != time.UTC || got.Due.Location() != time.UTC {
		t.Errorf("times not in UTC: %v, %v", got.CreatedAt, got.Due)
	}
	if _, err := items.FindByID(ctx, repotest.Item{}.ID); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("FindByID(missing) = %v", err)
	}

	titles := func(list []repotest.Item, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, it := range list {
			out = append(out, it.Title)
		}
		return out
	}
	want := func(name string, got []string, want ...string) {
		t.Helper()
		if want == nil {
			want = []string{}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	want("FindAll", titles(items.FindAll(ctx)), "Buy 50% off_milk", "Call Bob", "buy bread", "Read") // v7 keys: insertion order
	want("FindByOwnerOrderByPriorityDesc", titles(items.FindByOwnerOrderByPriorityDesc(ctx, "ann")), "Call Bob", "Buy 50% off_milk")
	first, err := items.FindFirstByOwnerOrderByPriority(ctx, "ann")
	if err != nil || first.Title != "Buy 50% off_milk" {
		t.Errorf("FindFirstByOwnerOrderByPriority = %q, %v", first.Title, err)
	}
	if _, err := items.FindFirstByOwnerOrderByPriority(ctx, "nobody"); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("FindFirst(nobody) = %v", err)
	}
	want("FindByOwnerAndDoneTrue", titles(items.FindByOwnerAndDoneTrue(ctx, "ann")), "Call Bob")
	want("FindByOwnerOrStatus", titles(items.FindByOwnerOrStatus(ctx, "bob", "late")), "buy bread", "Read")
	want("FindByTitleContainingIgnoreCase", titles(items.FindByTitleContainingIgnoreCase(ctx, "BUY")), "Buy 50% off_milk", "buy bread")
	want("Containing %", titles(items.FindByTitleContainingIgnoreCase(ctx, "50%")), "Buy 50% off_milk")
	want("Containing _", titles(items.FindByTitleContainingIgnoreCase(ctx, "f_m")), "Buy 50% off_milk")
	want("Containing literal", titles(items.FindByTitleContainingIgnoreCase(ctx, "%")), "Buy 50% off_milk")
	// Without IgnoreCase, case follows the database (PostgreSQL tells
	// cases apart in LIKE, MySQL's and SQLite's defaults do not).
	want("FindByTitleStartingWith", titles(items.FindByTitleStartingWith(ctx, "Cal")), "Call Bob")
	want("StartingWith _", titles(items.FindByTitleStartingWith(ctx, "_")))
	want("FindByPriorityBetween", titles(items.FindByPriorityBetween(ctx, 2, 3)), "Buy 50% off_milk", "Read")
	want("FindByPriorityGreaterThanEqual", titles(items.FindByPriorityGreaterThanEqual(ctx, 3)), "Call Bob", "Read")
	want("FindByStatusIn", titles(items.FindByStatusIn(ctx, []repotest.Status{"done", "late"})), "Call Bob", "Read")
	want("FindByStatusIn(empty)", titles(items.FindByStatusIn(ctx, nil)))
	want("FindByStatusNotIn", titles(items.FindByStatusNotIn(ctx, []repotest.Status{"open"})), "Call Bob", "Read")
	want("FindByStatusNotIn(empty)", titles(items.FindByStatusNotIn(ctx, nil)), "Buy 50% off_milk", "Call Bob", "buy bread", "Read")
	want("FindByNoteIsNull", titles(items.FindByNoteIsNull(ctx)), "Call Bob", "buy bread", "Read")
	want("FindByDueBefore", titles(items.FindByDueBefore(ctx, due.Add(time.Microsecond))), "Buy 50% off_milk")
	want("FindTop2ByOrderByScoreDesc", titles(items.FindTop2ByOrderByScoreDesc(ctx)), "Call Bob", "buy bread")

	p0, err := items.FindByOwner(ctx, "ann", data.Page{Size: 1})
	if err != nil || len(p0.Items) != 1 || !p0.HasNext || p0.Items[0].Title != "Buy 50% off_milk" {
		t.Errorf("page 0 = %+v, %v", p0, err)
	}
	p1, err := items.FindByOwner(ctx, "ann", data.Page{Number: 1, Size: 1})
	if err != nil || len(p1.Items) != 1 || p1.HasNext || p1.Items[0].Title != "Call Bob" {
		t.Errorf("page 1 = %+v, %v", p1, err)
	}

	if n, err := items.CountByOwner(ctx, "ann"); n != 2 || err != nil {
		t.Errorf("CountByOwner = %d, %v", n, err)
	}
	if n, err := items.Count(ctx); n != 4 || err != nil {
		t.Errorf("Count = %d, %v", n, err)
	}
	if ok, err := items.ExistsByTitle(ctx, "Read"); !ok || err != nil {
		t.Errorf("ExistsByTitle = %v, %v", ok, err)
	}
	if ok, err := items.ExistsByID(ctx, repotest.Item{}.ID); ok || err != nil {
		t.Errorf("ExistsByID(missing) = %v, %v", ok, err)
	}

	// Hand-written queries.
	want("Scored", titles(items.Scored(ctx, 1)), "Buy 50% off_milk", "buy bread", "Call Bob")
	part, err := items.Titled(ctx, "Read")
	if err != nil || part.ID != all[3].ID || part.Title != "Read" || part.Owner != "" {
		t.Errorf("Titled = %+v, %v", part, err)
	}
	if n, err := items.CountStatus(ctx, "open"); n != 2 || err != nil {
		t.Errorf("CountStatus = %d, %v", n, err)
	}
	if n, err := items.MarkDone(ctx, true, "bob"); n != 1 || err != nil {
		t.Errorf("MarkDone = %d, %v", n, err)
	}

	// Update, versions and conflicts.
	it := all[2]
	it.Title, it.Note = "buy rye bread", &note
	time.Sleep(2 * time.Millisecond)
	if err := items.Save(ctx, &it); err != nil {
		t.Fatal(err)
	}
	if it.Version != 2 || !it.UpdatedAt.After(it.CreatedAt) {
		t.Errorf("after update: version %d, updated %v, created %v", it.Version, it.UpdatedAt, it.CreatedAt)
	}
	stale := all[2] // version 1
	stale.Title = "lost update"
	if err := items.Update(ctx, &stale); !errors.Is(err, data.ErrConflict) {
		t.Errorf("stale Update = %v, want ErrConflict", err)
	}
	if stale.Version != 1 || stale.Title != "lost update" {
		t.Errorf("a failed update changed the entity: %+v", stale)
	}
	same := it
	if err := items.Update(ctx, &same); err != nil {
		t.Errorf("Update without changes = %v", err)
	}
	ghost := repotest.Item{ID: it.ID, Version: 1}
	ghost.ID[0] ^= 0xff
	if err := items.Update(ctx, &ghost); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("Update(missing) = %v, want ErrNotFound", err)
	}
	reread, _ := items.FindByID(ctx, it.ID)
	// Save wrote every column: MarkDone's change is overwritten.
	if reread.Title != "buy rye bread" || reread.Done || reread.Version != 3 || !reread.CreatedAt.Equal(all[2].CreatedAt) {
		t.Errorf("after updates: %+v", reread)
	}

	if err := items.DeleteByID(ctx, all[3].ID); err != nil {
		t.Fatal(err)
	}
	if err := items.DeleteByID(ctx, all[3].ID); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("DeleteByID twice = %v", err)
	}
	if n, err := items.DeleteByOwner(ctx, "ann"); n != 2 || err != nil {
		t.Errorf("DeleteByOwner = %d, %v", n, err)
	}

	// Inside a transaction, rolled back.
	err = db.Tx(ctx, func(ctx2 context.Context) error {
		x := repotest.Item{Owner: "tx", Title: "tx", Status: "open"}
		if err := items.Insert(ctx2, &x); err != nil {
			return err
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	if n, _ := items.CountByOwner(ctx, "tx"); n != 0 {
		t.Errorf("rolled back insert is there: %d", n)
	}

	// An integer key given by the database.
	counters := repotest.NewCounterRepo(db)
	a, b := repotest.Counter{Name: "a"}, repotest.Counter{Name: "b"}
	if err := counters.Save(ctx, &a); err != nil {
		t.Fatal(err)
	}
	if err := counters.Insert(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || b.ID <= a.ID {
		t.Errorf("keys %d, %d", a.ID, b.ID)
	}
	b.Name = "bb"
	if err := counters.Save(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if got, err := counters.FindByID(ctx, b.ID); err != nil || got != b {
		t.Errorf("FindByID = %+v, %v", got, err)
	}
	explicit := repotest.Counter{ID: 1000, Name: "explicit"}
	if err := counters.Insert(ctx, &explicit); err != nil {
		t.Fatal(err)
	}
	if list, err := counters.FindAll(ctx); err != nil || len(list) != 3 || list[2].ID != 1000 {
		t.Errorf("FindAll = %+v, %v", list, err)
	}
}
