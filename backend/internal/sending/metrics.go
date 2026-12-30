package sending

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

const collectTimeout = 2 * time.Second

var (
	messagesMetric = prometheus.NewDesc("campaign_messages",
		"Messages of all approved campaigns by their status.", []string{"channel", "status"}, nil)
	pauseMetric = prometheus.NewDesc("campaign_channel_pause_seconds",
		"How much longer the channel is paused because the provider asked for it.", []string{"channel"}, nil)
)

// collector reads its metrics from the database every time somebody asks. Numbers
// that the workers count would be lost whenever one of them restarts.
type collector struct {
	pool    *pgxpool.Pool
	timeout time.Duration
}

// NewCollector returns the metrics of all messages. One process is enough to serve
// them.
func NewCollector(pool *pgxpool.Pool) prometheus.Collector {
	return collector{pool, collectTimeout}
}

// Describe implements prometheus.Collector.
func (collector) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- messagesMetric
	descriptions <- pauseMetric
}

// Collect implements prometheus.Collector.
func (c collector) Collect(metrics chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	channels, err := c.read(ctx)
	if err != nil {
		metrics <- prometheus.NewInvalidMetric(messagesMetric, err)
		return
	}
	for _, channel := range channels {
		name := string(channel.Channel)
		for status, count := range map[string]int{
			"pending": channel.Pending,
			"sent":    channel.Sent,
			"skipped": channel.Skipped,
			"unknown": channel.Unknown,
			"failed":  channel.Failed,
		} {
			metrics <- prometheus.MustNewConstMetric(messagesMetric, prometheus.GaugeValue, float64(count), name, status)
		}
		metrics <- prometheus.MustNewConstMetric(pauseMetric, prometheus.GaugeValue, channel.Pause, name)
	}
}

type channelState struct {
	Progress
	Pause float64 // In seconds.
}

func (c collector) read(ctx context.Context) ([]channelState, error) {
	rows, err := c.pool.Query(ctx, `
		select s.channel,
		       count(*) filter (where m.status = 'pending'),
		       count(*) filter (where m.status = 'sent'),
		       count(*) filter (where m.status = 'skipped'),
		       count(*) filter (where m.status = 'unknown'),
		       count(*) filter (where m.status = 'failed'),
		       case when s.paused_until > clock_timestamp() + $1 then 0 -- See waitForSlot.
		            else greatest(extract(epoch from s.paused_until - clock_timestamp()), 0) end::float8
		from send_slots s left join messages m on m.channel = s.channel
		group by s.channel`, longestPause)
	if err != nil {
		return nil, fmt.Errorf("count all messages: %w", err)
	}
	channels, err := pgx.CollectRows(rows, pgx.RowToStructByPos[channelState])
	if err != nil {
		return nil, fmt.Errorf("count all messages: %w", err)
	}
	return channels, nil
}
