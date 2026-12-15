package feed

import (
	"context"
	"errors"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/zap"
)

// Run reads both topics into the store until ctx is done.
//
// The client must consume both topics without a consumer group, starting at the
// beginning of the history window. Without a group, every dashboard replica reads every
// message, and a restarted one reads the window again to rebuild what it shows.
func Run(ctx context.Context, client *kgo.Client, store *Store, tradesTopic, scoresTopic string, log *zap.SugaredLogger) {
	for {
		fetches := client.PollFetches(ctx)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			if !errors.Is(err, context.Canceled) {
				log.Warnw("Could not read from Kafka", "topic", topic, "partition", partition, "error", err)
			}
		})
		fetches.EachRecord(func(r *kgo.Record) {
			handle(r, store, tradesTopic, scoresTopic, log)
		})
	}
}

func handle(r *kgo.Record, store *Store, tradesTopic, scoresTopic string, log *zap.SugaredLogger) {
	src := Source{Topic: r.Topic, Partition: r.Partition, Offset: r.Offset}
	switch r.Topic {
	case tradesTopic:
		e, err := ParseTrade(r.Value)
		if err != nil {
			log.Warnw("Skipping a message the dashboard can't read", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset, "error", err)
			return
		}
		store.ApplyTrade(e, src)
	case scoresTopic:
		e, err := ParseScore(r.Value)
		if err != nil {
			log.Warnw("Skipping a message the dashboard can't read", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset, "error", err)
			return
		}
		store.ApplyScore(e, src)
	}
}
