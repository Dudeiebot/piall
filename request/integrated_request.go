package request

type CreateIntegratedApi struct {
	Name string `json:"name"`
	Url  string `json:"url"`
}

type UpdateIntegratedApi struct {
	Id   string `json:"id"`
	Name string `json:"name"`
	Url  string `json:"url"`
}

type DeleteIntegratedApi struct {
	Id string `json:"id"`
}

type GetApiHistory struct {
	ApiId string `json:"api_id"`
}
