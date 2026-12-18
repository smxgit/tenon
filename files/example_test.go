package files_test

import (
	"context"
	"errors"
	"log"

	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/web"
)

// Store an uploaded avatar in the public zone and show it by its URL. The
// store comes from the wiring function: a.Need[*files.Store]().
func ExampleStore_Save() {
	type AvatarInput struct {
		Avatar web.Upload `file:"avatar" validate:"required,maxsize=5MB,types=image/png image/jpeg image/webp"`
	}
	var store *files.Store // a.Need[*files.Store]() after a.Install(files.Module())
	if store == nil {
		return
	}

	// In the handler of the upload route, with in an AvatarInput:
	var in AvatarInput
	f, err := store.Save(context.Background(), in.Avatar, files.Public)
	if errors.Is(err, files.ErrType) {
		log.Print("not an image") // return a web.Invalid error to the form
	}
	// Keep f.Key in the user's row; when saving the row fails, delete the
	// file: store.Delete(ctx, files.Public, f.Key).
	log.Print(store.URL(f.Key)) // the <img src>
}
