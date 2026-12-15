// fraud-dashboard is a live web dashboard of EasyTrade's Kafka fraud detection pipeline.
// It reads the trades topic and the fraud scores topic, joins each trade to its score,
// and streams them to the browser.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dynatrace.com/easytrade/fraud-dashboard/feed"
	"dynatrace.com/easytrade/fraud-dashboard/utils"
	"github.com/twmb/franz-go/pkg/kgo"
)

func main() {
	log := utils.GetSugar()
	defer func() { _ = log.Sync() }()

	cfg, err := utils.LoadConfig(utils.Getenv)
	if err != nil {
		log.Fatalw("Invalid configuration", "error", err)
	}

	// No consumer group: every replica reads both topics in full, from the start of the
	// history window, so each can rebuild what it shows after a restart.
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.BootstrapServers...),
		kgo.ClientID("fraud-dashboard"),
		kgo.ConsumeTopics(cfg.TradesTopic, cfg.ScoresTopic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AfterMilli(time.Now().Add(-cfg.History).UnixMilli())),
	)
	if err != nil {
		log.Fatalw("Could not create Kafka client", "error", err)
	}

	store := feed.NewStore(feed.Settings{
		History:       cfg.History,
		FlagThreshold: cfg.FlagThreshold,
		TradesTopic:   cfg.TradesTopic,
		ScoresTopic:   cfg.ScoresTopic,
		Bootstrap:     cfg.BootstrapServers,
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// No WriteTimeout: the live update stream stays open for as long as a page is.
	server := &http.Server{Addr: ":8080", Handler: newRouter(ctx, client, store), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Errorw("HTTP server stopped", "error", err)
			os.Exit(1)
		}
	}()

	log.Infow("Reading the fraud detection pipeline",
		"bootstrapServers", cfg.BootstrapServers,
		"tradesTopic", cfg.TradesTopic,
		"scoresTopic", cfg.ScoresTopic,
		"history", cfg.History.String(),
		"flagThreshold", cfg.FlagThreshold,
	)
	feed.Run(ctx, client, store, cfg.TradesTopic, cfg.ScoresTopic, log)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
	client.Close()
	log.Info("Stopped")
}
