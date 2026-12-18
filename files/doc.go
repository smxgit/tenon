// Package files stores the files an application receives or makes, in a
// public or a private zone, under keys the server chooses.
//
//	a.Install(files.Module())
//	store := a.Need[*files.Store]()
//
//	f, err := store.Save(ctx, in.Avatar, files.Public) // in.Avatar is a web.Upload
//	url := store.URL(f.Key)                            // served by Tenon under files.public-path
//
// The public zone is served with an immutable cache. The private zone has
// no URL: a handler checks who asks, then returns store.Download. Both
// send headers that keep a browser from running what it receives.
//
// The application keeps keys in its own tables. A file is written before
// the row that points to it: when saving the row fails, delete the file.
package files
