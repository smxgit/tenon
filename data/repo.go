package data

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// CRUD is the part every repository shares. Embed it in a repository
// interface marked //tenon:repository and tenon generate writes the
// implementation, with the queries the other method names describe:
//
//	//tenon:repository notes
//	type NoteRepo interface {
//		data.CRUD[Note, uuid.UUID]
//		FindByOwnerOrderByCreatedAtDesc(ctx context.Context, owner string) ([]Note, error)
//	}
//
// T is the entity, a struct whose fields are the table's columns (the db
// tag names them, snake_case of the field name otherwise); ID is the type
// of its primary key, the field tagged db:",pk".
type CRUD[T any, ID comparable] interface {
	// FindByID returns the entity with id, or ErrNotFound.
	FindByID(ctx context.Context, id ID) (T, error)
	// FindAll returns every entity, by primary key.
	FindAll(ctx context.Context) ([]T, error)
	// Insert adds e. A zero uuid.UUID key is set to a new version 7 UUID,
	// a zero integer key is given by the database; the created, updated
	// and version fields are set.
	Insert(ctx context.Context, e *T) error
	// Update writes e over the row with its key, and returns ErrNotFound
	// when there is none, or ErrConflict when the entity has a version
	// field and the row changed since e was read.
	Update(ctx context.Context, e *T) error
	// Save inserts e when its key is zero, and updates it otherwise.
	Save(ctx context.Context, e *T) error
	// DeleteByID removes the entity with id, or returns ErrNotFound.
	DeleteByID(ctx context.Context, id ID) error
	// Count returns the number of entities.
	Count(ctx context.Context) (int64, error)
	// ExistsByID reports whether an entity has id.
	ExistsByID(ctx context.Context, id ID) (bool, error)
}

// ErrConflict is returned by an update whose entity has a version field
// when the row was changed by someone else since it was read.
var ErrConflict = errors.New("data: the row was changed since it was read")

// Page asks for one page of results: Size items (20 when zero) after
// skipping Number pages, counted from 0.
type Page struct {
	Number int `json:"number"`
	Size   int `json:"size"`
}

// limits returns the page size and the rows to skip.
func (p Page) limits() (limit, offset int) {
	size := p.Size
	if size <= 0 {
		size = 20
	}
	return size, max(p.Number, 0) * size
}

// Slice is a page of results, and whether more follow.
type Slice[T any] struct {
	Items   []T  `json:"items"`
	Page    Page `json:"page"`
	HasNext bool `json:"has_next"`
}

// PageArgs returns the LIMIT and OFFSET arguments of p, the limit one
// more than the page size so that [SliceOf] knows whether more follow.
// Generated code calls it.
func PageArgs(p Page) (limit, offset int64) {
	l, o := p.limits()
	return int64(l) + 1, int64(o)
}

// SliceOf cuts the items read with [PageArgs] to the page. Generated code
// calls it.
func SliceOf[T any](items []T, p Page) Slice[T] {
	size, _ := p.limits()
	p.Size = size
	if len(items) > size {
		return Slice[T]{Items: items[:size], Page: p, HasNext: true}
	}
	return Slice[T]{Items: items, Page: p}
}

// Like returns s as a LIKE pattern that matches it literally, with
// prefix and suffix around it ("%" for containing, for instance); the
// query must say ESCAPE '!'. Generated code calls it.
func Like(prefix, s, suffix string) string {
	var b strings.Builder
	b.WriteString(prefix)
	for _, r := range s {
		if r == '!' || r == '%' || r == '_' {
			b.WriteByte('!')
		}
		b.WriteRune(r)
	}
	b.WriteString(suffix)
	return b.String()
}

// InList returns "column IN (?, ?)" for n values, or "column NOT IN"
// when not is set; an empty list matches nothing (IN) or everything (NOT
// IN), which SQL cannot say with an empty list. Generated code calls it.
func InList(column string, n int, not bool) string {
	switch {
	case n == 0 && not:
		return "1 = 1"
	case n == 0:
		return "1 = 0"
	}
	op := " IN ("
	if not {
		op = " NOT IN ("
	}
	return column + op + strings.TrimSuffix(strings.Repeat("?, ", n), ", ") + ")"
}

// Columns maps the columns a query returns, by name, to a scan function;
// generated code writes one per entity, for the queries written by hand.
type Columns[T any] func(columns []string) (func(Row, *T) error, error)

// AllNamed runs a query and scans every row with the function by returns
// for its columns.
func AllNamed[T any](ctx context.Context, db *DB, by Columns[T], query string, a ...any) ([]T, error) {
	return named(ctx, db, by, -1, query, a)
}

// OneNamed is [AllNamed] for the first row; it returns ErrNotFound when
// there is none.
func OneNamed[T any](ctx context.Context, db *DB, by Columns[T], query string, a ...any) (T, error) {
	var v T
	all, err := named(ctx, db, by, 1, query, a)
	if err != nil {
		return v, err
	}
	if len(all) == 0 {
		return v, ErrNotFound
	}
	return all[0], nil
}

// named reads at most limit rows, all of them when limit is negative.
func named[T any](ctx context.Context, db *DB, by Columns[T], limit int, query string, a []any) ([]T, error) {
	rows, err := db.Query(ctx, query, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	scan, err := by(cols)
	if err != nil {
		return nil, err
	}
	out := []T{}
	for len(out) != limit && rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// InsertID runs an INSERT and returns the key the database gave the row
// in column: with RETURNING on PostgreSQL, from LastInsertId elsewhere.
// Generated code calls it.
func (db *DB) InsertID(ctx context.Context, query, column string, a ...any) (int64, error) {
	if db.dialect.Placeholder() == Dollar {
		var id int64
		err := db.QueryRow(ctx, query+" RETURNING "+column, a...).Scan(&id)
		return id, err
	}
	res, err := db.Exec(ctx, query, a...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Affected returns the rows a statement changed, ErrNotFound when it was
// none. Generated code calls it.
// (MySQL counts the rows matched, not only those whose values changed:
// the mysql starter sets clientFoundRows.)
func Affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
