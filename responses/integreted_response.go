package responses

import (
	"piall/helpers"
	"piall/models"
)

type IntegratedResponse struct {
	Id           string `json:"id"`
	Name         string `json:"name"`
	Url          string `json:"url"`
	Status       string `json:"status"`
	LastCheckAt  string `json:"last_check_at"`
	ResponseTime int    `json:"response_time"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

func GenerateIntegratedResponse(integrated models.IntegratedApi) IntegratedResponse {
	return IntegratedResponse{
		Id:           integrated.Id,
		Name:         integrated.Name,
		Url:          integrated.Url,
		Status:       integrated.Status,
		LastCheckAt:  helpers.JSONTime{Time: integrated.LastCheckAt}.Json(),
		ResponseTime: integrated.ResponseTime,
		CreatedAt:    helpers.JSONTime{Time: integrated.CreatedAt}.Json(),
		UpdatedAt:    helpers.JSONTime{Time: integrated.UpdatedAt}.Json(),
	}
}
