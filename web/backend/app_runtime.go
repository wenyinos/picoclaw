package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/web/backend/utils"
)

const (
	browserDelay    = 500 * time.Millisecond
	shutdownTimeout = 15 * time.Second
)

// shutdownApp gracefully shuts down all server components and resources.
// It performs the following shutdown sequence:
//   - Shuts down the API handler to close all active SSE (Server-Sent Events) connections
//   - Disables HTTP keep-alive to prevent new connections during shutdown
//   - Attempts graceful HTTP server shutdown with timeout
//   - Logs shutdown status at appropriate log levels
//
// The function handles timeout errors gracefully by logging them at info level
// since context.DeadlineExceeded is expected when there are active long-running
// connections (such as SSE streams).
//
// This function should be called during application termination to ensure
// clean resource cleanup and proper connection closure.
func shutdownApp() {
	// First, shutdown API handler to close all SSE connections
	if apiHandler != nil {
		apiHandler.Shutdown()
	}

	if len(servers) > 0 {
		var wg sync.WaitGroup
		for _, srv := range servers {
			if srv == nil {
				continue
			}

			wg.Add(1)
			go func(s *http.Server) {
				defer wg.Done()

				// Disable keep-alive to allow graceful shutdown
				s.SetKeepAlivesEnabled(false)

				ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
				err := s.Shutdown(ctx)
				cancel()

				if err != nil {
					// Context deadline exceeded is expected if there are active connections
					// This is not necessarily an error, so log it at info level
					if errors.Is(err, context.DeadlineExceeded) {
						logger.Infof("Server shutdown timeout after %v, forcing close", shutdownTimeout)
						if closeErr := s.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
							logger.Errorf("Server force close error: %v", closeErr)
						}
					} else {
						logger.Errorf("Server shutdown error: %v", err)
					}
				} else {
					logger.Infof("Server shutdown completed successfully")
				}
			}(srv)
		}
		wg.Wait()
	}
}

func openBrowser() error {
	target := browserLaunchURL
	if target == "" {
		target = serverAddr
	}
	if target == "" {
		return fmt.Errorf("server address not set")
	}
	return utils.OpenBrowser(target)
}
