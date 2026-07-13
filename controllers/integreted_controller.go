package controllers

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/thedevsaddam/govalidator"

	"piall/helpers"
	"piall/request"
	"piall/services"
)

func CreateIntegratedApi(w http.ResponseWriter, r *http.Request) {
	var req request.CreateIntegratedApi
	rules := govalidator.MapData{
		"name": []string{"required", "alpha_space"},
		"url":  []string{"required", "url"},
	}

	opts := govalidator.Options{
		Rules:   rules,
		Request: r,
		Data:    &req,
	}

	validationErrors := helpers.ValidateRequest(opts, "json")
	if len(validationErrors) != 0 {
		helpers.ReturnValidatorErrors(w, validationErrors)
		return
	}

	resp, err, status := services.CreateIntegretedApiService(req)

	if err != nil {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(helpers.Message(err.Error()))
		return
	}

	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func DashboardPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	err := helpers.Templates.ExecuteTemplate(w, "dashboard.html", nil)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(helpers.Message(err.Error()))
		return
	}
}

// uptimeWindow reads the optional days param (query or form); the service
// clamps it to a sane range and falls back to the default when absent.
func uptimeWindow(r *http.Request) int {
	days, _ := strconv.Atoi(r.FormValue("days"))
	return days
}

// GetApiStatus renders the api-cards HTMX fragment with real uptime and
// incident data.
func GetApiStatus(w http.ResponseWriter, r *http.Request) {
	cards, err, status := services.GetDashboardApis(uptimeWindow(r))
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(helpers.Message(err.Error()))
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := helpers.Templates.ExecuteTemplate(w, "api-cards.html", cards); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(helpers.Message(err.Error()))
		return
	}
}

// CheckApiNow runs an immediate health check and returns the refreshed card
// fragment so HTMX can swap it in place.
func CheckApiNow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		http.Error(w, "invalid api id", http.StatusBadRequest)
		return
	}

	card, err, status := services.CheckApiNowService(id, uptimeWindow(r))
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := helpers.Templates.ExecuteTemplate(w, "api-card", card); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

// GetApiHistoryPartial renders the history modal fragment for one API.
func GetApiHistoryPartial(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		http.Error(w, "invalid api id", http.StatusBadRequest)
		return
	}

	detail, err, status := services.GetApiHistoryDetailService(id, uptimeWindow(r))
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := helpers.Templates.ExecuteTemplate(w, "api-history.html", detail); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

// CreateApiFromForm handles the dashboard's add-API form (form-encoded, via
// HTMX) and answers with an inline feedback fragment.
func CreateApiFromForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeFormFeedback(w, false, "Could not read the form submission")
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	rawUrl := strings.TrimSpace(r.FormValue("url"))

	if name == "" || len(name) > 100 {
		writeFormFeedback(w, false, "Name is required (max 100 characters)")
		return
	}

	parsed, err := url.ParseRequestURI(rawUrl)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		writeFormFeedback(w, false, "A valid http(s) URL is required")
		return
	}

	_, err, _ = services.CreateIntegretedApiService(request.CreateIntegratedApi{Name: name, Url: rawUrl})
	if err != nil {
		writeFormFeedback(w, false, "Failed to save the API, please try again")
		return
	}

	w.Header().Set("HX-Trigger", "refresh-grid, api-added")
	writeFormFeedback(w, true, name+" added — running its first health check now")
}

func writeFormFeedback(w http.ResponseWriter, ok bool, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	class, icon := "bg-red-500/10 border-red-500/40 text-red-300", "✖"
	if ok {
		class, icon = "bg-emerald-500/10 border-emerald-500/40 text-emerald-300", "✔"
	}
	fmt.Fprintf(w,
		`<div class="flex items-center gap-2 rounded-lg border px-4 py-3 text-sm %s">%s %s</div>`,
		class, icon, html.EscapeString(msg))
}

// GetApiHistory is the JSON variant, kept for API consumers.
func GetApiHistory(w http.ResponseWriter, r *http.Request) {
	apiId := r.URL.Query().Get("api_id")
	if _, err := uuid.Parse(apiId); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(helpers.Message("api_id must be a valid uuid"))
		return
	}

	checks, err, status := services.GetApiHistory(apiId)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(helpers.Message(err.Error()))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(checks)
}
