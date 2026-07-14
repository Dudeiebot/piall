package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Dudeiebot/dlog"
	"github.com/gorilla/mux"
	"github.com/hibiken/asynq"
	"github.com/hibiken/asynqmon"
	"github.com/robfig/cron/v3"

	"piall/config"
	"piall/helpers"
	"piall/queue"
	"piall/routes"
	"piall/services"
)

/*
we have three main things that need to run simultaneously:

The main server
The monitoring server
The Asynq worker

Each of these needs to keep running and listening for requests/jobs continuously.

We add 1 to the counter for each goroutine we start
Each goroutine calls wg.Done() when it finishes
We use wg.Wait() to wait until all goroutines are done

This ensures we don't exit the program while servers are still shutting down.
*/

var logger = dlog.NewLog(dlog.LevelTrace)

func Init() {
	helpers.InitTemplates()
	// Initialize error channel and signal handling
	serverError := make(chan error, 3)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	// Initialize components with proper error handling
	if err := initialize(); err != nil {
		logger.Info("Initialization Error", "err", err)
		return
	}

	// Start servers
	var wg sync.WaitGroup
	_, cancel := context.WithCancel(context.Background())

	// Start Cook server
	server := startServer(&wg, serverError)

	startHealthChecker()

	// go services.SubscribeToApiStatusUpdates()

	// Start monitoring server conditionally
	var monitoringServer *http.Server
	if config.AppConfig.AsynqmonService == "true" {
		monitoringServer = startMonitoringServer(&wg, serverError)
	}
	// Start Asynq worker
	worker := startAsynqWorker(&wg, serverError)

	// Wait for shutdown signal or error
	shutdown := false
	select {
	case <-stop:
		fmt.Println("Shutdown signal received...")
		shutdown = true
	case err := <-serverError:
		logger.Info("Server error triggered shutdown", "err", err)
	}

	// Cancel context to signal all operations to stop
	cancel()

	// Start graceful shutdown
	fmt.Println("Initiating graceful shutdown...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	// Shutdown servers
	shutdownServer(shutdownCtx, server, "Http Server")
	if monitoringServer != nil {
		shutdownServer(shutdownCtx, monitoringServer, "Monitoring server")
	}
	if worker != nil {
		shutdownWorker(shutdownCtx, worker)
	}

	// Wait for all goroutines to finish
	wg.Wait()

	// Close database connections
	closeConnections()

	if shutdown {
		fmt.Println("All servers have been stopped gracefully.")
	} else {
		fmt.Println("Servers stopped due to error.")
	}
}

// initialize sets up all required dependencies
func initialize() error {
	err := config.LoadEnvironmentVariable()
	if err != nil {
		return fmt.Errorf("failed to load environment variables: %w", err)
	}

	err = config.ConnectPostGres(&config.DbConfig)
	if err != nil {
		return fmt.Errorf("failed to connect to PostGre: %w", err)
	}

	err = config.ConnectRedis(&config.DbConfig)
	if err != nil {
		return fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return nil
}

// startCookServer initializes and starts the main application server
func startServer(wg *sync.WaitGroup, serverError chan<- error) *http.Server {
	server := &http.Server{
		Addr:    ":6060",
		Handler: routes.Routes(),
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		fmt.Println("Starting Cook server on :6060")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverError <- fmt.Errorf("cook server error: %v", err)
		}
	}()

	return server
}

// startMonitoringServer initializes and starts the monitoring server
func startMonitoringServer(wg *sync.WaitGroup, serverError chan<- error) *http.Server {
	m := asynqmon.New(asynqmon.Options{
		RootPath: "/monitoring",
		RedisConnOpt: asynq.RedisClientOpt{
			Addr: ":" + config.DbConfig.RedisPort,
		},
	})

	router := mux.NewRouter()
	router.PathPrefix(m.RootPath()).Handler(m)

	server := &http.Server{
		Handler: m,
		Addr:    ":6660",
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		fmt.Println("Starting Monitoring server on :6660")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverError <- fmt.Errorf("monitoring server error: %v", err)
		}
	}()
	fmt.Printf("Monitoring server setup done. Visit http://localhost:6660%v\n", m.RootPath())
	return server
}

// startAsynqWorker initializes and starts the Asynq worker
func startAsynqWorker(wg *sync.WaitGroup, serverError chan<- error) *asynq.Server {
	worker := asynq.NewServer(
		asynq.RedisClientOpt{Addr: config.Redis.Options().Addr},
		asynq.Config{
			Concurrency:     10,
			ShutdownTimeout: 8 * time.Second, // Allow time for graceful shutdown
		},
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		fmt.Println("Starting Asynq worker server")
		if err := worker.Run(queue.Register()); err != nil {
			serverError <- fmt.Errorf("asynq worker error: %v", err)
		}
	}()

	return worker
}

// shutdownServer gracefully shuts down an HTTP server
func shutdownServer(ctx context.Context, server *http.Server, name string) {
	if server == nil {
		return
	}

	fmt.Printf("Shutting down %s...\n", name)
	if err := server.Shutdown(ctx); err != nil {
		logger.Info("shutdown failed", "err", err)
	}
}

// shutdownWorker gracefully shuts down the Asynq worker
func shutdownWorker(ctx context.Context, worker *asynq.Server) {
	if worker == nil {
		return
	}

	fmt.Println("Shutting down Asynq worker...")
	worker.Shutdown()
}

func startHealthChecker() {
	c := cron.New()

	c.AddFunc("@every 5m", func() {
		logger.Info("Checking APIs")
		services.CheckAllApis()
	})

	c.Start()

	logger.Info("Health checker started")

	go services.CheckAllApis()
}

// closeConnections closes all database connections
func closeConnections() {
	if err := queue.Client.Close(); err != nil {
		logger.Info("Failed to close redis queue", "err", err)
	}

	if err := config.Redis.Close(); err != nil {
		logger.Info("Failed to close Redis Connection", "err", err)
	}

	db, err := config.PostDb.DB()
	if err != nil {
		logger.Info("Failed to get db from gorm", "err", err)
	} else {
		if err := db.Close(); err != nil {
			logger.Info("Failed to close PostGres Db", "err", err)
		}
	}
}

// func CheckApi(api *models.IntegratedApi) (err error, status string, respTime int) {
// 	start := time.Now().UTC()
//
// 	// Create client with reasonable timeout and retries
// 	client := &http.Client{
// 		Timeout: time.Second * 15, // Increased timeout
// 		Transport: &http.Transport{
// 			MaxIdleConns:        10,
// 			IdleConnTimeout:     30 * time.Second,
// 			DisableKeepAlives:   false,
// 			DisableCompression:  false,
// 		},
// 	}
//
// 	// Retry mechanism to avoid false positives from temporary network issues
// 	maxRetries := 3
// 	retryDelay := time.Second * 2
// 	var resp *http.Response
// 	var lastErr error
//
// 	for attempt := 0; attempt < maxRetries; attempt++ {
// 		if attempt > 0 {
// 			time.Sleep(retryDelay)
// 			logger.Info(fmt.Sprintf("Retry attempt %d for API: %s", attempt+1, api.Name))
// 		}
//
// 		resp, lastErr = client.Get(api.Url)
//
// 		// If request succeeded, break out of retry loop
// 		if lastErr == nil {
// 			break
// 		}
//
// 		// Check if error is temporary/retryable
// 		if !isRetryableError(lastErr) {
// 			break
// 		}
// 	}
//
// 	respTime = int(time.Since(start).Milliseconds())
// 	err = lastErr
//
// 	var newStatus string
// 	if err != nil {
// 		newStatus = helpers.StatusDown
// 		logger.Error(fmt.Sprintf("API %s failed after %d attempts", api.Name, maxRetries), err)
// 	} else {
// 		defer resp.Body.Close()
//
// 		// More comprehensive status code checking
// 		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
// 			newStatus = helpers.StatusUp
// 		} else if resp.StatusCode >= 500 {
// 			// Server errors might be temporary - consider as down
// 			newStatus = helpers.StatusDown
// 		} else if resp.StatusCode >= 400 && resp.StatusCode < 500 {
// 			// Client errors (except 429) might indicate config issues
// 			// Treat as down but log differently
// 			if resp.StatusCode == 429 { // Too Many Requests
// 				newStatus = helpers.StatusDown
// 				logger.Warn(fmt.Sprintf("API %s rate limited", api.Name))
// 			} else {
// 				newStatus = helpers.StatusDown
// 				logger.Warn(fmt.Sprintf("API %s returned client error: %d", api.Name, resp.StatusCode))
// 			}
// 		} else {
// 			newStatus = helpers.StatusDown
// 		}
// 	}
//
// 	StoreHealthCheck(api, newStatus, err, respTime)
//
// 	// Use state transition tracking to avoid false positive alerts
// 	shouldAlert := shouldTriggerAlert(api, newStatus)
//
// 	_, _, downtimeDuration := handleIncident(api, newStatus)
// 	convertedDuration := helpers.ConvertDuration(downtimeDuration)
//
// 	// Only send alerts if state has been confirmed (not just transitioned)
// 	if shouldAlert && api.Status != helpers.StatusDown && newStatus == helpers.StatusDown {
// 		errorMsg := "Unknown Error"
// 		if err != nil {
// 			errorMsg = err.Error()
// 		}
//
// 		mailer.EnqueueEmailTask(queue.Client, mailer.EmailPayload{
// 			TemplateName: "send_email",
// 			To:           db.MailConfig.AdminEmail,
// 			Subject:      fmt.Sprintf("Downtime Alert: %s", api.Name),
// 			Data: map[string]interface{}{
// 				"ApiName":      api.Name,
// 				"ApiUrl":       api.Url,
// 				"DetectedAt":   helpers.JSONTime{Time: time.Now().UTC()}.Json(),
// 				"ErrorMessage": errorMsg,
// 				"ResponseTime": respTime,
// 				"DashboardUrl": "https://monitoring.dextercyberlab.com",
// 				"GeneratedAt":  helpers.JSONTime{Time: time.Now()}.Json(),
// 				"Year":         time.Now().Year(),
// 			},
// 		})
// 	} else if shouldAlert && api.Status == helpers.StatusDown && newStatus == helpers.StatusUp {
// 		mailer.EnqueueEmailTask(queue.Client, mailer.EmailPayload{
// 			TemplateName: "recovery_email",
// 			To:           db.MailConfig.AdminEmail,
// 			Subject:      fmt.Sprintf("Recovery Notification: %s", api.Name),
// 			Data: map[string]interface{}{
// 				"ApiName":          api.Name,
// 				"ApiUrl":           api.Url,
// 				"DowntimeDuration": convertedDuration,
// 				"RecoveryTime":     helpers.JSONTime{Time: time.Now()}.Json(),
// 			},
// 		})
// 	}
//
// 	UpdateIntegratedApiStatus(api, newStatus, respTime)
// 	return helpers.ServerError(err), newStatus, respTime
// }
//
// // Helper function to determine if an error is retryable
// func isRetryableError(err error) bool {
// 	if err == nil {
// 		return false
// 	}
//
// 	// Check for common temporary network errors
// 	if netErr, ok := err.(net.Error); ok && netErr.Temporary() {
// 		return true
// 	}
//
// 	// Check for timeout errors
// 	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
// 		return true
// 	}
//
// 	// Check for connection refused (might be temporary)
// 	errStr := err.Error()
// 	if strings.Contains(errStr, "connection refused") ||
// 		strings.Contains(errStr, "connection reset") ||
// 		strings.Contains(errStr, "broken pipe") ||
// 		strings.Contains(errStr, "no such host") {
// 		return true
// 	}
//
// 	return false
// }
//
// // Determine if we should trigger an alert based on consecutive failures
// // This prevents false positives from single transient failures
// func shouldTriggerAlert(api *models.IntegratedApi, newStatus string) bool {
// 	// You'll need to track consecutive failures in your API model
// 	// This is a placeholder - implement based on your data structure
//
// 	// Option 1: Check last N health checks from database
// 	recentChecks := getRecentHealthChecks(api.ID, 3) // Get last 3 checks
// 	if newStatus == helpers.StatusDown {
// 		// Only alert if multiple consecutive failures
// 		downCount := 0
// 		for _, check := range recentChecks {
// 			if check.Status == helpers.StatusDown {
// 				downCount++
// 			}
// 		}
// 		return downCount >= 2 // Alert after 2 consecutive failures
// 	} else if newStatus == helpers.StatusUp {
// 		// Only send recovery if it was genuinely down
// 		downCount := 0
// 		for _, check := range recentChecks {
// 			if check.Status == helpers.StatusDown {
// 				downCount++
// 			}
// 		}
// 		return downCount >= 2 // Only send recovery if there were multiple failures
// 	}
//
// 	return false
// }
//
// // Placeholder - implement this based on your database structure
// func getRecentHealthChecks(apiID uint, limit int) []models.HealthCheck {
// 	// Query your database for the last N health checks for this API
// 	// Example:
// 	// var checks []models.HealthCheck
// 	// db.DB.Where("api_id = ?", apiID).Order("created_at desc").Limit(limit).Find(&checks)
// 	// return checks
// 	return []models.HealthCheck{}
// }
