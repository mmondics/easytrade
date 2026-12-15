package main

import (
	"context"
	"net/http"
	"time"

	"dynatrace.com/easytrade/fraud-detection-service/version"
	"github.com/gin-gonic/gin"
	"github.com/twmb/franz-go/pkg/kgo"
)

// newRouter serves the endpoints every EasyTrade service has: /livez, /readyz and /version.
// The service has no other HTTP API; its input and output are Kafka topics.
func newRouter(client *kgo.Client) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())

	router.GET("/livez", func(c *gin.Context) { c.String(http.StatusOK, "OK") })
	router.GET("/readyz", handleReady(client))
	router.GET("/version", version.GetVersion)
	return router
}

// handleReady reports ready when a Kafka broker answers.
func handleReady(client *kgo.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := client.Ping(ctx); err != nil {
			c.String(http.StatusServiceUnavailable, "Kafka unavailable: "+err.Error())
			return
		}
		c.String(http.StatusOK, "OK")
	}
}
