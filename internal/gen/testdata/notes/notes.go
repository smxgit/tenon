// Package notes is the golden input of the generator tests.
package notes

import (
	"context"
	"net/netip"
	"time"
	"uuid"
)

type Status string

// NoteInput reads every kind of source.
type NoteInput struct {
	ID      int64         `path:"id"`
	Page    int           `query:"page" default:"1" validate:"min=1,max=100"`
	Tags    []string      `query:"tag" validate:"max=3"`
	Title   string        `form:"title" validate:"trim,required,max=20"`
	Done    bool          `form:"done"`
	Status  Status        `form:"status" default:"open" validate:"oneof=open closed"`
	Token   string        `header:"X-Token"`
	Theme   string        `cookie:"theme"`
	Ref     uuid.UUID     `query:"ref"`
	Wait    time.Duration `query:"wait"`
	Client  netip.Addr    `query:"client"`
	Ratio   float64       `query:"ratio" validate:"max=1.5"`
	Size    uint8         `query:"size"`
	private string
}

// CreateInput is a JSON body found through its handler.
type CreateInput struct {
	Org   string    `path:"org"`
	Email string    `json:"email" validate:"required,email"`
	Name  string    `json:"name,omitempty" validate:"max=10"`
	When  time.Time `json:"when"`
	Skip  string    `json:"-"`
}

// Empty is a handler input without tags.
type Empty struct{}

// Checked has its own Validate.
type Checked struct {
	N int `query:"n"`
}

func (in *Checked) Validate() error { return nil }

// Manual has its own Bind and is left alone.
type Manual struct {
	X string `query:"x"`
}

func (*Manual) Bind(any) error { return nil }

// Output has json tags but is no input.
type Output struct {
	Message string `json:"message"`
}

func create(_ context.Context, in CreateInput) (Output, error) { return Output{in.Email}, nil }

var empty = func(ctx context.Context, _ Empty) (Output, error) { return Output{}, nil }
