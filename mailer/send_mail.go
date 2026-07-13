package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"mime/multipart"
	"net/smtp"
	"net/textproto"

	"github.com/Dudeiebot/dlog"
	"github.com/hibiken/asynq"

	"piall/config"
)

var logger = dlog.NewLog(dlog.LevelTrace)

const EnvProduction = "production"

// Send dispatches an email to the specified recipient with the given subject, body, and attachments.
type EmailSender interface {
	Send(to, subject string, body []byte, attachments []*Attachment) error
}

type EmailPayload struct {
	TemplateName string
	To           []string
	Subject      string
	Data         map[string]interface{}
	Attachments  []*Attachment
}

type Attachment struct {
	Filename    string
	ContentType string
	Content     []byte
}

// local env
type mailhogSender struct{}

type mailAuth struct {
	Username string
	Password string
}

// mailhogSender
func (s *mailhogSender) Send(to, subject string, body []byte, attachments []*Attachment) error {
	addr := fmt.Sprintf("%s:%s", config.MailConfig.MailHost, config.MailConfig.MailPort)
	// mailhog doesnot require authentication
	return smtp.SendMail(addr, nil, config.MailConfig.MailFrom, []string{to}, body)
}

func (m *mailAuth) Send(to, subject string, body []byte, attachments []*Attachment) error {
	addr := fmt.Sprintf("%s:%s", config.MailConfig.MailHost, config.MailConfig.MailPort)
	auth := smtp.PlainAuth("", m.Username, m.Password, config.MailConfig.MailHost)
	return smtp.SendMail(addr, auth, config.MailConfig.MailFrom, []string{to}, body)
}

func renderEmailTemplate(name string, data map[string]interface{}) (string, error) {
	tmpl, err := template.ParseFiles(fmt.Sprintf("./templates/email/%s.html", name))
	if err != nil {
		return "", err
	}

	buf := new(bytes.Buffer)
	if err := tmpl.Execute(buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func buildMimeMessage(recipient string, p *EmailPayload, html string) ([]byte, error) {
	var msgBuffer bytes.Buffer
	writer := multipart.NewWriter(&msgBuffer)

	headers := map[string][]string{
		"From": {
			fmt.Sprintf("%s <%s>", config.AppConfig.AppName, config.MailConfig.MailFrom),
		},
		"To":           {recipient},
		"Subject":      {p.Subject},
		"Content-Type": {"multipart/mixed; boundary=" + writer.Boundary()},
	}

	for key, values := range headers {
		for _, value := range values {
			msgBuffer.WriteString(fmt.Sprintf("%s: %s\r\n", key, value))
		}
	}
	msgBuffer.WriteString("\r\n")

	htmlPart, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"text/html; charset=UTF-8"},
	})
	if err != nil {
		return nil, err
	}
	if _, err := htmlPart.Write([]byte(html)); err != nil {
		return nil, err
	}

	for _, a := range p.Attachments {
		if a == nil {
			continue
		}
		encoded := base64.StdEncoding.EncodeToString(a.Content)
		header := textproto.MIMEHeader{
			"Content-Type":              {a.ContentType},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {fmt.Sprintf("attachment; filename=\"%s\"", a.Filename)},
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write([]byte(encoded)); err != nil {
			return nil, err
		}
	}

	if err := writer.Close(); err != nil {
		return nil, err
	}

	return msgBuffer.Bytes(), nil
}

func HandleSendEmailTask(ctx context.Context, t *asynq.Task) error {
	var p EmailPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("failed to unmarshal payload: %w", err)
	}

	htmlBody, err := renderEmailTemplate(p.TemplateName, p.Data)
	if err != nil {
		return err
	}

	var sender EmailSender

	if config.AppConfig.AppHost == EnvProduction {
		sender = &mailAuth{
			Username: config.MailConfig.MailUser,
			Password: config.MailConfig.MailPassword,
		}
	} else {
		sender = &mailhogSender{}
	}

	for _, recipient := range p.To {
		msgBody, err := buildMimeMessage(recipient, &p, htmlBody)
		if err != nil {
			logger.Error("Failed to build MIME message", "recipient", recipient, "err", err)
			continue
		}

		sendErr := sender.Send(recipient, p.Subject, msgBody, p.Attachments)

		if sendErr != nil {
			logger.Error("Failed to send email", "recipient", recipient, "err", sendErr)
			continue
		}

		logger.Info("Email sent successfully", "recipient", recipient)
	}
	return nil
}

func EnqueueEmailTask(client *asynq.Client, payload EmailPayload) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	task := asynq.NewTask("send:email", data)

	_, err = client.Enqueue(task)
	if err != nil {
		return fmt.Errorf("failed to enqueue task: %w", err)
	}

	return nil
}
