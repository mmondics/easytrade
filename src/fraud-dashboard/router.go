package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"dynatrace.com/easytrade/fraud-dashboard/feed"
	"dynatrace.com/easytrade/fraud-dashboard/version"
	"dynatrace.com/easytrade/fraud-dashboard/web"
	"github.com/gin-gonic/gin"
	"github.com/twmb/franz-go/pkg/kgo"
)

// heartbeat is how often an idle update stream sends a comment, so that proxies such as
// the OpenShift router don't close it.
const heartbeat = 15 * time.Second

// newRouter serves the dashboard page, its update stream, and the endpoints every
// EasyTrade service has: /livez, /readyz and /version. ctx ends open streams on shutdown.
func newRouter(ctx context.Context, client *kgo.Client, store *feed.Store) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())

	router.GET("/", func(c *gin.Context) { c.Data(http.StatusOK, "text/html; charset=utf-8", web.Index) })
	router.GET("/api/stream", handleStream(ctx, store))
	router.GET("/livez", func(c *gin.Context) { c.String(http.StatusOK, "OK") })
	router.GET("/readyz", handleReady(client))
	router.GET("/version", version.GetVersion)
	return router
}

// handleStream sends the page a "snapshot" event with the current trades, then a "row"
// event each time a trade or its score arrives. If the page falls too far behind, the
// stream ends and the browser reconnects for a fresh snapshot.
func handleStream(ctx context.Context, store *feed.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		snapshot, updates, unsubscribe := store.Subscribe()
		defer unsubscribe()

		h := c.Writer.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)

		if writeEvent(c.Writer, "snapshot", snapshot) != nil {
			return
		}
		c.Writer.Flush()

		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.Request.Context().Done():
				return
			case row, ok := <-updates:
				if !ok || writeEvent(c.Writer, "row", row) != nil {
					return
				}
			case <-ticker.C:
				if _, err := io.WriteString(c.Writer, ": heartbeat\n\n"); err != nil {
					return
				}
			}
			c.Writer.Flush()
		}
	}
}

func writeEvent(w io.Writer, name string, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, body)
	return err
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
