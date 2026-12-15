package pipeline

import (
	"context"
	"errors"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/zap"
)

const (
	maxAttempts  = 3
	retryBackoff = time.Second
)

// KafkaPublisher publishes to the client's default produce topic (the fraud scores topic).
type KafkaPublisher struct{ Client *kgo.Client }

// Publish sends one message and waits until Kafka has acknowledged it.
func (p KafkaPublisher) Publish(ctx context.Context, key, value []byte) error {
	return p.Client.ProduceSync(ctx, &kgo.Record{Key: key, Value: value}).FirstErr()
}

// Run consumes the trades topic until ctx is cancelled, scoring each event with
// processor. Offsets are committed only after a record is handled, so a restart resumes
// where the last run left off (at-least-once).
//
// A malformed event is logged and skipped. A trade that can't be scored or published
// (Triton or Kafka unavailable) is retried a few times, then logged and skipped, so one
// bad trade or a short outage can't stall the topic.
func Run(ctx context.Context, client *kgo.Client, processor *Processor, log *zap.SugaredLogger) {
	for {
		fetches := client.PollFetches(ctx)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			break
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			log.Warnw("Kafka fetch error", "topic", topic, "partition", partition, "error", err)
		})
		fetches.EachRecord(func(r *kgo.Record) {
			handle(ctx, processor, r, log)
			client.MarkCommitRecords(r)
		})
	}

	commitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.CommitMarkedOffsets(commitCtx); err != nil {
		log.Warnw("Could not commit offsets on shutdown", "error", err)
	}
}

func handle(ctx context.Context, processor *Processor, r *kgo.Record, log *zap.SugaredLogger) {
	for attempt := 1; ; attempt++ {
		result, err := processor.Process(ctx, r.Value)
		if err == nil {
			tradeID := "(failed trade)"
			if result.TradeID != nil {
				tradeID = result.TradeID.String()
			}
			log.Infow("🧠 Fraud score for "+result.Direction+" trade",
				"score", result.Score,
				"tradeId", tradeID,
				"accountId", result.AccountID,
				"succeeded", result.Succeeded,
				"features", result.Features,
				"partition", r.Partition,
				"offset", r.Offset,
			)
			return
		}

		var bad *BadEventError
		if errors.As(err, &bad) {
			log.Warnw("Skipping malformed trade event", "partition", r.Partition, "offset", r.Offset, "error", err)
			return
		}
		if attempt == maxAttempts || ctx.Err() != nil {
			log.Warnw("Could not score trade event, skipping it",
				"partition", r.Partition, "offset", r.Offset, "attempts", attempt, "error", err)
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(retryBackoff):
		}
	}
}
