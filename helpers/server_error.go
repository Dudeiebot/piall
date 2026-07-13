package helpers

import (
	"piall/config"
	"piall/errors"
)

var EnvProduction string = "production"

func ServerError(err error) error {
	if config.AppConfig.AppHost == EnvProduction {
		return errors.ErrSomethingWentWrong
	}
	return err
}
