package routes

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/hostrouter"
	"github.com/go-chi/httprate"

	"piall/config"
	"piall/controllers"
	"piall/helpers"
	customMiddleware "piall/middlewares"
)

func Routes() *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	hr := hostrouter.New()

	apiHost := config.GetApiHost()

	hr.Map(apiHost, apiRoutes())

	r.Mount("/", hr)
	return r
}

func apiRoutes() *chi.Mux {
	r := chi.NewRouter()

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"https://*"},
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   []string{"Accept", "Content-Type", "stripe-signature", "HX-Request", "HX-Target", "HX-Trigger"},
		AllowCredentials: false,
		MaxAge:           300, // Maximum value not ignored by any of major browsers
	}))

	// rate limit by IP Address
	r.Use(httprate.LimitByIP(100, 1*time.Minute))

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(helpers.Message("404 Not Found"))
	})

	// Dashboard + HTMX fragments (HTML, no JSON middleware)
	r.Group(func(r chi.Router) {
		r.Get("/", controllers.DashboardPage)
		r.Get("/status", controllers.GetApiStatus)
		r.Post("/apis", controllers.CreateApiFromForm)
		r.Post("/apis/{id}/check", controllers.CheckApiNow)
		r.Get("/apis/{id}/history", controllers.GetApiHistoryPartial)
	})

	// JSON API
	r.Group(func(r chi.Router) {
		r.Use(customMiddleware.AcceptJson)
		r.Use(customMiddleware.ValidateJson)

		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(helpers.Response("ok", "API IS HEALTHY"))
		})

		r.Get("/history", controllers.GetApiHistory)

		r.Route("/integrate", func(r chi.Router) {
			r.Post("/add-api", controllers.CreateIntegratedApi)
		})
	})

	return r
}
