// Package jsontest checks the JSON codecs written by tenon generate against
// encoding/json/v2: its types cover the cases the generator handles, and
// zz_tenon_gen.go is generated from them (go generate).
package jsontest

//go:generate go run ../../../cmd/tenon generate .

import (
	"context"
	"time"
	"uuid"

	"github.com/smxgit/tenon/web"
)

type Status string

type Level int8

type Basics struct {
	B    bool
	S    string
	I    int
	I8   int8
	I16  int16
	I32  int32
	I64  int64
	U    uint
	U8   uint8
	U16  uint16
	U32  uint32
	U64  uint64
	F32  float32
	F64  float64
	St   Status
	Lv   Level
	Raw  []byte
	Arr  [3]int
	BArr [4]byte
}

type Inner struct {
	Name string `json:"name"`
	N    int    `json:"n,omitzero"`
}

type Embedded struct {
	E1 string
	E2 int `json:"e2"`
}

type PtrEmbedded struct {
	P1 string `json:"p1"`
}

type Tree struct {
	Embedded
	*PtrEmbedded
	ID       uuid.UUID          `json:"id"`
	At       time.Time          `json:"at"`
	Next     *Tree              `json:"next,omitempty"`
	Kids     []Tree             `json:"kids"`
	ByName   map[string]Inner   `json:"by_name"`
	ByLevel  map[Level]string   `json:"by_level"`
	ByU      map[uint16]bool    `json:"by_u,omitempty"`
	Ptr      *int               `json:"ptr"`
	PtrS     *string            `json:"ptr_s,omitempty"`
	Opt      string             `json:"opt,omitempty"`
	Zero     Inner              `json:"zero,omitzero"`
	ZeroTime time.Time          `json:"zero_time,omitzero"`
	Matrix   [][]float64        `json:"matrix"`
	Anon     struct{ A, B int } `json:"anon"`
	Any      any                `json:"any,omitempty"`
	Skip     string             `json:"-"`
	unexp    int
}

type In struct {
	ID   int    `path:"id"`
	Name string `json:"name"`
	Tree Tree   `json:"tree"`
}

// Handlers make the types JSON roots.

func GetBasics(context.Context, web.NoInput) (Basics, error)          { return Basics{}, nil }
func GetTree(context.Context, In) (Tree, error)                       { return Tree{}, nil }
func ListTrees(context.Context, web.NoInput) ([]Tree, error)          { return nil, nil }
func CreateTree(context.Context, In) (web.Created[*Tree], error)      { return web.Created[*Tree]{}, nil }
func Levels(context.Context, web.NoInput) (map[string][]Level, error) { return nil, nil }

var _ = unexpUse

func unexpUse(t Tree) int { return t.unexp }
