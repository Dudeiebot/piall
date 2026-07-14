package responses

// DayCell is a single day in the 90-day uptime bar, pre-styled server side.
type DayCell struct {
	Class   string
	Tooltip string
}

// DashboardApi is the view model rendered into an api-card fragment.
type DashboardApi struct {
	Id           string
	Name         string
	Url          string
	Status       string // up | degraded | down | unknown
	ResponseTime int
	LastCheck    string // formatted in WAT, "never" if not checked yet
	LastCheckAgo string
	UptimePct    string // e.g. "99.98%", "—" when no checks exist
	UptimeClass  string
	Incidents24h int
	Days         []DayCell
	WindowDays   int // uptime window length the card was built for
}

// HistoryCheck is a single health check row in the history modal.
type HistoryCheck struct {
	Status       string
	ResponseTime int
	Error        string
	CheckedAt    string
	HeightPct    int // bar height for the response-time chart
	BarClass     string
}

// HistoryIncident is a single incident row in the history modal.
type HistoryIncident struct {
	StartedAt  string
	ResolvedAt string
	Duration   string
	Ongoing    bool
}

// ApiHistory backs the api-history.html modal partial.
type ApiHistory struct {
	Api         DashboardApi
	Checks      []HistoryCheck // newest first
	Chart       []HistoryCheck // oldest first
	Incidents   []HistoryIncident
	AvgResponse int
	MaxResponse int
	TotalChecks int
}
