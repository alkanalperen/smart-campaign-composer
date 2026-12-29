package sending

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/provider"
)

const (
	// workersPerChannel is how many messages one process sends at the same time.
	workersPerChannel = 20

	// A message belongs to one worker for rescueAfter. If the worker crashes,
	// River finds the message within 30 seconds after that time and gives it to
	// another worker. One that is still alive has given up long before, because
	// jobTimeout is shorter.
	jobTimeout  = 30 * time.Second
	rescueAfter = 60 * time.Second

	// Docker kills a container 10 seconds after asking it to stop.
	stopTimeout = 5 * time.Second

	// maxAttempts is how often a message is sent at most. The queue waits 1, 16, 81
	// and 256 seconds between the attempts, give or take 10 percent. It would allow
	// more of them, so after a crash in the last attempt there is still a run that
	// writes down the result.
	maxAttempts = 5
)

// Provider delivers messages. Repeating a message with the same key must not
// deliver it twice. After provider.ErrRefused and provider.ErrNotTaken the message
// was certainly not delivered, after any other error it may have been.
type Provider interface {
	Send(ctx context.Context, message provider.Message) error
}

// Run sends queued messages until ctx is cancelled. Several processes can run it
// at the same time.
func Run(ctx context.Context, pool *pgxpool.Pool, p Provider) error {
	workers := river.NewWorkers()
	river.AddWorker(workers, &worker{pool: pool, provider: p})

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Workers: workers,
		Queues: map[string]river.QueueConfig{
			string(contact.SMS):   {MaxWorkers: workersPerChannel},
			string(contact.Email): {MaxWorkers: workersPerChannel},
		},
		JobTimeout:           jobTimeout,
		RescueStuckJobsAfter: rescueAfter,
		SoftStopTimeout:      stopTimeout,
		Logger:               slog.Default(),
	})
	if err != nil {
		return fmt.Errorf("create queue client: %w", err)
	}
	if err := client.Start(ctx); err != nil {
		return fmt.Errorf("start queue client: %w", err)
	}
	<-client.Stopped()
	return nil
}

type worker struct {
	river.WorkerDefaults[sendJob]
	pool     *pgxpool.Pool
	provider Provider
}

// Work sends one message. If it returns an error, the queue calls it again later
// for the same message, which is then sent with the same key.
func (w *worker) Work(ctx context.Context, job *river.Job[sendJob]) error {
	message := provider.Message{Key: job.Args.Key}
	var pending, maybeDelivered bool
	err := w.pool.QueryRow(ctx, `
		select channel, address, subject, body, status = 'pending', maybe_delivered
		from messages where idempotency_key = $1`, message.Key).
		Scan(&message.Channel, &message.To, &message.Subject, &message.Body, &pending, &maybeDelivered)
	if err != nil {
		return fmt.Errorf("load message %s: %w", message.Key, err)
	}
	if !pending {
		// An earlier attempt finished the message but could not finish the job.
		return nil
	}
	if job.Attempt > maxAttempts {
		return w.finish(ctx, message, notSent("failed", maybeDelivered))
	}

	// This has to stay the last step before the request (decision 7).
	consent, err := w.prepare(ctx, message)
	if err != nil {
		return err
	}
	if !consent {
		return w.finish(ctx, message, notSent("skipped", maybeDelivered))
	}

	err = w.provider.Send(ctx, message)
	if err == nil {
		return w.finish(ctx, message, "sent")
	}
	refused := errors.Is(err, provider.ErrRefused)
	if refused || errors.Is(err, provider.ErrNotTaken) {
		// This attempt delivered nothing, so what is known is what was known before.
		if err := w.setMaybeDelivered(ctx, message, maybeDelivered); err != nil {
			return err
		}
	} else {
		maybeDelivered = true
	}
	if refused || job.Attempt == maxAttempts {
		slog.Warn("gave up on a message", "key", message.Key, "error", err)
		return w.finish(ctx, message, notSent("failed", maybeDelivered))
	}
	return fmt.Errorf("send message %s: %w", message.Key, err)
}

// notSent returns the final status of a message that is not sent any more. An
// earlier attempt may have delivered it, and then nobody knows the outcome.
func notSent(status string, maybeDelivered bool) string {
	if maybeDelivered {
		return "unknown"
	}
	return status
}

// prepare reports whether every user with the address agrees to the channel. If
// they do, it also notes that the message may be delivered from now on: a worker
// that crashes during the request cannot do that any more.
func (w *worker) prepare(ctx context.Context, message provider.Message) (consent bool, err error) {
	err = w.pool.QueryRow(ctx, `
		with everyone as (
			select coalesce(bool_and(consent), false) as consent
			from contacts where channel = $2 and address = $3
		)
		update messages set maybe_delivered = maybe_delivered or everyone.consent
		from everyone where idempotency_key = $1
		returning everyone.consent`, message.Key, message.Channel, message.To).Scan(&consent)
	if err != nil {
		return false, fmt.Errorf("check consent for message %s: %w", message.Key, err)
	}
	return consent, nil
}

func (w *worker) setMaybeDelivered(ctx context.Context, message provider.Message, maybe bool) error {
	_, err := w.pool.Exec(ctx, "update messages set maybe_delivered = $2 where idempotency_key = $1", message.Key, maybe)
	if err != nil {
		return fmt.Errorf("note the outcome of message %s: %w", message.Key, err)
	}
	return nil
}

func (w *worker) finish(ctx context.Context, message provider.Message, status string) error {
	_, err := w.pool.Exec(ctx,
		"update messages set status = $2 where idempotency_key = $1 and status = 'pending'",
		message.Key, status)
	if err != nil {
		return fmt.Errorf("mark message %s as %s: %w", message.Key, status, err)
	}
	return nil
}
