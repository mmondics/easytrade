// fraud-detection-service reads trade events from Kafka, scores each one with the fraud
// detection model on an NVIDIA Triton Inference Server, and publishes the scores to
// another Kafka topic.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dynatrace.com/easytrade/fraud-detection-service/fraud"
	"dynatrace.com/easytrade/fraud-detection-service/pipeline"
	"dynatrace.com/easytrade/fraud-detection-service/utils"
	"github.com/twmb/franz-go/pkg/kgo"
)

func main() {
	log := utils.GetSugar()
	defer func() { _ = log.Sync() }()

	cfg, err := utils.LoadConfig(utils.Getenv)
	if err != nil {
		log.Fatalw("Invalid configuration", "error", err)
	}

	scorer, err := fraud.NewTritonClient(cfg.TritonURL, cfg.Preprocessing)
	if err != nil {
		log.Fatalw("Invalid configuration", "error", err)
	}

	startOffset := kgo.NewOffset().AtEnd()
	if cfg.StartFromEarliest {
		startOffset = kgo.NewOffset().AtStart()
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.BootstrapServers...),
		kgo.ClientID("fraud-detection-service"),
		kgo.ConsumerGroup(cfg.ConsumerGroup),
		kgo.ConsumeTopics(cfg.TradesTopic),
		kgo.ConsumeResetOffset(startOffset),
		kgo.AutoCommitMarks(),
		kgo.DefaultProduceTopic(cfg.ScoresTopic),
	)
	if err != nil {
		log.Fatalw("Could not create Kafka client", "error", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	server := &http.Server{Addr: ":8080", Handler: newRouter(client), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Errorw("HTTP server stopped", "error", err)
			os.Exit(1)
		}
	}()

	log.Infow("Scoring trade events",
		"bootstrapServers", cfg.BootstrapServers,
		"tradesTopic", cfg.TradesTopic,
		"scoresTopic", cfg.ScoresTopic,
		"consumerGroup", cfg.ConsumerGroup,
		"tritonUrl", cfg.TritonURL,
		"model", scorer.Model(),
	)
	pipeline.Run(ctx, client, pipeline.NewProcessor(scorer, pipeline.KafkaPublisher{Client: client}), log)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
	client.Close()
	log.Info("Stopped")
}
