package files_test

import (
	"context"
	"errors"
	"log"

	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/web"
)

// Store an uploaded avatar in the public zone and show it by its URL. The
// store comes from the wiring function: a.Need[*files.Store](). Keep f.Key
// in the user's row; when saving the row fails, delete the file with
// store.Delete(ctx, files.Public, f.Key).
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
		log.Print("not an image")
		return
	}
	avatarURL := store.URL(f.Key)
	log.Print(avatarURL)
}

// Send a private invoice to its owner only. The handler checks who asks,
// then returns the download as its view.
func ExampleStore_Download() {
	var store *files.Store // a.Need[*files.Store]()
	if store == nil {
		return
	}
	type Invoice struct{ Owner, Key, Name string }
	handler := func(ctx context.Context, inv Invoice, user string) (web.View, error) {
		if inv.Owner != user {
			return nil, web.NotFound("no such invoice") // do not tell it exists
		}
		return store.Download(ctx, files.Private, inv.Key, files.As(inv.Name))
	}
	_ = handler
}
