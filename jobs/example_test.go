package jobs_test

import (
	"context"
	"log"

	"github.com/smxgit/tenon/jobs"
)

// WelcomeArgs are the arguments of the welcome job.
type WelcomeArgs struct{ UserID string }

// Define a job and a schedule while wiring, then enqueue the job from a
// handler: inside a db.Tx, it is committed or rolled back with the rest.
func ExampleDefine() {
	var q *jobs.Queue // a.Need[*jobs.Queue]() after a.Install(jobs.Module(db))
	if q == nil {
		return
	}
	welcome := jobs.Define(q, "welcome", func(ctx context.Context, in WelcomeArgs) error {
		return nil // send the e-mail; it may run twice, so make it safe to repeat
	}, jobs.OnQueue("mail"), jobs.MaxAttempts(5))
	jobs.Schedule(q, "purge-sessions", "0 3 * * *", func(ctx context.Context) error {
		return nil // delete expired sessions
	})

	// In a handler:
	if err := welcome.Enqueue(context.Background(), WelcomeArgs{UserID: "42"}); err != nil {
		log.Print(err)
	}
}
