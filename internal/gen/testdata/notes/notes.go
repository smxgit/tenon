// Package notes is the golden input of the generator tests.
package notes

import (
	"context"
	"net/netip"
	"time"
	"uuid"

	"github.com/smxgit/tenon/web"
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

// AttachInput takes files with a form field.
type AttachInput struct {
	File  web.Upload   `file:"file" validate:"required,maxsize=5MB,types=image/png application/pdf"`
	Scans []web.Upload `file:"scans" validate:"max=3,maxsize=1MB,types=application/pdf"`
	Note  string       `form:"note"`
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

// NoteAPI is a controller with a prefix.
//
//tenon:controller /api/notes
type NoteAPI struct{ prefix string }

// Get returns a note.
//
//tenon:get /{id}
func (c *NoteAPI) Get(_ context.Context, in NoteInput) (Output, error) {
	return Output{Message: c.prefix + in.Title}, nil
}

// Save serves two routes.
//
//tenon:post / public
//tenon:put /{org}
func (c *NoteAPI) Save(_ context.Context, in CreateInput) (Output, error) {
	return Output{Message: in.Org + in.Email}, nil
}

// helper has no directive and stays out of the routes.
func (c *NoteAPI) helper() {}

// Pages is a controller without prefix, with value receivers.
type Pages struct{}

//tenon:get /about
func (Pages) About(context.Context, Empty) (Output, error) { return Output{Message: "about"}, nil }

// Settings is configuration read by config.Bind: its default tags must not
// make it an input.
type Settings struct {
	PageSize int    `cfg:"page-size" default:"20"`
	Title    string `cfg:"title"`
}
