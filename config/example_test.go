package config_test

import (
	"context"
	"fmt"
	"testing/fstest"

	"github.com/smxgit/tenon/config"
)

type DataSource struct {
	URL      config.Secret[string] `cfg:"url" validate:"required"`
	MaxConns int                   `cfg:"max-conns" default:"10"`
}

func ExampleBind() {
	files := fstest.MapFS{
		"application.yaml": {Data: []byte("datasource:\n  url: postgres://localhost/app\n")},
	}
	c, err := config.Load(context.Background(), config.Options{
		FS:         files,
		Env:        []string{"TENON_DATASOURCE_MAX_CONNS=20"},
		Args:       []string{},
		SecretDirs: []string{},
	})
	if err != nil {
		panic(err)
	}

	ds := config.Bind[DataSource](c, "datasource")
	if err := c.Err(); err != nil {
		panic(err)
	}
	if err := c.CheckUnused(); err != nil {
		panic(err)
	}

	fmt.Println(ds.URL, ds.URL.Value(), ds.MaxConns)
	for _, e := range c.Entries() {
		fmt.Printf("%s = %s (%s)\n", e.Key, e.Value, e.Origin)
	}
	// Output:
	// ****** postgres://localhost/app 20
	// datasource.max-conns = 20 (env TENON_DATASOURCE_MAX_CONNS)
	// datasource.url = ****** (application.yaml:2:8)
}
