package helpers

import (
	"context"
	"html/template"
	"path/filepath"

	"github.com/Dudeiebot/dlog"
)

var logger = dlog.NewLog(dlog.LevelTrace)

var Templates *template.Template

func InitTemplates() {
	var err error

	funcMap := template.FuncMap{
		"Iterate": func(count int) []int {
			var items []int
			for i := 0; i < count; i++ {
				items = append(items, i)
			}
			return items
		},
	}

	templateFiles, err := filepath.Glob("templates/*.html")
	if err != nil {
		logger.Log(context.Background(), dlog.LevelFatal, "Failed to glob templates")
		return
	}

	emailTemplates, err := filepath.Glob("templates/email/*.html")
	if err != nil {
		logger.Log(context.Background(), dlog.LevelFatal, "Failed to glob email templates")
		return
	}

	allTemplates := append(templateFiles, emailTemplates...)

	// Parse with custom functions
	Templates, err = template.New("").Funcs(funcMap).ParseFiles(allTemplates...)
	if err != nil {
		logger.Log(context.Background(), dlog.LevelFatal, "Failed to parse templates", "err", err.Error())
		return
	}

	for _, t := range Templates.Templates() {
		logger.Info("Parsed template", "name", t.Name())
	}
}
