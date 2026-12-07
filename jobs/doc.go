// Package jobs runs background work: jobs persisted in the application's
// SQL database, retried with growing delays, and cron schedules that run
// each slot once across instances.
//
// A job is a typed function, defined in the wiring function and enqueued
// from anywhere. Enqueued inside a data.DB transaction, it is committed or
// rolled back with the rest:
//
//	q := a.Need[*jobs.Queue]()
//	welcome := jobs.Define(q, "welcome", sendWelcome) // func(ctx, WelcomeArgs) error
//	jobs.Schedule(q, "purge-sessions", "0 3 * * *", purge)
//	...
//	err := welcome.Enqueue(ctx, WelcomeArgs{UserID: id})
//
// Delivery is at least once: a job may run again when an instance dies
// while it runs, so a job must be safe to run twice.
package jobs
