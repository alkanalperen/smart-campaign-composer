package sending

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"smartcampaign/internal/contact"
)

// messagesPerSecond is how many messages all workers together send on a channel.
// The provider allows 100. The rest is room for messages that arrive closer together
// than they were sent.
const messagesPerSecond = 95

// waitForSlot takes the next free send time of the channel and waits for it. If the
// provider wants a pause, it takes none and returns how long the pause still lasts.
//
// All times come from the database, so the clocks of the workers do not matter.
func (w *worker) waitForSlot(ctx context.Context, channel contact.Channel) (pause time.Duration, err error) {
	// In each process only one message per channel holds a slot that is still to
	// come. If all of them did, a process that stalls for a moment would send them
	// all at once.
	turn := w.turns[channel]
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}

	var wait time.Duration
	err = w.pool.QueryRow(ctx, `
		update send_slots
		set next_slot = case when paused_until > clock.now then next_slot
		                     else greatest(next_slot, clock.now) + $2 end
		from (select clock_timestamp() as now) clock
		where channel = $1
		returning greatest(paused_until - clock.now, interval '0'),
		          greatest(old.next_slot - clock.now, interval '0')`,
		channel, time.Second/messagesPerSecond).Scan(&pause, &wait)
	if err != nil {
		return 0, fmt.Errorf("take a slot for %s: %w", channel, err)
	}
	if pause > 0 {
		return pause, nil
	}

	select {
	case <-time.After(wait):
		return 0, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// pauseChannel makes all workers leave the channel alone. It never shortens a pause.
func (w *worker) pauseChannel(ctx context.Context, channel contact.Channel, pause time.Duration) error {
	slog.Warn("the provider wants a pause", "channel", channel, "pause", pause)
	_, err := w.pool.Exec(ctx,
		"update send_slots set paused_until = greatest(paused_until, clock_timestamp() + $2) where channel = $1",
		channel, pause)
	if err != nil {
		return fmt.Errorf("pause %s: %w", channel, err)
	}
	return nil
}
