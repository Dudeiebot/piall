package config

import (
	"errors"
	"os"
	"strings"
)

var MailConfig MailEnv

type MailEnv struct {
	MailServer   string
	MailPort     string
	MailFrom     string
	MailHost     string
	MailToken    string
	AdminEmail   []string
	MailUser     string
	MailPassword string
}

func loadMailEnv() error {
	mailServer, exists := os.LookupEnv("MAIL_SERVER")
	if !exists {
		return errors.New("MAIL_SERVER not in .env")
	}

	mailPort, exists := os.LookupEnv("MAIL_PORT")
	if !exists {
		return errors.New("MAIL_PORT not in .env")
	}

	mailFrom, exists := os.LookupEnv("MAIL_FROM")
	if !exists {
		return errors.New("MAIL_FROM not in .env")
	}

	mailHost, exists := os.LookupEnv("MAIL_HOST")
	if !exists {
		return errors.New("MAIL_HOST not in .env")
	}

	mailToken, exists := os.LookupEnv("MAIL_TOKEN")
	if !exists {
		return errors.New("MAIL_TOKEN not in .env")
	}

	mailUser, exists := os.LookupEnv("MAIL_USER")
	if !exists {
		return errors.New("MAIL_USER not in .env")
	}

	mailPassword, exists := os.LookupEnv("MAIL_PASSWORD")
	if !exists {
		return errors.New("MAIL_PASSWORD not in .env")
	}

	adminEmailRaw, exists := os.LookupEnv("ADMIN_EMAIL")
	if !exists {
		return errors.New("ADMIN_EMAIL not in .env")
	}

	adminEmails := strings.Split(adminEmailRaw, ",")
	for i := range adminEmails {
		adminEmails[i] = strings.TrimSpace(adminEmails[i])
	}

	MailConfig = MailEnv{
		MailServer:   mailServer,
		MailPort:     mailPort,
		MailFrom:     mailFrom,
		MailHost:     mailHost,
		MailToken:    mailToken,
		AdminEmail:   adminEmails,
		MailUser:     mailUser,
		MailPassword: mailPassword,
	}

	return nil
}
