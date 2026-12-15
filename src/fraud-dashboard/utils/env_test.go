package utils

import (
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

func TestLoadConfig_Defaults_AppliesDefaults(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{KafkaBootstrapServers: " kafka:9092 , other:9092 "}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		BootstrapServers: []string{"kafka:9092", "other:9092"},
		TradesTopic:      "easytrade.trades",
		ScoresTopic:      "easytrade.fraud-scores",
		History:          time.Hour,
		FlagThreshold:    0.7,
	}
	if cfg.TradesTopic != want.TradesTopic || cfg.ScoresTopic != want.ScoresTopic ||
		cfg.History != want.History || cfg.FlagThreshold != want.FlagThreshold ||
		len(cfg.BootstrapServers) != 2 || cfg.BootstrapServers[1] != "other:9092" {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadConfig_NoBootstrapServers_Fails(t *testing.T) {
	if _, err := LoadConfig(env(nil)); err == nil {
		t.Fatal("want an error")
	}
}

func TestLoadConfig_InvalidValues_Fail(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"history not a duration": {DashboardHistory: "an hour"},
		"history too short":      {DashboardHistory: "10s"},
		"history too long":       {DashboardHistory: "200h"},
		"threshold not a number": {FlagThreshold: "high"},
		"threshold zero":         {FlagThreshold: "0"},
		"threshold above one":    {FlagThreshold: "1.5"},
	} {
		t.Run(name, func(t *testing.T) {
			values[KafkaBootstrapServers] = "kafka:9092"
			if _, err := LoadConfig(env(values)); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}
