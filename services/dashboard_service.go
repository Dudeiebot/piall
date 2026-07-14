package services

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	db "piall/config"
	"piall/helpers"
	"piall/models"
	"piall/responses"
)

const (
	// an API that responds but slower than this is shown as degraded
	degradedThresholdMs = 1500
	defaultUptimeDays   = 90
	minUptimeDays       = 7
	maxUptimeDays       = 365
)

// clampUptimeDays normalises a user-supplied uptime window.
func clampUptimeDays(days int) int {
	switch {
	case days <= 0:
		return defaultUptimeDays
	case days < minUptimeDays:
		return minUptimeDays
	case days > maxUptimeDays:
		return maxUptimeDays
	}
	return days
}

var lagosLoc = loadLagosLocation()

func loadLagosLocation() *time.Location {
	loc, err := time.LoadLocation("Africa/Lagos")
	if err != nil {
		return time.FixedZone("WAT", 60*60)
	}
	return loc
}

type dayStat struct {
	total int
	up    int
}

// GetDashboardApis returns every API enriched with real uptime over the given
// window (in days) and 24h incident counts, ready to render as cards.
func GetDashboardApis(windowDays int) (cards []responses.DashboardApi, err error, status int) {
	windowDays = clampUptimeDays(windowDays)

	apis, err, status := GetApiServices()
	if err != nil {
		return nil, err, status
	}

	uptime, err := fetchDailyUptime(windowDays)
	if err != nil {
		return nil, helpers.ServerError(err), http.StatusInternalServerError
	}

	incidents, err := fetchIncidentCounts24h()
	if err != nil {
		return nil, helpers.ServerError(err), http.StatusInternalServerError
	}

	cards = make([]responses.DashboardApi, 0, len(apis))
	for i := range apis {
		cards = append(cards, buildCard(&apis[i], uptime[apis[i].Id], incidents[apis[i].Id], windowDays))
	}
	return cards, nil, http.StatusOK
}

// GetDashboardApi returns a single enriched card by id.
func GetDashboardApi(id string, windowDays int) (responses.DashboardApi, error, int) {
	cards, err, status := GetDashboardApis(windowDays)
	if err != nil {
		return responses.DashboardApi{}, err, status
	}
	for _, card := range cards {
		if card.Id == id {
			return card, nil, http.StatusOK
		}
	}
	return responses.DashboardApi{}, errors.New("api not found"), http.StatusNotFound
}

// CheckApiNowService runs an immediate, synchronous health check and returns
// the refreshed card.
func CheckApiNowService(id string, windowDays int) (responses.DashboardApi, error, int) {
	var api models.IntegratedApi
	row := db.PostDb.Raw(
		`SELECT id, name, url, status, COALESCE(response_time, 0)
		 FROM integrated_apis WHERE id = ? AND deleted_at IS NULL`, id).Row()
	if err := row.Scan(&api.Id, &api.Name, &api.Url, &api.Status, &api.ResponseTime); err != nil {
		return responses.DashboardApi{}, errors.New("api not found"), http.StatusNotFound
	}

	CheckApi(&api)
	return GetDashboardApi(id, windowDays)
}

// GetApiHistoryDetailService backs the history modal: recent checks,
// a response-time chart and recent incidents.
func GetApiHistoryDetailService(id string, windowDays int) (responses.ApiHistory, error, int) {
	detail := responses.ApiHistory{}

	card, err, status := GetDashboardApi(id, windowDays)
	if err != nil {
		return detail, err, status
	}
	detail.Api = card

	// error messages can embed the pinged URL/host — redact before rendering
	apiHost := ""
	if parsed, perr := url.Parse(card.Url); perr == nil {
		apiHost = parsed.Host
	}

	rows, err := db.PostDb.Raw(
		`SELECT status, COALESCE(response_time, 0), COALESCE(error_message, ''), checked_at
		 FROM health_checks
		 WHERE api_id = ? AND deleted_at IS NULL
		 ORDER BY checked_at DESC LIMIT 50`, id).Rows()
	if err != nil {
		logger.Error("Database query failed", "err", err)
		return detail, helpers.ServerError(err), http.StatusInternalServerError
	}
	defer rows.Close()

	sumResp := 0
	for rows.Next() {
		var check responses.HistoryCheck
		var checkedAt sql.NullTime
		if scanErr := rows.Scan(&check.Status, &check.ResponseTime, &check.Error, &checkedAt); scanErr != nil {
			logger.Error("Failed to scan health check row", "scanErr", scanErr)
			continue
		}
		check.Error = helpers.RedactEndpoint(check.Error, apiHost)
		if checkedAt.Valid {
			check.CheckedAt = checkedAt.Time.In(lagosLoc).Format("Jan 2, 3:04:05 PM")
		}
		if check.ResponseTime > detail.MaxResponse {
			detail.MaxResponse = check.ResponseTime
		}
		sumResp += check.ResponseTime
		detail.Checks = append(detail.Checks, check)
	}

	detail.TotalChecks = len(detail.Checks)
	if detail.TotalChecks > 0 {
		detail.AvgResponse = sumResp / detail.TotalChecks
	}

	// chart wants oldest -> newest with pre-computed bar heights
	for i := len(detail.Checks) - 1; i >= 0; i-- {
		check := detail.Checks[i]
		if detail.MaxResponse > 0 {
			check.HeightPct = check.ResponseTime * 100 / detail.MaxResponse
		}
		if check.HeightPct < 5 {
			check.HeightPct = 5
		}
		if check.Status == helpers.StatusUp {
			check.BarClass = "bg-emerald-400/80"
		} else {
			check.BarClass = "bg-rose-500/80"
		}
		detail.Chart = append(detail.Chart, check)
	}

	incidents, err := fetchRecentIncidents(id)
	if err != nil {
		return detail, helpers.ServerError(err), http.StatusInternalServerError
	}
	detail.Incidents = incidents

	return detail, nil, http.StatusOK
}

func fetchDailyUptime(windowDays int) (map[string]map[string]dayStat, error) {
	rows, err := db.PostDb.Raw(
		`SELECT api_id, to_char(checked_at, 'YYYY-MM-DD') AS day,
		        COUNT(*) AS total,
		        COUNT(*) FILTER (WHERE status = 'up') AS up
		 FROM health_checks
		 WHERE checked_at >= NOW() - make_interval(days => ?) AND deleted_at IS NULL
		 GROUP BY api_id, day`, windowDays).Rows()
	if err != nil {
		logger.Error("Database query failed", "err", err)
		return nil, err
	}
	defer rows.Close()

	stats := map[string]map[string]dayStat{}
	for rows.Next() {
		var apiId, day string
		var total, up int
		if scanErr := rows.Scan(&apiId, &day, &total, &up); scanErr != nil {
			logger.Error("Failed to scan uptime row", "scanErr", scanErr)
			continue
		}
		if stats[apiId] == nil {
			stats[apiId] = map[string]dayStat{}
		}
		stats[apiId][day] = dayStat{total: total, up: up}
	}
	return stats, nil
}

func fetchIncidentCounts24h() (map[string]int, error) {
	rows, err := db.PostDb.Raw(
		`SELECT api_id, COUNT(*)
		 FROM incidents
		 WHERE created_at >= NOW() - INTERVAL '24 hours' AND deleted_at IS NULL
		 GROUP BY api_id`).Rows()
	if err != nil {
		logger.Error("Database query failed", "err", err)
		return nil, err
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var apiId string
		var count int
		if scanErr := rows.Scan(&apiId, &count); scanErr != nil {
			logger.Error("Failed to scan incident row", "scanErr", scanErr)
			continue
		}
		counts[apiId] = count
	}
	return counts, nil
}

func fetchRecentIncidents(apiId string) ([]responses.HistoryIncident, error) {
	rows, err := db.PostDb.Raw(
		`SELECT created_at, resolved_at, COALESCE(duration, 0)
		 FROM incidents
		 WHERE api_id = ? AND deleted_at IS NULL
		 ORDER BY created_at DESC LIMIT 20`, apiId).Rows()
	if err != nil {
		logger.Error("Database query failed", "err", err)
		return nil, err
	}
	defer rows.Close()

	var incidents []responses.HistoryIncident
	for rows.Next() {
		var created, resolved sql.NullTime
		var duration int
		if scanErr := rows.Scan(&created, &resolved, &duration); scanErr != nil {
			logger.Error("Failed to scan incident row", "scanErr", scanErr)
			continue
		}

		incident := responses.HistoryIncident{}
		if created.Valid {
			incident.StartedAt = created.Time.In(lagosLoc).Format("Jan 2, 2006 3:04 PM")
		}
		if resolved.Valid {
			incident.ResolvedAt = resolved.Time.In(lagosLoc).Format("Jan 2, 2006 3:04 PM")
			incident.Duration = helpers.ConvertDuration(duration)
		} else {
			incident.Ongoing = true
			if created.Valid {
				incident.Duration = helpers.ConvertDuration(int(time.Since(created.Time).Seconds()))
			}
		}
		incidents = append(incidents, incident)
	}
	return incidents, nil
}

func buildCard(api *models.IntegratedApi, days map[string]dayStat, incidents int, windowDays int) responses.DashboardApi {
	cells := make([]responses.DayCell, 0, windowDays)
	totalChecks, totalUp := 0, 0
	today := time.Now().UTC()

	for i := windowDays - 1; i >= 0; i-- {
		day := today.AddDate(0, 0, -i)
		label := day.Format("Jan 2")
		stat, ok := days[day.Format("2006-01-02")]
		if !ok || stat.total == 0 {
			cells = append(cells, responses.DayCell{
				Class:   "bg-white/[0.08]",
				Tooltip: label + ": no data",
			})
			continue
		}
		totalChecks += stat.total
		totalUp += stat.up
		pct := float64(stat.up) / float64(stat.total) * 100
		cells = append(cells, responses.DayCell{
			Class:   uptimeClass(pct),
			Tooltip: fmt.Sprintf("%s: %.1f%% uptime (%d checks)", label, pct, stat.total),
		})
	}

	uptimePct, uptimeColor := "—", "text-zinc-500"
	if totalChecks > 0 {
		pct := float64(totalUp) / float64(totalChecks) * 100
		uptimePct = fmt.Sprintf("%.2f%%", pct)
		switch {
		case pct >= 99:
			uptimeColor = "text-emerald-400"
		case pct >= 95:
			uptimeColor = "text-amber-400"
		default:
			uptimeColor = "text-rose-400"
		}
	}

	lastCheck, lastAgo := "never", ""
	if !api.LastCheckAt.IsZero() {
		lastCheck = api.LastCheckAt.In(lagosLoc).Format("Jan 2, 3:04:05 PM")
		lastAgo = helpers.TimeAgo(api.LastCheckAt)
	}

	displayStatus := api.Status
	if displayStatus == "" {
		displayStatus = helpers.StatusUnknown
	}
	if displayStatus == helpers.StatusUp && api.ResponseTime >= degradedThresholdMs {
		displayStatus = helpers.StatusDegraded
	}

	return responses.DashboardApi{
		Id:           api.Id,
		Name:         api.Name,
		Url:          api.Url,
		Status:       displayStatus,
		ResponseTime: api.ResponseTime,
		LastCheck:    lastCheck,
		LastCheckAgo: lastAgo,
		UptimePct:    uptimePct,
		UptimeClass:  uptimeColor,
		Incidents24h: incidents,
		Days:         cells,
		WindowDays:   windowDays,
	}
}

func uptimeClass(pct float64) string {
	switch {
	case pct >= 99:
		return "bg-emerald-400/90"
	case pct >= 90:
		return "bg-amber-400/90"
	case pct >= 50:
		return "bg-orange-400/90"
	default:
		return "bg-rose-500/90"
	}
}
