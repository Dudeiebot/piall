package services

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/Dudeiebot/dlog"
	"github.com/google/uuid"

	db "piall/config"
	"piall/helpers"
	"piall/mailer"
	"piall/models"
	"piall/queue"
	"piall/request"
	"piall/responses"
)

var logger = dlog.NewLog(dlog.LevelTrace)

func CreateIntegretedApiService(
	payload request.CreateIntegratedApi,
) (response responses.IntegratedResponse, err error, status int) {
	var api models.IntegratedApi
	api = models.IntegratedApi{
		Id:     uuid.New().String(),
		Name:   payload.Name,
		Url:    payload.Url,
		Status: helpers.StatusUnknown,
	}

	if err = db.PostDb.Create(&api).Error; err != nil {
		return response, helpers.ServerError(err), http.StatusInternalServerError
	}

	// run the first health check immediately instead of waiting for the cron
	go CheckApi(&api)

	return responses.GenerateIntegratedResponse(api), nil, http.StatusOK
}

func CheckApi(api *models.IntegratedApi) (err error, status string, respTime int) {
	start := time.Now().UTC()
	client := &http.Client{
		Timeout: time.Second * 10,
	}

	resp, err := client.Get(api.Url)
	respTime = int(time.Since(start).Milliseconds())

	var newStatus string
	if err != nil {
		newStatus = helpers.StatusDown
		logger.Error("error being passed for status down", "err", err)
	} else {
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			newStatus = helpers.StatusUp
		} else {
			newStatus = helpers.StatusDown
		}
	}

	StoreHealthCheck(api, newStatus, err, respTime)
	_, _, downtimeDuration := handleIncident(api, newStatus)
	convertedDuration := helpers.ConvertDuration(downtimeDuration)

	if api.Status != helpers.StatusDown && newStatus == helpers.StatusDown {
		errorMsg := "Unknown Error"
		if err != nil {
			errorMsg = err.Error()
		}

		mailer.EnqueueEmailTask(queue.Client, mailer.EmailPayload{
			TemplateName: "send_email",
			To:           db.MailConfig.AdminEmail,
			Subject:      "Downtime Alert",
			Data: map[string]interface{}{
				"ApiName":      api.Name,
				"ApiUrl":       api.Url,
				"DetectedAt":   helpers.JSONTime{Time: time.Now().UTC()}.Json(),
				"ErrorMessage": errorMsg,
				"DashboardUrl": "https://monitoring.dude.com",
				"GeneratedAt":  helpers.JSONTime{Time: time.Now()}.Json(),
				"Year":         time.Now().Year(),
			},
		})
	} else if api.Status == helpers.StatusDown && newStatus == helpers.StatusUp {
		mailer.EnqueueEmailTask(queue.Client, mailer.EmailPayload{
			TemplateName: "recovery_email",
			To:           db.MailConfig.AdminEmail,
			Subject:      "Recovery Notification",
			Data: map[string]interface{}{
				"ApiName":          api.Name,
				"ApiUrl":           api.Url,
				"DowntimeDuration": convertedDuration,
				"RecoveryTime":     helpers.JSONTime{Time: time.Now()}.Json(),
				"DashboardUrl":     "https://monitoring.dude.com",
				"GeneratedAt":      helpers.JSONTime{Time: time.Now()}.Json(),
				"Year":             time.Now().Year(),
			},
		})
	}

	UpdateIntegratedApiStatus(api, newStatus, respTime)
	return helpers.ServerError(err), newStatus, respTime
}

func StoreHealthCheck(
	api *models.IntegratedApi,
	status string,
	err error,
	responseTime int,
) (retErr error, retStatus int) {
	errorMessage := ""
	if err != nil {
		errorMessage = err.Error()
	}
	var healthCheck models.HealthCheck
	healthCheck = models.HealthCheck{
		Id:           uuid.New().String(),
		ApiId:        api.Id,
		Api:          *api,
		Status:       status,
		CheckedAt:    time.Now().UTC(),
		ErrorMessage: errorMessage,
		ResponseTime: responseTime,
	}

	if err = db.PostDb.Create(&healthCheck).Error; err != nil {
		return helpers.ServerError(err), http.StatusInternalServerError
	}

	return nil, http.StatusOK
}

func UpdateIntegratedApiStatus(
	api *models.IntegratedApi,
	status string,
	respTime int,
) (retErr error, retStatus int) {
	now := time.Now().UTC()
	api.Status = status
	api.LastCheckAt = now
	api.ResponseTime = respTime

	if err := db.PostDb.Model(api).Updates(map[string]interface{}{
		"status":        status,
		"last_check_at": now,
		"response_time": respTime,
	}).Error; err != nil {
		logger.Error("Failed to update status", "api", api.Name, "status", status, "err", err)
		return helpers.ServerError(err), http.StatusInternalServerError
	}

	logger.Info("Updated status", "api", api.Name, "status", status)
	return nil, http.StatusOK
}

func handleIncident(
	api *models.IntegratedApi,
	newStatus string,
) (err error, status int, downtimeDuration int) {
	if api.Status != helpers.StatusDown && newStatus == helpers.StatusDown {
		incident := models.Incident{
			Id:        uuid.New().String(),
			ApiId:     api.Id,
			CreatedAt: time.Now().UTC(),
		}

		if err := db.PostDb.Create(&incident).Error; err != nil {
			logger.Error("Failed to create incident", "err", err)
			return helpers.ServerError(err), http.StatusInternalServerError, 0
		}
	}

	if api.Status == helpers.StatusDown && newStatus == helpers.StatusUp {
		var incident models.Incident

		if err := db.PostDb.
			Where("api_id = ? AND resolved_at IS NULL", api.Id).
			First(&incident).Error; err != nil {
			logger.Error("Failed to fetch incident", "err", err)
			return helpers.ServerError(err), http.StatusInternalServerError, 0
		}

		now := time.Now().UTC()

		duration := int(now.Sub(incident.CreatedAt).Seconds())

		logger.Info(
			"Calculating duration",
			"createdAt", incident.CreatedAt,
			"now", now,
			"duration", duration,
		)

		updatedData := map[string]interface{}{
			"resolved_at": time.Now().UTC(),
			"duration":    duration,
		}

		if err := db.PostDb.Model(&models.Incident{}).
			Where("api_id = ? AND resolved_at IS NULL", api.Id).
			Updates(updatedData).Error; err != nil {
			logger.Error("Failed to update incident", "err", err)
			return helpers.ServerError(
				err,
			), http.StatusInternalServerError, duration
		}
		logger.Info("Successfully resolved incident", "duration", duration)
		return nil, http.StatusOK, duration
	}

	return nil, http.StatusOK, 0
}

func CheckAllApis() (err error, status int) {
	rows, err := db.PostDb.Raw("SELECT id, name, url, status FROM integrated_apis").Rows()
	if err != nil {
		return helpers.ServerError(err), http.StatusInternalServerError
	}

	defer rows.Close()
	for rows.Next() {
		var api models.IntegratedApi
		if err := rows.Scan(&api.Id, &api.Name, &api.Url, &api.Status); err != nil {
			logger.Error("Failed to scan row", "err", err)
			continue
		}

		go CheckApi(&api)
	}
	return nil, http.StatusOK
}

func GetApiServices() (apis []models.IntegratedApi, err error, status int) {
	rows, err := db.PostDb.Raw(`
		SELECT id, name, url, status, last_check_at, COALESCE(response_time, 0) AS response_time
		FROM integrated_apis
		ORDER BY name ASC
	`).Rows()
	if err != nil {
		logger.Error("Database query failed", "err", err)
		return nil, err, http.StatusInternalServerError
	}
	defer rows.Close()

	for rows.Next() {
		var api models.IntegratedApi
		var lastCheck sql.NullTime
		if scanErr := rows.Scan(&api.Id, &api.Name, &api.Url, &api.Status, &lastCheck, &api.ResponseTime); scanErr != nil {
			logger.Error("Failed to scan row", "scanErr", scanErr)
			continue
		}
		if lastCheck.Valid {
			api.LastCheckAt = lastCheck.Time
		}
		apis = append(apis, api)
	}

	logger.Info("Total APIs found in database", "count", len(apis))
	return apis, nil, http.StatusOK
}

// func SubscribeToApiStatusUpdates() {
// 	pubsub := db.Redis.Subscribe(context.Background(), "api_status_updates")
//
// 	defer pubsub.Close()
//
// 	for msg := range pubsub.Channel() {
// 		logger.Info("Received Redis Update", msg.Payload)
// 	}
// }

// func StreamApiStatusService() *redis.PubSub {
// 	pubsub := db.Redis.Subscribe(context.Background(), "api_status_updates")
//
// 	return pubsub
// }

func GetApiHistory(apiId string) (checks []models.HealthCheck, err error, status int) {
	rows, err := db.PostDb.Raw("SELECT status, response_time, error_message, created_at FROM health_checks WHERE api_id = $1 ORDER BY created_at DESC LIMIT 50", apiId).
		Rows()
	if err != nil {
		logger.Error("Database query failed", "err", err)
		return nil, err, http.StatusInternalServerError
	}
	defer rows.Close()

	for rows.Next() {
		var check models.HealthCheck
		if scanErr := rows.Scan(&check.Status, &check.ResponseTime, &check.ErrorMessage, &check.CheckedAt); scanErr != nil {
			logger.Error("Failed to scan row", "scanErr", scanErr)
			continue
		}
		check.ErrorMessage = helpers.RedactEndpoint(check.ErrorMessage)
		checks = append(checks, check)
	}
	return checks, nil, http.StatusOK
}
